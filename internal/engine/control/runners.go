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

// Runners are the methods of RunnersPath for a twin whose jobs end with an O: the
// rules in force, one more, and none. held is the twin's own, and outcome an example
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
			out := []runnerRuleJSON[O]{}
			err := s.Exclusive(func() error {
				for _, r := range domain.Rules() {
					out = append(out, runnerRuleJSON[O]{r.ID, projection.FormatTime(r.At), r.Rule, r.Matched, r.Fired})
				}
				return nil
			})
			if err != nil {
				return nil, fmt.Errorf("list runner rules: %w", err)
			}
			return map[string]any{"rules": out}, nil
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
