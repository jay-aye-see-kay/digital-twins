package eventlog_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

var errBanned = errors.New("banned word")

// note is a payload for a toy domain, so the log is tested without GitHub.
type note struct {
	Text string `json:"text"`
}

func (note) EventType() eventlog.Type { return "note" }

type other struct{}

func (other) EventType() eventlog.Type { return "other" }

// clash claims the type "note", to test duplicate registration.
type clash struct{}

func (clash) EventType() eventlog.Type { return "note" }

type noteDomain struct {
	applied []string
}

func (*noteDomain) Payloads() []eventlog.Payload { return []eventlog.Payload{note{}} }

// Check has three rules, so tests can make events valid or invalid by what
// happened before them: "banned" never passes; "needs:X" needs a note X;
// and a note "k=v" needs a key k nobody has used.
func (d *noteDomain) Check(ev eventlog.Event) error {
	n, ok := ev.Payload.(note)
	if !ok {
		return nil
	}
	if strings.Contains(n.Text, "banned") {
		return errBanned
	}
	if need, ok := strings.CutPrefix(n.Text, "needs:"); ok && !slices.Contains(d.applied, need) {
		return fmt.Errorf("%w: %s", eventlog.ErrReference, need)
	}
	if key, _, ok := strings.Cut(n.Text, "="); ok {
		for _, a := range d.applied {
			if k, _, _ := strings.Cut(a, "="); k == key && strings.Contains(a, "=") {
				return fmt.Errorf("%w: key %s", eventlog.ErrExists, key)
			}
		}
	}
	return nil
}

func (d *noteDomain) Apply(ev eventlog.Event) {
	d.applied = append(d.applied, ev.Payload.(note).Text) //nolint:forcetypeassert // the log only applies registered payloads
}

type otherDomain struct{}

func (otherDomain) Payloads() []eventlog.Payload { return []eventlog.Payload{other{}} }
func (otherDomain) Check(eventlog.Event) error   { return nil }
func (otherDomain) Apply(eventlog.Event)         {}

type clashDomain struct{ otherDomain }

func (clashDomain) Payloads() []eventlog.Payload { return []eventlog.Payload{clash{}} }

// stepClock returns t0, then t0+step, and so on.
type stepClock struct {
	next time.Time
	step time.Duration
}

func (c *stepClock) Now() time.Time             { return c.next }
func (c *stepClock) Advance()                   { c.next = c.next.Add(c.step) }
func (c *stepClock) CloneClock() eventlog.Clock { cp := *c; return &cp }

func start() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }

// notes is a factory for the toy domains. The first noteDomain it builds is
// the log's own (later ones are dry runs), and is kept in main.
type notes struct{ main *noteDomain }

func (n *notes) build() []eventlog.Domain {
	d := &noteDomain{}
	if n.main == nil {
		n.main = d
	}
	return []eventlog.Domain{d, otherDomain{}}
}

func newLog(t *testing.T, step time.Duration) (*eventlog.Log, *noteDomain) {
	t.Helper()
	n := &notes{}
	l, err := eventlog.New(&stepClock{next: start(), step: step}, n.build)
	if err != nil {
		t.Fatal(err)
	}
	return l, n.main
}

func noteFactory() []eventlog.Domain { return (&notes{}).build() }

func appendNote(t *testing.T, l *eventlog.Log, text string) eventlog.Event {
	t.Helper()
	ev, err := l.Append(eventlog.Draft{Actor: "alice", Payload: note{Text: text}})
	if err != nil {
		t.Fatalf("append %q: %v", text, err)
	}
	return ev
}

func TestAppendNumbersAndStampsEvents(t *testing.T) {
	t.Parallel()

	l, d := newLog(t, time.Second)
	first := appendNote(t, l, "one")
	second := appendNote(t, l, "two")

	if first.Seq != 1 || second.Seq != 2 {
		t.Errorf("sequences = %d, %d, want 1, 2", first.Seq, second.Seq)
	}
	if !first.At.Equal(start()) || !second.At.Equal(start().Add(time.Second)) {
		t.Errorf("timestamps = %s, %s", first.At, second.At)
	}
	if l.Len() != 2 || len(d.applied) != 2 || d.applied[1] != "two" {
		t.Errorf("log has %d events, domain applied %v", l.Len(), d.applied)
	}
}

func TestSameSecondTiesAreAllowed(t *testing.T) {
	t.Parallel()

	l, _ := newLog(t, 0)
	a, b := appendNote(t, l, "one"), appendNote(t, l, "two")
	if !a.At.Equal(b.At) || a.Seq >= b.Seq {
		t.Errorf("want equal timestamps and rising sequence, got %v/%d and %v/%d", a.At, a.Seq, b.At, b.Seq)
	}
}

func TestAppendWithExplicitTimestamp(t *testing.T) {
	t.Parallel()

	future := start().Add(48 * time.Hour)
	l, err := eventlog.New(nil, noteFactory)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := l.Append(eventlog.Draft{Actor: "alice", At: future, Payload: note{Text: "later"}})
	if err != nil {
		t.Fatal(err)
	}
	if !ev.At.Equal(future) {
		t.Errorf("At = %s, want %s", ev.At, future)
	}
	_, err = l.Append(eventlog.Draft{Actor: "alice", Payload: note{}})
	if !errors.Is(err, eventlog.ErrNoClock) {
		t.Errorf("an unstamped draft with no clock: error = %v, want ErrNoClock", err)
	}
}

func TestAppendRejectsInvalidEventsAndRecordsNothing(t *testing.T) {
	t.Parallel()

	local := time.FixedZone("plus1", 3600)
	tests := []struct {
		name  string
		draft eventlog.Draft
		want  error
	}{
		{"no actor", eventlog.Draft{Payload: note{}}, eventlog.ErrInvalid},
		{"no payload", eventlog.Draft{Actor: "alice"}, eventlog.ErrInvalid},
		{"unregistered type", eventlog.Draft{Actor: "alice", Payload: clash{}}, eventlog.ErrInvalid},
		{"domain refuses", eventlog.Draft{Actor: "alice", Payload: note{Text: "banned"}}, errBanned},
		{"sub-second timestamp", eventlog.Draft{Actor: "alice", At: start().Add(time.Millisecond), Payload: note{}}, eventlog.ErrTimestamp},
		{"non-UTC timestamp", eventlog.Draft{Actor: "alice", At: start().In(local), Payload: note{}}, eventlog.ErrTimestamp},
		{"timestamp before the last event", eventlog.Draft{Actor: "alice", At: start().Add(-time.Second), Payload: note{}}, eventlog.ErrTimestamp},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			l, d := newLog(t, time.Second)
			appendNote(t, l, "first")
			// The clock has moved on from t0, so the last event is at t0.
			_, err := l.Append(tt.draft)
			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
			if l.Len() != 1 || len(d.applied) != 1 {
				t.Errorf("a rejected event was recorded: %d events, applied %v", l.Len(), d.applied)
			}
			if ev := appendNote(t, l, "second"); ev.Seq != 2 {
				t.Errorf("the sequence skipped to %d after a rejection", ev.Seq)
			}
		})
	}
}

func TestUnknownTypeIsReported(t *testing.T) {
	t.Parallel()

	l, err := eventlog.New(nil, func() []eventlog.Domain { return []eventlog.Domain{&noteDomain{}} })
	if err != nil {
		t.Fatal(err)
	}
	_, err = l.Append(eventlog.Draft{Actor: "alice", At: start(), Payload: other{}})
	if !errors.Is(err, eventlog.ErrUnknownType) {
		t.Errorf("error = %v, want ErrUnknownType", err)
	}
}

func TestNewRejectsDuplicateTypes(t *testing.T) {
	t.Parallel()

	_, err := eventlog.New(nil, func() []eventlog.Domain { return []eventlog.Domain{&noteDomain{}, clashDomain{}} })
	if !errors.Is(err, eventlog.ErrDuplicateType) {
		t.Errorf("error = %v, want ErrDuplicateType", err)
	}
}

func TestEventsAndAfterReturnCopies(t *testing.T) {
	t.Parallel()

	l, _ := newLog(t, time.Second)
	for _, s := range []string{"a", "b", "c"} {
		appendNote(t, l, s)
	}
	if got := l.After(1); len(got) != 2 || got[0].Seq != 2 {
		t.Errorf("After(1) = %v", got)
	}
	if got := l.After(3); got != nil {
		t.Errorf("After(3) = %v, want nil", got)
	}
	if got := l.After(-5); len(got) != 3 {
		t.Errorf("After(-5) has %d events, want 3", len(got))
	}
	all := l.Events()
	all[0].Actor = "mallory"
	if l.Events()[0].Actor != "alice" {
		t.Error("Events exposed the log's own storage")
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	t.Parallel()

	l, _ := newLog(t, time.Second)
	for _, s := range []string{"a", "b with \"quotes\" and \n newline", "c"} {
		appendNote(t, l, s)
	}
	var saved bytes.Buffer
	if err := l.Save(&saved); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(saved.String(), "\n"); got != 3 {
		t.Errorf("saved %d lines, want 3:\n%s", got, saved.String())
	}
	first, _, _ := strings.Cut(saved.String(), "\n")
	if want := `{"seq":1,"at":"2026-01-02T03:04:05Z","actor":"alice","type":"note","payload":{"text":"a"}}`; first != want {
		t.Errorf("first line = %s, want %s", first, want)
	}

	n := &notes{}
	// A saved log is loaded with a clock at or after its last event, or the
	// later events would count as scheduled (see schedule_test.go).
	loaded, err := eventlog.Load(bytes.NewReader(saved.Bytes()), &stepClock{next: start().Add(2 * time.Second), step: time.Second}, n.build)
	if err != nil {
		t.Fatal(err)
	}
	if len(n.main.applied) != 3 {
		t.Errorf("loading applied %d events, want 3", len(n.main.applied))
	}
	var again bytes.Buffer
	if err := loaded.Save(&again); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(saved.Bytes(), again.Bytes()) {
		t.Errorf("round trip changed the bytes:\n%s\n%s", saved.String(), again.String())
	}
	// Appending after a load continues the sequence.
	ev, err := loaded.Append(eventlog.Draft{Actor: "alice", Payload: note{Text: "d"}})
	if err != nil || ev.Seq != 4 || !ev.At.Equal(start().Add(2*time.Second)) {
		t.Errorf("append after load = seq %d at %s, %v; want 4 at the clock's now", ev.Seq, ev.At, err)
	}
	// An event dated before the last one is refused, not reordered.
	_, err = loaded.Append(eventlog.Draft{Actor: "alice", At: start(), Payload: note{Text: "e"}})
	if !errors.Is(err, eventlog.ErrTimestamp) {
		t.Errorf("a draft before the last event: error = %v, want ErrTimestamp", err)
	}
}

func TestLoadAcceptsAMissingFinalNewline(t *testing.T) {
	t.Parallel()

	line := `{"seq":1,"at":"2026-01-02T03:04:05Z","actor":"alice","type":"note","payload":{"text":"a"}}`
	l, err := eventlog.Load(strings.NewReader(line), nil, noteFactory)
	if err != nil {
		t.Fatal(err)
	}
	if l.Len() != 1 {
		t.Errorf("loaded %d events, want 1", l.Len())
	}
}

// TestTheInstallationRoundTrips: an event's installation (the one a bot
// acted through) is in its line after the actor, and loads back.
func TestTheInstallationRoundTrips(t *testing.T) {
	t.Parallel()

	line := `{"seq":1,"at":"2026-01-02T03:04:05Z","actor":"alice","installation":7,"type":"note","payload":{"text":"a"}}`
	l, err := eventlog.Load(strings.NewReader(line), nil, noteFactory)
	if err != nil {
		t.Fatal(err)
	}
	var saved bytes.Buffer
	if err := l.Save(&saved); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(saved.String()); got != line {
		t.Errorf("saved %s, want %s", got, line)
	}
	if _, err := l.Append(eventlog.Draft{Actor: "alice", At: start(), Installation: -1, Payload: note{Text: "b"}}); !errors.Is(err, eventlog.ErrInvalid) {
		t.Errorf("a negative installation: %v, want ErrInvalid", err)
	}
}

func TestLoadFailsLoudly(t *testing.T) {
	t.Parallel()

	good := func(seq, at, rest string) string {
		return `{"seq":` + seq + `,"at":"` + at + `","actor":"alice","type":"note",` + rest + "}\n"
	}
	first := good("1", "2026-01-02T03:04:05Z", `"payload":{"text":"a"}`)
	tests := []struct {
		name  string
		input string
		want  error
		line  string
	}{
		{"not JSON", first + "nonsense\n", eventlog.ErrDecode, "line 2:"},
		{"unknown event field", first + `{"seq":2,"at":"2026-01-02T03:04:05Z","actor":"a","type":"note","payload":{},"extra":1}` + "\n", eventlog.ErrDecode, "line 2:"},
		{"unknown payload field", first + good("2", "2026-01-02T03:04:05Z", `"payload":{"txt":"b"}`), eventlog.ErrDecode, "line 2:"},
		{"null payload", first + good("2", "2026-01-02T03:04:05Z", `"payload":null`), eventlog.ErrDecode, "line 2:"},
		{"missing payload", first + good("2", "2026-01-02T03:04:05Z", `"x":0`), eventlog.ErrDecode, "line 2:"},
		{"unknown type", `{"seq":1,"at":"2026-01-02T03:04:05Z","actor":"a","type":"nope","payload":{}}` + "\n", eventlog.ErrUnknownType, "line 1:"},
		{"sequence gap", first + good("3", "2026-01-02T03:04:05Z", `"payload":{}`), eventlog.ErrSequence, "line 2:"},
		{"repeated sequence", first + first, eventlog.ErrSequence, "line 2:"},
		{"timestamp goes backwards", first + good("2", "2026-01-02T03:04:04Z", `"payload":{}`), eventlog.ErrTimestamp, "line 2:"},
		{"sub-second timestamp", good("1", "2026-01-02T03:04:05.5Z", `"payload":{}`), eventlog.ErrTimestamp, "line 1:"},
		{"offset timestamp", good("1", "2026-01-02T03:04:05+01:00", `"payload":{}`), eventlog.ErrTimestamp, "line 1:"},
		{"no actor", `{"seq":1,"at":"2026-01-02T03:04:05Z","type":"note","payload":{}}` + "\n", eventlog.ErrInvalid, "line 1:"},
		{"domain refuses", first + good("2", "2026-01-02T03:04:05Z", `"payload":{"text":"banned"}`), errBanned, "line 2:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			l, err := eventlog.Load(strings.NewReader(tt.input), nil, noteFactory)
			if l != nil {
				t.Error("a failed Load returned a log")
			}
			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
			if !strings.HasPrefix(err.Error(), tt.line) {
				t.Errorf("error %q doesn't start with %q", err, tt.line)
			}
		})
	}
}

func TestIdenticalDraftsGiveIdenticalBytes(t *testing.T) {
	t.Parallel()

	build := func() string {
		l, _ := newLog(t, time.Second)
		for _, s := range []string{"a", "b", "c"} {
			appendNote(t, l, s)
		}
		var buf bytes.Buffer
		if err := l.Save(&buf); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	first, second := build(), build()
	if first != second {
		t.Error("two runs from the same inputs differ")
	}
}

func TestRejectedAppendDoesNotAdvanceTheClock(t *testing.T) {
	t.Parallel()

	l, _ := newLog(t, time.Second)
	if _, err := l.Append(eventlog.Draft{Actor: "alice", Payload: note{Text: "banned"}}); !errors.Is(err, errBanned) {
		t.Fatalf("error = %v, want errBanned", err)
	}
	if ev := appendNote(t, l, "ok"); !ev.At.Equal(start()) {
		t.Errorf("first recorded event at %s, want %s: the rejection moved the clock", ev.At, start())
	}
	// An event with its own timestamp doesn't move the clock either.
	if _, err := l.Append(eventlog.Draft{Actor: "alice", At: start(), Payload: note{}}); err != nil {
		t.Fatal(err)
	}
	if ev := appendNote(t, l, "next"); !ev.At.Equal(start().Add(time.Second)) {
		t.Errorf("next stamped event at %s, want one step on", ev.At)
	}
}

// TestJudge: what Append would say, with nothing recorded and the clock where it was.
func TestJudge(t *testing.T) {
	t.Parallel()

	l, d := newLog(t, time.Second)
	appendNote(t, l, "first")
	for _, c := range []struct {
		draft eventlog.Draft
		want  error
	}{
		{eventlog.Draft{Actor: "alice", Payload: note{Text: "fine"}}, nil},
		{eventlog.Draft{Actor: "alice", Payload: note{Text: "banned"}}, errBanned},
		{eventlog.Draft{Payload: note{}}, eventlog.ErrInvalid},
		{eventlog.Draft{Actor: "alice"}, eventlog.ErrInvalid},
	} {
		if err := l.Judge(c.draft); !errors.Is(err, c.want) {
			t.Errorf("%+v: %v, want %v", c.draft, err, c.want)
		}
	}
	if l.Len() != 1 || len(d.applied) != 1 {
		t.Errorf("judging recorded something: %d events, applied %v", l.Len(), d.applied)
	}
	if ev := appendNote(t, l, "second"); ev.Seq != 2 || !ev.At.Equal(start().Add(time.Second)) {
		t.Errorf("the next is event %d at %s", ev.Seq, ev.At)
	}
	// What is due by now has happened to what is judged.
	if _, err := l.Append(eventlog.Draft{Actor: "alice", At: start().Add(3 * time.Second), Payload: note{Text: "due"}}); err != nil {
		t.Fatal(err)
	}
	appendNote(t, l, "third") // which moves the clock there
	if err := l.Judge(eventlog.Draft{Actor: "alice", Payload: note{}}); err != nil || l.Len() != 4 {
		t.Errorf("after the clock moved: %v, with %d events", err, l.Len())
	}
	unclocked, err := eventlog.New(nil, func() []eventlog.Domain { return []eventlog.Domain{&noteDomain{}} })
	if err != nil {
		t.Fatal(err)
	}
	if err := unclocked.Judge(eventlog.Draft{Actor: "alice", Payload: note{}}); !errors.Is(err, eventlog.ErrNoClock) {
		t.Errorf("with no clock: %v", err)
	}
}

type countObserver struct {
	seen []int64
	fail bool
}

var errRefused = errors.New("refused")

func (o *countObserver) Observe(ev eventlog.Event) error {
	if o.fail {
		return errRefused
	}
	o.seen = append(o.seen, ev.Seq)
	return nil
}

func TestObserversSeeEachAdmittedEventOnce(t *testing.T) {
	t.Parallel()

	l, d := newLog(t, time.Second)
	obs := &countObserver{}
	l.Subscribe(obs)
	appendNote(t, l, "a")
	if _, err := l.Append(eventlog.Draft{Actor: "alice", Payload: note{Text: "banned"}}); err == nil {
		t.Fatal("want a rejection")
	}
	appendNote(t, l, "b")
	if len(obs.seen) != 2 || obs.seen[0] != 1 || obs.seen[1] != 2 {
		t.Errorf("observer saw %v, want [1 2]", obs.seen)
	}

	// An observer that fails rejects the event: nothing is recorded or applied.
	obs.fail = true
	_, err := l.Append(eventlog.Draft{Actor: "alice", Payload: note{Text: "c"}})
	if !errors.Is(err, eventlog.ErrObserver) || !errors.Is(err, errRefused) {
		t.Errorf("error = %v, want ErrObserver wrapping the observer's error", err)
	}
	if l.Len() != 2 || len(d.applied) != 2 {
		t.Errorf("an event the observer refused was recorded: %d events", l.Len())
	}
	// An observer fault is fatal: the log refuses everything after it, even
	// once the observer recovers, until it is rebuilt.
	obs.fail = false
	if _, err := l.Append(eventlog.Draft{Actor: "alice", Payload: note{Text: "d"}}); !errors.Is(err, eventlog.ErrBroken) || !errors.Is(err, errRefused) {
		t.Errorf("append after the fault: error = %v, want ErrBroken wrapping the cause", err)
	}
	if _, err := l.Visible(); !errors.Is(err, eventlog.ErrBroken) {
		t.Errorf("Visible after the fault: error = %v, want ErrBroken", err)
	}
	if _, err := l.AdvanceClock(time.Second); !errors.Is(err, eventlog.ErrBroken) {
		t.Errorf("AdvanceClock after the fault: error = %v, want ErrBroken", err)
	}
}

func TestDecodeDraft(t *testing.T) {
	t.Parallel()

	l, _ := newLog(t, time.Second)
	draft, err := l.DecodeDraft([]byte(`{"actor":"alice","type":"note","payload":{"text":"hi"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !draft.At.IsZero() || draft.Actor != "alice" || draft.Payload != (note{Text: "hi"}) {
		t.Errorf("draft = %+v, want alice's note with no time (the log stamps it)", draft)
	}
	dated, err := l.DecodeDraft([]byte(`{"seq":0,"at":"2030-01-01T00:00:00Z","actor":"alice","type":"note","payload":{"text":"hi"}}`))
	if err != nil || !dated.At.Equal(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("dated draft = %+v, %v", dated, err)
	}

	bad := map[string]struct {
		line string
		want error
	}{
		"a sequence number":  {`{"seq":7,"actor":"alice","type":"note","payload":{"text":"hi"}}`, eventlog.ErrDecode},
		"an unknown field":   {`{"actor":"alice","type":"note","payload":{"text":"hi"},"extra":1}`, eventlog.ErrDecode},
		"an unknown payload": {`{"actor":"alice","type":"note","payload":{"txt":"hi"}}`, eventlog.ErrDecode},
		"not JSON":           {`nope`, eventlog.ErrDecode},
		"an unknown type":    {`{"actor":"alice","type":"nope","payload":{}}`, eventlog.ErrUnknownType},
		"a bad timestamp":    {`{"at":"yesterday","actor":"alice","type":"note","payload":{"text":"hi"}}`, eventlog.ErrTimestamp},
		"no payload":         {`{"actor":"alice","type":"note"}`, eventlog.ErrDecode},
	}
	for name, tc := range bad {
		if _, err := l.DecodeDraft([]byte(tc.line)); !errors.Is(err, tc.want) {
			t.Errorf("%s: error = %v, want %v", name, err, tc.want)
		}
	}
}

func TestEventMarshalsAsItsSavedLine(t *testing.T) {
	t.Parallel()

	l, _ := newLog(t, time.Second)
	ev := appendNote(t, l, "x")
	got, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	var saved bytes.Buffer
	if err := l.Save(&saved); err != nil {
		t.Fatal(err)
	}
	if want := strings.TrimSuffix(saved.String(), "\n"); string(got) != want {
		t.Errorf("json.Marshal(event) = %s, want the saved line %s", got, want)
	}
}

// kept is a payload that names a thing beside the log.
type kept struct {
	Name string `json:"name"`
}

func (kept) EventType() eventlog.Type { return "kept" }

// shelf is a Completer, whose things are there unless their name is "no" and
// more.
type shelf struct{ otherDomain }

func (shelf) Payloads() []eventlog.Payload { return []eventlog.Payload{kept{}} }

func (s shelf) Check(ev eventlog.Event) error {
	if m := s.Missing(ev.Payload); len(m) > 0 {
		return fmt.Errorf("%w: %s", eventlog.ErrReference, m[0])
	}
	return nil
}

func (shelf) Missing(p eventlog.Payload) []string {
	if k, ok := p.(kept); ok && strings.HasPrefix(k.Name, "no") {
		return []string{k.Name}
	}
	return nil
}

// A log that lacks what its events name fails on the first line that does, and
// says all it lacks.
func TestLoadListsWhatIsMissing(t *testing.T) {
	t.Parallel()
	build := func() []eventlog.Domain { return []eventlog.Domain{&noteDomain{}, shelf{}} }
	line := func(minute int, typ, payload string) string {
		return fmt.Sprintf(`{"at":"2026-01-02T03:%02d:00Z","actor":"alice","type":%q,"payload":%s}`+"\n", minute, typ, payload)
	}
	name := func(minute int, n string) string { return line(minute, "kept", `{"name":"`+n+`"}`) }
	const all = ". The whole log lacks 3: no1, no2, no3"
	for title, tt := range map[string]struct{ seed, line, missing string }{
		"recorded":              {name(1, "a") + name(2, "no1") + "\n" + name(2, "no2") + "not JSON\n" + name(3, "no1") + name(9, "no3"), "line 2: ", all},
		"scheduled":             {name(1, "a") + name(6, "b") + name(7, "no1") + name(7, "no2") + strings.TrimSpace(name(9, "no3")), "line 3: ", all},
		"refused for its words": {name(1, "a") + line(2, "note", `{"text":"banned"}`) + name(3, "no1"), "line 2: ", ""},
	} {
		_, err := eventlog.Load(strings.NewReader(tt.seed), &stepClock{next: time.Date(2026, 1, 2, 3, 5, 0, 0, time.UTC)}, build)
		if err == nil || !strings.HasPrefix(err.Error(), tt.line) || !strings.HasSuffix(err.Error(), tt.missing) {
			t.Errorf("%s: %v", title, err)
		}
		if missing := errors.Is(err, eventlog.ErrReference); missing != (tt.missing != "") || strings.Contains(err.Error(), "whole log") != missing {
			t.Errorf("%s: %v", title, err)
		}
	}
}
