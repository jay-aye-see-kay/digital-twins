// Package runners is the event-log domain of runner rules: a harness's word for who
// runs a twin's jobs, and how each goes. "Jobs matching this start after 5 seconds
// and end like so after 30". The twin plays the service, which makes jobs and never
// runs one, so without a rule a job waits, as on the service with no runner.
//
// It knows no service. A twin tells it which jobs wait, are started and are over
// (Domain.Wait, Start, Over), from its own domain's Apply, and makes its own events
// of what is due (Domain.Next), from its own Wake. What a job ends with, its
// outcome, is a type of the twin's, O. docs/runners.md has the decisions.
package runners

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/rules"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// Event types.
const (
	TypeScripted eventlog.Type = "runner_scripted"
	TypeCleared  eventlog.Type = "runners_cleared"
)

// Types are the event types, for a twin's projection: no table is made of them
// (projection.Tableless).
func Types() []eventlog.Type { return []eventlog.Type{TypeScripted, TypeCleared} }

// MaxSeconds is the longest a rule may wait before a job's start, or its end: a
// year, well past what either service lets a job wait or run, so that a typo fails
// loudly.
const MaxSeconds = 365 * 24 * 60 * 60

// Rule says which jobs a runner takes, when, and how they end.
type Rule[O any] struct {
	// Name is one of the job's names (Job.Names), or empty for any. A "*" in it
	// stands for any text.
	Name string `json:"name,omitempty"`
	// Labels are ones the job must have, each of them, ignoring case. It may have
	// more. A "*" in one stands for any text.
	Labels []string `json:"labels,omitempty"`
	rules.Window
	// Share is of how many of those in its window the rule is for, as a part of 1: 0.1 is one
	// in ten, each drawn by itself (InForce.InWindow). Left out it is for all of them.
	Share *float64 `json:"share,omitempty"`
	// Seed draws others with the same Share. What is drawn depends on nothing but what the
	// rule says and how many jobs it matched before: on no other rule, and not on the twin's
	// own seed, which a saved log doesn't have.
	Seed uint64 `json:"seed,omitempty"`
	// Runner is the runner that takes them, by its name in the service's words, for a twin
	// whose runners have names: a "*" in it stands for any text (Like). What a job then
	// waits for, and what empty means, are the twin's to say.
	Runner string `json:"runner,omitempty"`
	// StartAfter is how many seconds after the rule and the job meet the job starts:
	// after it began to wait, or after the rule came into force if that is later.
	StartAfter int64 `json:"start_after,omitempty"`
	// RunFor is how many seconds after its start the job ends, with Outcome. Without
	// either the runner never says another word of the job.
	RunFor  *int64 `json:"run_for,omitempty"`
	Outcome *O     `json:"outcome,omitempty"`
}

// Matches reports whether the rule matches the job.
func (r Rule[O]) Matches(j Job) bool {
	named := r.Name == "" || slices.ContainsFunc(j.Names, func(name string) bool { return Like(r.Name, name) })
	return named && !slices.ContainsFunc(r.Labels, func(want string) bool {
		want = strings.ToLower(want)
		return !slices.ContainsFunc(j.Labels, func(has string) bool { return Like(want, strings.ToLower(has)) })
	})
}

// Like reports whether s is the pattern, whose every "*" stands for any text.
func Like(pattern, s string) bool {
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return pattern == s
	}
	last := len(parts) - 1
	if !strings.HasPrefix(s, parts[0]) {
		return false
	}
	s = s[len(parts[0]):]
	for _, part := range parts[1:last] {
		_, rest, found := strings.Cut(s, part)
		if !found {
			return false
		}
		s = rest
	}
	return strings.HasSuffix(s, parts[last])
}

// Validate reports what is wrong with the rule, wrapping eventlog.ErrInvalid. The
// twin checks the rest (New).
func (r Rule[O]) Validate() error {
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: runner rule: %s", eventlog.ErrInvalid, fmt.Sprintf(format, args...))
	}
	switch {
	case slices.Contains(r.Labels, ""):
		return bad("a label is empty")
	case r.WindowProblem() != "":
		return bad("%s", r.WindowProblem())
	case r.Share != nil && (*r.Share <= 0 || *r.Share > 1):
		return bad("share is a part of the jobs, more than 0 and at most 1, or left out for all")
	case r.Seed != 0 && r.Share == nil:
		return bad("seed is for which jobs a share is")
	case r.StartAfter < 0 || r.StartAfter > MaxSeconds:
		return bad("start_after is a number of seconds, from 0 to %d", MaxSeconds)
	case r.RunFor != nil && (*r.RunFor < 0 || *r.RunFor > MaxSeconds):
		return bad("run_for is a number of seconds, from 0 to %d", MaxSeconds)
	case (r.RunFor == nil) != (r.Outcome == nil):
		return bad("give run_for and outcome together, or neither for a job that starts and is heard of no more")
	}
	return nil
}

// draws is what the rule draws its share from.
func (r Rule[O]) draws() *rng.Source {
	if r.Share == nil {
		return nil
	}
	said, _ := json.Marshal(r) //nolint:errchkjson // the event that scripted it was written so
	return rng.New(r.Seed).Fork(string(said))
}

// Scripted adds a rule. Its sequence number is the rule's ID.
type Scripted[O any] struct {
	Rule[O]
}

// EventType implements eventlog.Payload.
func (Scripted[O]) EventType() eventlog.Type { return TypeScripted }

// Blobs implements blob.Namer: those of the outcome, if it names any.
func (p Scripted[O]) Blobs() []blob.Ref {
	if p.Outcome == nil {
		return nil
	}
	if n, ok := any(*p.Outcome).(blob.Namer); ok {
		return n.Blobs()
	}
	return nil
}

// Unstepped implements eventlog.Unstepped: a rule isn't a write on the service, so
// it doesn't move a step clock.
func (Scripted[O]) Unstepped() {}

// Cleared removes every rule scripted before it. A job no rule had started waits
// again, and one that a rule started ends as that rule says.
type Cleared struct{}

// EventType implements eventlog.Payload.
func (Cleared) EventType() eventlog.Type { return TypeCleared }

// Unstepped implements eventlog.Unstepped.
func (Cleared) Unstepped() {}
