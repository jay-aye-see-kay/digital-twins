package agreement

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/agreement/cellfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/readtrace"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Verified read traces (card 060, internal/readtrace). After a change step
// most comparisons give exactly the answers they gave before it: the change
// touched nothing they read. The server records, for each request, every SQL
// statement it ran with a hash of the rows it read, and every Go-side input
// it read (the clock, the budgets) as a condition. A cell (one comparison
// of one viewer and one subject) keeps the requests it asked, with their
// traces and a hash of each response (status, Link and body). After the
// next step, the cell's traces are verified: their statements run again on
// a twin of the new state, through a record shared by every cell of the
// state (stateCheck), and their conditions are asked again. If they all
// hold, the cell would ask the same requests and get byte-identical
// answers, so its verdict is the one it had.
//
//   - check (-short) skips such a cell, but for a seeded canary of about 1
//     in CanaryOneIn of them (cellfile.Canary), which runs anyway and is
//     cross-checked.
//   - verify runs every cell, and cross-checks each that check would skip:
//     it must ask the same requests and get byte-identical responses. A
//     failure names the cell, the step, the request whose answer changed
//     and what its trace recorded, and so the input it missed.
//
// A cell is never skipped when it has no record (a new subject, the first
// state), when any of its requests' traces is incomplete or missing (a
// request that isn't an API read, a matched fault rule, a read that wrote,
// a budget in the body), or when what it asked of the cast changed. The
// base world always runs in full, and each change test first compares the
// base world's state itself, on the memo the base world fills (baseMemo),
// to have a record of every cell before the first step.
//
// A cell whose traces don't all hold runs, but in check only the reads whose
// own traces don't hold are sent: each other is answered from the record,
// which holds the answer (carry). The other tiers send every read, and
// cross-check those against the record as they do a skipped cell.
//
// The record a cell keeps is the one check keeps: replaced when check runs
// the cell, and carried on when check skips it, in every tier. So the cell
// recorder can say exactly which cells check skips (cellfile.Record.Skip),
// and the mutation harness scores check on what it runs.
//
// The cells that only the exhaustive matrix compares (recorder.go) have
// records too, of which check knows nothing: while one's traces hold, the
// cell's outcome is the one it had, and isn't found again but for a canary's.

// reqRecord is one request a cell asked, and what answered it.
type reqRecord struct {
	key   memoKey
	trace *readtrace.Trace // nil: not traced (the control plane)
	sum   [sha256.Size]byte
	entry *memoEntry // the answer itself, for a memoised read
}

// responseSum is a response as a comparison reads it: status, Link and
// body. The other headers (rate limits, request IDs) differ between twins of
// one state, and no comparison reads them.
func responseSum(status int, header http.Header, data []byte) [sha256.Size]byte {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%d\n%s\n", status, header.Get("Link"))
	_, _ = h.Write(data)
	var s [sha256.Size]byte
	copy(s[:], h.Sum(nil))
	return s
}

// cellTrace is what one cell asked: its requests in order, and what it
// asked of the cast (whether a name is an organisation).
type cellTrace struct {
	reqs []reqRecord
	orgs map[string]bool
	// facts are those the cell was the first of its part to read.
	facts facts
	// known is whether failed and requests are what comes of comparing the
	// cell on these answers: the cell recorder's (recorder.go).
	known, failed bool
	requests      int
}

// learnt is where the cell keeps the facts it reads first.
func (c *cellTrace) learnt() *facts {
	if c == nil {
		c = &cellTrace{}
	}
	c.facts.add(facts{})
	return &c.facts
}

func (c *cellTrace) add(r ...reqRecord) {
	if c != nil {
		c.reqs = append(c.reqs, r...)
	}
}

// mark and since collect the requests asked between them, for a fact a
// condition reads once and later cells reuse (conditions.go).
func (c *cellTrace) mark() int {
	if c == nil {
		return 0
	}
	return len(c.reqs)
}

func (c *cellTrace) since(m int) []reqRecord {
	if c == nil {
		return nil
	}
	return slices.Clone(c.reqs[m:])
}

// differs is how a cell's run differs from its record, or "".
func (c *cellTrace) differs(now *cellTrace) string {
	for i, r := range c.reqs {
		if i >= len(now.reqs) {
			return fmt.Sprintf("it asked %d requests, not %d: %s is no longer asked", len(now.reqs), len(c.reqs), r.key)
		}
		n := now.reqs[i]
		if n.key != r.key {
			return fmt.Sprintf("request %d is %s, not %s", i+1, n.key, r.key)
		}
		if n.sum != r.sum {
			return fmt.Sprintf("%s answers differently; its trace held: %s", r.key, r.trace)
		}
	}
	if len(now.reqs) > len(c.reqs) {
		return fmt.Sprintf("it asks %s too", now.reqs[len(c.reqs)].key)
	}
	return ""
}

func (k memoKey) String() string {
	s := k.method + " " + k.path
	if k.body != "" {
		s += " " + trim(k.body)
	}
	if k.token != "" {
		s += " as " + strings.TrimPrefix(k.token, "fake-token-")
	}
	if k.version != "" {
		s += " (" + k.version + ")"
	}
	return s
}

// cellID names a cell within one entity's change test: the viewer, the
// subject and the part.
type cellID struct {
	viewer, subject, variant string
	size                     int
}

// chain is one entity's records through a change test: what each cell
// asked when check last ran it.
type chain struct {
	records map[cellID]*cellTrace
}

func newChain() *chain { return &chain{records: map[cellID]*cellTrace{}} }

// stateCheck is the record of one state of a pool's twins that every cell
// verifies its traces against: the rows of each statement run in the state
// (readtrace.Seen) and each trace's verdict, so a statement is run, and a
// trace verified, once per state however many cells share it.
type stateCheck struct {
	seen *readtrace.Seen

	mu       sync.Mutex
	verdicts map[*readtrace.Trace]string
}

func newStateCheck() *stateCheck {
	return &stateCheck{seen: readtrace.NewSeen(), verdicts: map[*readtrace.Trace]string{}}
}

// holds says whether a cell's record still holds on a twin of the state:
// "" if so, or why not.
func (s *stateCheck) holds(t *testing.T, en *env, c cast, rec *cellTrace) string {
	t.Helper()
	for name, was := range rec.orgs {
		if slices.Contains(c.orgs, name) != was {
			return "the cast's organisations changed: " + name
		}
	}
	for _, r := range rec.reqs {
		if r.trace == nil {
			return "not traced: " + r.key.String()
		}
		if why := s.verify(t, en, r.trace); why != "" {
			return r.key.String() + ": " + why
		}
	}
	return ""
}

func (s *stateCheck) verify(t *testing.T, en *env, tr *readtrace.Trace) string {
	t.Helper()
	s.mu.Lock()
	why, ok := s.verdicts[tr]
	s.mu.Unlock()
	if ok {
		return why
	}
	why, err := en.tw.Verify(t.Context(), tr, s.seen)
	if err != nil {
		t.Fatalf("verifying a read trace: %v", err)
	}
	s.mu.Lock()
	s.verdicts[tr] = why
	s.mu.Unlock()
	return why
}

// traced is how a cell after a step stands with its record: whether check
// skips it, and if so whether the canary runs it anyway.
type traced struct {
	ch     *chain
	id     cellID
	prev   *cellTrace
	skip   bool
	canary bool
	// beyond is a cell verify doesn't compare, and same whether its record
	// holds and says how it came out: it comes out so again.
	beyond, same bool
}

// tracedCell looks a cell up in its chain and verifies its record on the
// state's twin. A nil chain (the base world) is a cell traces don't touch.
func tracedCell(t *testing.T, cl *client, c cast, ch *chain, entity string, v world.Viewer, s string, p part) traced {
	t.Helper()
	if ch == nil || !p.verify && *afresh {
		return traced{}
	}
	x := traced{ch: ch, beyond: !p.verify, id: cellID{viewer: v.Login, subject: s, variant: p.variant.name, size: p.size}}
	x.prev = ch.records[x.id]
	if x.prev == nil {
		return x
	}
	holds := cl.states.holds(t, cl.env, c, x.prev) == ""
	key := cellfile.CellKey(topTest(t.Name()), cl.at, entity, v.Kind, s)
	if x.beyond {
		x.same = holds && x.prev.known
		x.canary = holds && cellfile.Canary(*canarySeed, fmt.Sprintf("%s\x00%s\x00%d", key, p.variant.name, p.size))
		return x
	}
	x.skip = holds
	x.canary = holds && cellfile.Canary(*canarySeed, key)
	return x
}

// keep updates the chain after a cell ran, as check would: a cell check
// skips keeps its old record (and must have answered as it did), any other
// takes its new one.
func (x traced) keep(t *testing.T, label string, at int, now *cellTrace) {
	t.Helper()
	if x.ch == nil || x.beyond && !x.canary {
		return // came decides what is kept of a cell beyond verify's
	}
	if !x.skip && !x.beyond {
		x.ch.records[x.id] = now
		return
	}
	if d := x.prev.differs(now); d != "" {
		t.Errorf("%s: after step %d its read traces held, but its answers changed: %s", label, at, d)
	}
}

// came notes how a recorded cell that ran came out, for the cells beyond
// verify's that its record will answer. now is what it asked, and nil if it
// didn't finish. checks is whether the record is one check keeps, which a cell
// beyond verify's leaves as it is.
func (x traced) came(now *cellTrace, passed, missed, checks bool, requests int) {
	switch {
	case x.ch == nil:
	case x.beyond && checks:
	case now == nil && x.beyond:
		delete(x.ch.records, x.id)
	case now == nil:
	case x.skip:
		// It ran for the cross-check. If that is what failed, how the
		// comparison came out isn't known.
		x.prev.known = x.prev.differs(now) == ""
		x.prev.failed, x.prev.requests, x.prev.facts = !passed, requests, now.facts
	default:
		now.known, now.failed, now.requests = !missed, !passed, requests
		x.ch.records[x.id] = now
	}
}

// carry is a cell that runs although it has a record, because some of its
// record's traces don't hold: each read whose own trace does is answered
// from the record in check (answer), and in the other tiers is sent and
// must answer byte-identically. Either way the record keeps the read as it
// was, as check's does.
type carry struct {
	prev   map[memoKey]reqRecord
	answer bool
	label  string
	// missed is whether the cross-check failed: check, answering from the
	// record, wouldn't see the failure (cellfile.Record.Missed).
	missed bool
}

// carrying is the carry of a cell that runs with a record, or nil.
func (x traced) carrying(label string) *carry {
	if x.ch == nil || x.skip || x.prev == nil || x.beyond && x.canary {
		return nil
	}
	c := &carry{prev: map[memoKey]reqRecord{}, answer: testing.Short() || x.beyond, label: label}
	for _, r := range x.prev.reqs {
		if r.entry != nil && r.trace != nil {
			c.prev[r.key] = r
		}
	}
	return c
}

// held is the record's read of k, if it has one whose trace holds on cl's
// twin.
func (c *carry) held(cl *client, k memoKey) (reqRecord, bool) {
	cl.t.Helper()
	if c == nil {
		return reqRecord{}, false
	}
	r, ok := c.prev[k]
	if !ok || cl.states.verify(cl.t, cl.env, r.trace) != "" {
		return reqRecord{}, false
	}
	return r, true
}

// check is the cross-check of a read whose recorded trace held: what the
// server answers now must be what the record holds.
func (c *carry) check(cl *client, held reqRecord, now *memoEntry) {
	cl.t.Helper()
	if now.sum != held.sum {
		c.missed = true
		cl.t.Errorf("%s: after step %d the read trace of %s held, but it answers differently; the trace: %s", c.label, cl.at, held.key, held.trace)
	}
}
