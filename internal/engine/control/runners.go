//go:build card397

// Runner rules wait for card 397, which puts them on the one state: nothing here is built
// until then.

package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// RunnersPath is where a twin's runner rules are (docs/runners.md).
const RunnersPath = "/_twin/runners"

// ErrNoRunners means the twin's log has no domain of runner rules with the outcome
// its control plane was made for: a mistake in the twin's code.
var ErrNoRunners = errors.New("the twin has no such runner rules")

type runnerRuleJSON[O any] struct {
	ID int64  `json:"id"`
	At string `json:"at"`
	runners.Rule[O]
	Matched int64 `json:"matched"`
	Fired   int64 `json:"fired"`
}

// runnerJobJSON is a job that isn't over: which rule has it, and what that has it do next.
type runnerJobJSON struct {
	Job    string   `json:"job"`
	Names  []string `json:"names"`
	Labels []string `json:"labels"`
	// State is waiting, running, or taken: by a rule that is to start it.
	State string `json:"state"`
	Rule  int64  `json:"rule,omitempty"`
	// Next is when the rule starts it, or ends it, and Held why the service won't have that.
	Next string `json:"next,omitempty"`
	Held string `json:"held,omitempty"`
}

func runnerJob[O any](j runners.Waiting[O]) runnerJobJSON {
	out := runnerJobJSON{Job: j.ID, Names: append([]string{}, j.Names...), Labels: append([]string{}, j.Labels...), State: "waiting", Held: j.Held}
	if j.Next != nil {
		out.State, out.Rule, out.Next = "taken", j.Next.Rule, projection.FormatTime(j.Next.At)
	}
	if j.Started {
		out.State = "running"
	}
	return out
}

// Runners are the methods of RunnersPath for a twin whose jobs end with an O: the
// rules in force with the jobs that aren't over, one more, and none. held is the twin's own, and outcome an example
// of an O as JSON, for the refusal of a body.
func Runners[O any](s *engine.Shell, held engine.Held, outcome string) (map[string]http.HandlerFunc, error) {
	var domain *runners.Domain[O]
	for _, d := range held.Domains() {
		if r, ok := d.(*runners.Domain[O]); ok {
			domain = r
		}
	}
	if domain == nil {
		return nil, ErrNoRunners
	}
	want := `a runner rule, such as {"name": "build", "labels": ["linux"], "times": 1, "start_after": 5, "run_for": 30, "outcome": ` + outcome + `}`
	return map[string]http.HandlerFunc{
		http.MethodGet: Reads(func(context.Context) (any, error) {
			out, jobs := []runnerRuleJSON[O]{}, []runnerJobJSON{}
			err := s.Exclusive(func() error {
				for _, r := range domain.Rules() {
					out = append(out, runnerRuleJSON[O]{r.ID, projection.FormatTime(r.At), r.Rule, r.Matched, r.Fired})
				}
				for _, j := range domain.Jobs() {
					jobs = append(jobs, runnerJob(j))
				}
				return nil
			})
			if err != nil {
				return nil, fmt.Errorf("list runner rules: %w", err)
			}
			return map[string]any{"rules": out, "jobs": jobs}, nil
		}),
		http.MethodPost: Causes(s, want, func(body *json.Decoder) (*string, eventlog.Payload, error) {
			var req struct {
				At *string `json:"at"`
				runners.Rule[O]
			}
			err := body.Decode(&req)
			return req.At, runners.Scripted[O]{Rule: req.Rule}, err //nolint:wrapcheck // Causes says what it is
		}),
		http.MethodDelete: Clears(s, runners.Cleared{}),
	}, nil
}
