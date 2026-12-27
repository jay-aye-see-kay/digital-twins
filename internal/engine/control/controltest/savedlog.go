package controltest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// A Running is a twin SavedLogs made, and what it does by itself between two
// requests, such as sending webhooks: nil if nothing.
type Running struct {
	*engine.Shell

	Work func() error
	// Mint has the twin make what only it can, a token, an ID or a secret, and is what it
	// made: never what it made before, in the log that it was loaded from too, and the same
	// as another twin of that log.
	Mint func() ([]string, error)
}

// SavedLogs is the property that a twin's saved log always loads, and gives the same
// twin: at random moments of a random run, live and scheduled events, batches and
// moves of the clock, the log is loaded into another twin, which saves the same bytes,
// and the two go on alike from there.
type SavedLogs struct {
	Runs  int
	Start time.Time
	// Seed is what each run begins with, and New makes a twin of a seed.
	Seed []byte
	New  func(clk *clock.Clock, seed io.Reader, refusals eventlog.Refusals) (Running, error)
	// Refuses has some of what the twins make themselves refused. Without it, one that is
	// fails the run, as the twin breaks.
	Refuses bool
	// Next is an event somebody may cause, of few names, so that events spoil each
	// other: it is often one the twin refuses. The events are those recorded.
	Next func(r *rng.Source, recorded []eventlog.Event) (actor string, p eventlog.Payload)
}

// seen is what the runs came upon, so that a property that tests nothing fails: a few
// runs may.
type seen struct{ reloads, marked, droppedAtLoad, dropped, refused, refusedOwn, madeLater int }

// errUnlucky is refuse's.
var errUnlucky = errors.New("refused by the test")

// refuse has the twins of a run refuse some of the events that they make themselves, and go
// on: in every other run some types of them always, as a rule that is wrong does, and else
// one here and there, which may be made later.
func (s SavedLogs) refuse(run int) eventlog.Refusals {
	if !s.Refuses {
		return eventlog.Refusals{}
	}
	return eventlog.Refusals{GoOn: true, Also: func(ev eventlog.Event) error {
		of := ev.Seq
		if run%2 == 1 {
			of = int64(run)
		}
		h := fnv.New32a()
		_, _ = fmt.Fprint(h, of, ev.Type())
		if h.Sum32()%5 < 2 {
			return errUnlucky
		}
		return nil
	}}
}

// pair is a twin, and one made of its saved log, which has to go on as it does.
type pair struct {
	SavedLogs
	*seen

	t       *testing.T
	r       *rng.Source
	step    time.Duration
	refuse  eventlog.Refusals
	a, b    Running
	before  int // the events a had dropped as b was made
	history []string
	minted  map[string]bool
}

// Test runs it.
func (s SavedLogs) Test(t *testing.T) {
	t.Helper()
	var all seen
	for n := range s.Runs {
		p := &pair{SavedLogs: s, seen: &all, t: t, r: rng.New(uint64(n)), step: time.Duration(n%3) * time.Second, refuse: s.refuse(n), minted: map[string]bool{}}
		p.run()
	}
	t.Logf("%+v", all)
	if s.Runs >= 10 && (all.reloads == 0 || all.marked == 0 || all.droppedAtLoad == 0 || all.dropped == 0 || all.refused == 0) {
		t.Errorf("the runs came upon too little: %+v", all)
	}
	if s.Refuses && (all.refusedOwn == 0 || all.madeLater == 0) {
		t.Errorf("the twins made no event that was refused, or none of those later: %+v", all)
	}
}

func (p *pair) load(at time.Time, seed []byte) Running {
	p.t.Helper()
	clk, err := clock.NewStep(at, p.step)
	if err != nil {
		p.fatalf("%v", err)
	}
	tw, err := p.New(clk, bytes.NewReader(seed), p.refuse)
	if err != nil {
		p.fatalf("a saved log doesn't load at %s: %v\n%s", at.Format(time.RFC3339), err, tail(seed))
	}
	return tw
}

func (p *pair) run() {
	p.t.Helper()
	p.a, p.b = p.load(p.Start, p.Seed), p.load(p.Start, p.Seed)
	defer func() { p.close(p.a); p.close(p.b) }()
	for range 40 {
		p.both(p.move())
		saved := p.alike()
		if p.r.IntN(5) == 0 {
			p.reload(saved)
			p.alike()
			p.mint()
			p.alike()
		}
	}
}

// both does one thing to each twin, which has to answer alike.
func (p *pair) both(what string, do func(Running) string) {
	p.t.Helper()
	p.history = append(p.history, what)
	if a, b := do(p.a), do(p.b); a != b {
		p.fatalf("the twin answers\n%s\nand the loaded one\n%s", a, b)
	} else if strings.HasPrefix(a, "refused") {
		p.refused++
	}
}

// mint has each twin make something new.
func (p *pair) mint() {
	p.t.Helper()
	p.history = append(p.history, "mint")
	a, err := p.a.Mint()
	if err != nil {
		p.fatalf("the twin mints: %v", err)
	}
	b, err := p.b.Mint()
	if err != nil {
		p.fatalf("the loaded one mints: %v", err)
	}
	if !slices.Equal(a, b) {
		p.fatalf("the twin mints %q and the loaded one %q", a, b)
	}
	for _, made := range a {
		if p.minted[made] {
			p.fatalf("%q is minted again", made)
		}
		p.minted[made] = true
	}
}

// move is the next thing that happens.
func (p *pair) move() (what string, do func(Running) string) {
	now, recorded := p.a.ReadClock().Now, p.a.EventsAfter(0)
	switch n := p.r.IntN(20); {
	case n < 3:
		d := []time.Duration{time.Second, time.Minute, 7 * time.Minute, time.Hour, 7 * time.Hour}[p.r.IntN(5)]
		return "advance " + d.String(), func(tw Running) string {
			_, dropped, err := tw.AdvanceClock(d)
			return fmt.Sprint(drops(dropped), err)
		}
	case n == 3 && p.r.IntN(8) == 0:
		end := time.Date(9999, 12, 31, 23, 59, 50, 0, time.UTC)
		return "the end of time", func(tw Running) string {
			_, dropped, err := tw.SetClock(end)
			return fmt.Sprint(drops(dropped), err)
		}
	default:
		var lines strings.Builder
		for range 1 + p.r.IntN(3)/2 {
			lines.WriteString(p.line(now, recorded))
		}
		return lines.String(), func(tw Running) string {
			appended, line, err := tw.Append(strings.NewReader(lines.String()))
			if err != nil {
				return fmt.Sprintf("refused: line %d: %v", line, err)
			}
			raw, err := json.Marshal(appended)
			return fmt.Sprint(string(raw), err)
		}
	}
}

// line is an event now, or in the next quarter of an hour or so.
func (p *pair) line(now time.Time, recorded []eventlog.Event) string {
	actor, payload := p.Next(p.r, recorded)
	line := map[string]any{"actor": actor, "type": payload.EventType(), "payload": payload}
	if at := now.Add(time.Duration(1+p.r.IntN(20)) * 45 * time.Second); p.r.IntN(2) == 0 && at.Year() <= 9999 {
		line["at"] = at
	}
	raw, err := json.Marshal(line)
	if err != nil {
		p.fatalf("%v", err)
	}
	return string(raw) + "\n"
}

// alike checks that the twins are, and gives the log they save.
func (p *pair) alike() []byte {
	p.t.Helper()
	for _, tw := range []Running{p.a, p.b} {
		if tw.Work != nil {
			if err := tw.Work(); err != nil {
				p.fatalf("work: %v", err)
			}
		}
	}
	a, b := p.save(p.a), p.save(p.b)
	if !bytes.Equal(a, b) {
		p.fatalf("the twin saves\n%s\nand the loaded one\n%s", tail(a), tail(b))
	}
	before, after := drops(p.a.Dropped()[p.before:]), drops(p.b.Dropped())
	if !slices.Equal(before, after) {
		p.fatalf("the twin dropped\n%s\nand the loaded one\n%s", before, after)
	}
	if own, theirs := p.own(p.a), p.own(p.b); own != theirs {
		p.fatalf("the twin refused of its own\n%s\nand the loaded one\n%s", own, theirs)
	}
	return a
}

// own is what a twin refused of its own.
func (p *pair) own(tw Running) string {
	p.t.Helper()
	var out strings.Builder
	for _, r := range tw.RefusedOwn() {
		raw, err := r.Event.MarshalJSON()
		if err != nil {
			p.fatalf("%v", err)
		}
		fmt.Fprintf(&out, "after %d %s\n", r.After, raw)
	}
	return out.String()
}

// reload makes the second twin again of what the first saves. One made of it on a
// later clock is the one that is moved there.
func (p *pair) reload(saved []byte) {
	p.t.Helper()
	p.history = append(p.history, "reload")
	p.reloads++
	p.marked += bytes.Count(saved, []byte(`"may_drop":true`))
	if at, err := command.SeedEnd(saved); err != nil || !at.Equal(p.a.ReadClock().Now) {
		p.fatalf("the saved log would go on at %s, and the twin is at %s (%v)", at, p.a.ReadClock().Now, err)
	}
	own := p.a.RefusedOwn()
	p.refusedOwn += len(own)
	for _, r := range own {
		if slices.ContainsFunc(p.a.EventsAfter(r.After), func(ev eventlog.Event) bool {
			return ev.Type() == r.Event.Type() && reflect.DeepEqual(ev.Payload, r.Event.Payload)
		}) {
			p.madeLater++
		}
	}
	p.close(p.b)
	now := p.a.ReadClock().Now
	p.before = len(p.a.Dropped())
	p.dropped += p.before

	later := now.Add(15 * time.Minute)
	if later.Year() > 9999 {
		p.b = p.load(now, saved)
		return
	}
	moved, there := p.load(now, saved), p.load(later, saved)
	if _, _, err := moved.SetClock(later); err != nil {
		p.fatalf("%v", err)
	}
	if a, b := p.save(moved), p.save(there); !bytes.Equal(a, b) {
		p.fatalf("moved to %s it saves\n%s\nand loaded there\n%s", later.Format(time.RFC3339), tail(a), tail(b))
	}
	if a, b := drops(moved.Dropped()), drops(there.Dropped()); !slices.Equal(a, b) {
		p.fatalf("moved to %s it dropped\n%s\nand loaded there\n%s", later.Format(time.RFC3339), a, b)
	}
	p.droppedAtLoad += len(there.Dropped())
	p.close(moved)
	p.close(there)
	p.b = p.load(now, saved)
}

func (p *pair) save(tw Running) []byte {
	p.t.Helper()
	var out bytes.Buffer
	if err := tw.Save(&out); err != nil {
		p.fatalf("save: %v", err)
	}
	return out.Bytes()
}

func (p *pair) close(tw Running) {
	p.t.Helper()
	if err := tw.Close(); err != nil {
		p.t.Error(err)
	}
}

func (p *pair) fatalf(format string, args ...any) {
	p.t.Helper()
	p.t.Fatalf("%s\nafter, with a step of %s:\n%s", fmt.Sprintf(format, args...), p.step, strings.Join(p.history, "\n"))
}

func drops(dropped []eventlog.Dropped) []string {
	out := make([]string, len(dropped))
	for i, d := range dropped {
		out[i] = fmt.Sprintf("%s at %s: %v", d.Event.Type(), d.Event.At.Format(time.RFC3339), d.Err)
	}
	return out
}

// tail is the end of a log, where the scheduled events are.
func tail(log []byte) []byte {
	lines := bytes.SplitAfter(log, []byte("\n"))
	return bytes.Join(lines[max(0, len(lines)-30):], nil)
}
