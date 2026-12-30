package control

import (
	"context"
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/limits"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// RateLimitsPath is where a twin that has rate limits has their switch.
const RateLimitsPath = "/__control/rate-limits"

type rateLimitsJSON struct {
	Enabled *bool `json:"enabled"`
}

// RateLimits are the endpoints of RateLimitsPath, whose shape is Settings's: whether the
// limits are in force. budgets is the table of what was spent, and rows the twin's
// (engine.Held).
func RateLimits(s *engine.Shell, rows interface {
	UseUp(fn func(tx projection.Tx) error) error
}, budgets string) map[string]http.HandlerFunc {
	read := func(context.Context) (any, error) {
		var on bool
		err := rows.UseUp(func(tx projection.Tx) error {
			on = !limits.Off(tx.DB)
			return nil
		})
		return rateLimitsJSON{&on}, err
	}
	return map[string]http.HandlerFunc{
		http.MethodGet: Reads(s, read),
		http.MethodPut: func(w http.ResponseWriter, r *http.Request) {
			body, err := Body[rateLimitsJSON](r)
			if err == nil && body.Enabled == nil {
				err = fmt.Errorf("%w: enabled isn't said", ErrBadRequest)
			}
			if err != nil {
				Fail(w, Wants(`{"enabled": false}, or true for full budgets again`, err))
				return
			}
			arrange(w, r, s, func(ctx context.Context, _ projection.DB, _ engine.Doer) (any, error) {
				if err := rows.UseUp(func(tx projection.Tx) error {
					limits.Switch(tx, budgets, *body.Enabled)
					return nil
				}); err != nil {
					return nil, err
				}
				return read(ctx)
			})
		},
	}
}
