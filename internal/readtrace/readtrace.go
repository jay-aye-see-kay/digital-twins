// Package readtrace records what one API request read, so that after the
// twin's state moves a test can tell, without asking again, whether the
// request would still get the same answer (card 060, docs/api-agreement.md
// "Read traces").
//
// A request's answer is a function of the request, the rows its SQL
// statements returned and the few inputs it read in Go: the clock, the
// rate-limit budgets and the fault rules' counts. A Trace holds each of
// them:
//
//   - every statement the state's read path ran (its text and
//     arguments), with a hash of each row the request read of it and
//     whether it read to the end (internal/statedb records these);
//   - every Go-side input as a condition that can be checked again: "now is
//     before 2026-03-10", "now is exactly 2026-01-01T00:00:00Z", "the
//     caller has 1 point of its core budget left" (internal/twin records
//     these, through the clock and budgets it hands the server);
//   - why it can't be trusted, if anything made it incomplete: a fault rule
//     matched, a read wrote, a statement ran outside the read path, the
//     budget's numbers went into the body.
//
// Verify asks each of them again in a new state. If every statement returns
// the rows the request read and every condition holds, the request would
// make the same reads in the same order and give byte-identical answers:
// the request path is deterministic given those inputs, and a statement's
// next statement depends only on rows already read (the verifying traces of
// build systems such as Shake). A missing row that appears is a statement
// that returns one more row, so absence is covered too.
//
// A Trace is written by one request, whose resolvers may run concurrently,
// and then only read, from any goroutine.
package readtrace

import (
	"cmp"
	"context"
	"database/sql/driver"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/fnv"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
)

// ErrVerify means an input of a trace couldn't be read again.
var ErrVerify = errors.New("verify a read trace")

// Row is the hash of one row a statement returned: its values with their
// types, in column order. 128 bits of FNV-1a: the trace only has to tell the
// twin's own rows apart, and is compared within one process.
type Row [16]byte

// HashRow hashes a row as a driver returned it.
func HashRow(vals []driver.Value) Row {
	h := fnv.New128a()
	var b [8]byte
	for _, v := range vals {
		switch x := v.(type) {
		case nil:
			_, _ = h.Write([]byte{'n'})
		case int64:
			binary.LittleEndian.PutUint64(b[:], uint64(x)) //nolint:gosec // G115: the bits, not the value
			_, _ = h.Write([]byte{'i'})
			_, _ = h.Write(b[:])
		case float64:
			binary.LittleEndian.PutUint64(b[:], math.Float64bits(x))
			_, _ = h.Write([]byte{'f'})
			_, _ = h.Write(b[:])
		case bool:
			if x {
				_, _ = h.Write([]byte{'t'})
			} else {
				_, _ = h.Write([]byte{'F'})
			}
		case string:
			writeLen(h, 's', len(x))
			_, _ = h.Write([]byte(x))
		case []byte:
			writeLen(h, 'b', len(x))
			_, _ = h.Write(x)
		case time.Time:
			s := x.Format(time.RFC3339Nano)
			writeLen(h, 'T', len(s))
			_, _ = h.Write([]byte(s))
		default:
			s := fmt.Sprintf("%T %#v", x, x)
			writeLen(h, '?', len(s))
			_, _ = h.Write([]byte(s))
		}
	}
	var r Row
	copy(r[:], h.Sum(nil))
	return r
}

func writeLen(h interface{ Write([]byte) (int, error) }, tag byte, n int) {
	var b [9]byte
	b[0] = tag
	binary.LittleEndian.PutUint64(b[1:], uint64(n)) //nolint:gosec // G115: a length
	_, _ = h.Write(b[:])
}

// Key is how a statement and its arguments are told apart: the text, then
// each argument with its type.
func Key(query string, args []any) string {
	var b strings.Builder
	b.WriteString(query)
	for _, a := range args {
		b.WriteByte(0)
		fmt.Fprintf(&b, "%T %#v", a, a)
	}
	return b.String()
}

// Read is one statement a request ran and what it read of the rows: the
// first len(Rows) rows, and with EOF, that there were no more.
type Read struct {
	Query string
	Args  []any
	Rows  []Row
	EOF   bool
}

// Budget is a condition on a rate-limit budget: the subject (its kind, as
// internal/ratelimit numbers them, and key) has at least Cost left of the
// resource.
type Budget struct {
	Kind     int
	Key      string
	Resource string
	Cost     int
}

// clockCond is a condition on the clock: now is before At (Want), or not;
// or, with exact, now is At.
type clockCond struct {
	at    int64 // UnixNano, so the condition is comparable
	exact bool
	want  bool
}

func (c clockCond) holds(now time.Time) bool {
	if c.exact {
		return now.UnixNano() == c.at
	}
	return now.Before(time.Unix(0, c.at)) == c.want
}

func (c clockCond) String() string {
	at := time.Unix(0, c.at).UTC().Format(time.RFC3339Nano)
	switch {
	case c.exact:
		return "the clock is " + at
	case c.want:
		return "the clock is before " + at
	default:
		return "the clock is at or after " + at
	}
}

func compareClock(a, b clockCond) int {
	return cmp.Or(cmp.Compare(a.at, b.at), cmp.Compare(b2i(a.exact), b2i(b.exact)), cmp.Compare(b2i(a.want), b2i(b.want)))
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Trace is what one request read. The zero value is not usable: use New.
type Trace struct {
	mu         sync.RWMutex
	reads      map[string]*Read
	clock      map[clockCond]bool
	budgets    map[Budget]bool
	incomplete string
}

// New returns an empty trace.
func New() *Trace {
	return &Trace{reads: map[string]*Read{}, clock: map[clockCond]bool{}, budgets: map[Budget]bool{}}
}

type traceKey struct{}

// With returns ctx carrying t: a request whose context carries a trace is
// recorded in it (internal/server).
func With(ctx context.Context, t *Trace) context.Context {
	return context.WithValue(ctx, traceKey{}, t)
}

// From is the trace With put in ctx, or nil.
func From(ctx context.Context) *Trace {
	t, _ := ctx.Value(traceKey{}).(*Trace)
	return t
}

// AddRead records that the request ran a statement and read rows of it. The
// same statement read twice is one read: the longer of the two, which must
// begin with the shorter (one request sees one state), or the trace is
// incomplete.
func (t *Trace) AddRead(query string, args []any, rows []Row, eof bool) {
	k := Key(query, args)
	t.mu.Lock()
	defer t.mu.Unlock()
	r, ok := t.reads[k]
	if !ok {
		t.reads[k] = &Read{Query: query, Args: args, Rows: rows, EOF: eof}
		return
	}
	short, long := r.Rows, rows
	if len(short) > len(long) {
		short, long = long, short
	}
	if !slices.Equal(short, long[:len(short)]) || (r.EOF && len(rows) > len(r.Rows)) || (eof && len(r.Rows) > len(rows)) {
		t.incompleteLocked("one statement returned different rows within the request: " + firstLine(query))
		return
	}
	if len(rows) > len(r.Rows) {
		r.Rows = rows
	}
	r.EOF = r.EOF || eof
}

// ClockBefore records that the request asked whether now is before at, and
// got before.
func (t *Trace) ClockBefore(at time.Time, before bool) {
	t.addClock(clockCond{at: at.UnixNano(), want: before})
}

// ClockIs records that the request read the clock's now itself.
func (t *Trace) ClockIs(now time.Time) {
	t.addClock(clockCond{at: now.UnixNano(), exact: true})
}

func (t *Trace) addClock(c clockCond) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.clock[c] = true
}

// Covers records that the request needed a budget to cover a cost.
func (t *Trace) Covers(b Budget) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.budgets[b] = true
}

// Incomplete records that the trace can't be verified, and why. The first
// reason is kept.
func (t *Trace) Incomplete(reason string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.incompleteLocked(reason)
}

func (t *Trace) incompleteLocked(reason string) {
	if t.incomplete == "" {
		t.incomplete = reason
	}
}

// Why is why the trace is incomplete, or "" if it isn't.
func (t *Trace) Why() string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.incomplete
}

// Reads are the statements the request ran, in the order of their keys.
func (t *Trace) Reads() []Read {
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := make([]Read, 0, len(t.reads))
	for _, k := range slices.Sorted(maps.Keys(t.reads)) {
		out = append(out, *t.reads[k])
	}
	return out
}

// Inputs are what Verify asks a state of the twin.
type Inputs interface {
	// Rows is every row a statement returns now.
	Rows(query string, args []any) ([]Row, error)
	// Now is the clock's now.
	Now() time.Time
	// Covers says whether a budget covers its cost now.
	Covers(b Budget) (bool, error)
}

// Verify says whether the trace holds in the state in reads: "" if every
// statement returns the rows the request read and every condition on the
// clock and the budgets holds, or else the first input that doesn't (an
// incomplete trace never holds).
func (t *Trace) Verify(in Inputs) (string, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if t.incomplete != "" {
		return "incomplete: " + t.incomplete, nil
	}
	if len(t.clock) > 0 {
		now := in.Now()
		for _, c := range slices.SortedFunc(maps.Keys(t.clock), compareClock) {
			if !c.holds(now) {
				return "no longer " + c.String(), nil
			}
		}
	}
	for b := range t.budgets {
		ok, err := in.Covers(b)
		if err != nil {
			return "", fmt.Errorf("%w: budget: %w", ErrVerify, err)
		}
		if !ok {
			return fmt.Sprintf("the %s budget of %q no longer covers %d", b.Resource, b.Key, b.Cost), nil
		}
	}
	for _, k := range slices.Sorted(maps.Keys(t.reads)) {
		r := t.reads[k]
		now, err := in.Rows(r.Query, r.Args)
		if err != nil {
			return "", fmt.Errorf("%w: %s: %w", ErrVerify, firstLine(r.Query), err)
		}
		if len(now) < len(r.Rows) || !slices.Equal(now[:len(r.Rows)], r.Rows) || r.EOF && len(now) != len(r.Rows) {
			return fmt.Sprintf("the rows of %s (%v) changed", firstLine(r.Query), r.Args), nil
		}
	}
	return "", nil
}

// String summarises the trace's inputs, for a failure message.
func (t *Trace) String() string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	var parts []string
	if t.incomplete != "" {
		parts = append(parts, "incomplete: "+t.incomplete)
	}
	parts = append(parts, fmt.Sprintf("%d statements", len(t.reads)))
	for _, c := range slices.SortedFunc(maps.Keys(t.clock), compareClock) {
		parts = append(parts, c.String())
	}
	for _, b := range slices.SortedFunc(maps.Keys(t.budgets), func(a, b Budget) int { return strings.Compare(a.Key+a.Resource, b.Key+b.Resource) }) {
		parts = append(parts, fmt.Sprintf("%q has %d of %s", b.Key, b.Cost, b.Resource))
	}
	return strings.Join(parts, "; ")
}

// firstLine is a statement's text on one line, cut short, for a message.
func firstLine(q string) string {
	q = strings.Join(strings.Fields(q), " ")
	if len(q) > 120 {
		q = q[:120] + "..."
	}
	return q
}

// Seen is the rows each statement returns in one state, so that many traces
// verified against the state run each statement once (all the twins a test
// has after the same steps hold the same rows). It is safe for concurrent
// use.
type Seen struct {
	mu   sync.Mutex
	rows map[string][]Row
}

// NewSeen returns an empty record.
func NewSeen() *Seen { return &Seen{rows: map[string][]Row{}} }

// Rows is the rows of a statement in this state: from the record, or from
// fetch, which the record then keeps.
func (s *Seen) Rows(query string, args []any, fetch func() ([]Row, error)) ([]Row, error) {
	k := Key(query, args)
	s.mu.Lock()
	r, ok := s.rows[k]
	s.mu.Unlock()
	if ok {
		return r, nil
	}
	r, err := fetch()
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.rows[k] = r
	s.mu.Unlock()
	return r, nil
}

// Len is how many statements the record holds.
func (s *Seen) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.rows)
}
