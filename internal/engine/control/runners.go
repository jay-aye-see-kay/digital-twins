package control

import (
	"context"
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// RunnersPath is where a twin's runner rules are (docs/runners.md).
const RunnersPath = "/__control/runners"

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

func runnerJob[O any](j runners.Waiting[O], held string) runnerJobJSON {
	out := runnerJobJSON{Job: j.ID, Names: append([]string{}, j.Names...), Labels: append([]string{}, j.Labels...), State: "waiting", Held: held}
	if j.Next != nil {
		out.State, out.Rule, out.Next = "taken", j.Next.Rule, projection.FormatTime(j.Next.At)
	}
	if j.Started {
		out.State = "running"
	}
	return out
}

// Runners are the endpoints of RunnersPath (Rules) for a twin whose jobs end with an O: they
// answer the rules in force and the jobs that aren't over. state is the twin's, and
// outcome an example of an O as JSON, for the refusal of a body. why says why the service
// wouldn't have what is due of a job now (runners.Next's could), "" if it would.
func Runners[O any](s *engine.Shell, state *projection.Projection, outcome string, why func(db projection.DB, due runners.Due[O]) string) map[string]http.HandlerFunc {
	want := `a runner rule, such as {"name": "build", "labels": ["linux"], "times": 1, "start_after": 5, "run_for": 30, "outcome": ` + outcome + `}`
	read := func(ctx context.Context) (any, error) {
		out, jobs := []runnerRuleJSON[O]{}, []runnerJobJSON{}
		err := s.Exclusive(func() error {
			return state.Ask(ctx, func(db projection.DB) error {
				for _, r := range runners.Rules[O](db) {
					out = append(out, runnerRuleJSON[O]{r.ID, projection.FormatTime(r.At), r.Rule, r.Matched, r.Fired})
				}
				for _, j := range runners.Jobs[O](db) {
					held := ""
					if j.Next != nil {
						held = why(db, *j.Next)
					}
					jobs = append(jobs, runnerJob(j, held))
				}
				return nil
			})
		})
		if err != nil {
			return nil, fmt.Errorf("list runner rules: %w", err)
		}
		return map[string]any{"rules": out, "jobs": jobs}, nil
	}
	return Rules(s, read, want, func(r runners.Rule[O]) (eventlog.Payload, error) { return runners.Scripted[O]{Rule: r}, nil }, runners.Cleared{})
}
