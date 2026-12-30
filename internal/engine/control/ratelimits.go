package control

import (
	"context"
	"encoding/json"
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
	held := func(fn func(tx projection.Tx)) error {
		return s.Exclusive(func() error {
			return rows.UseUp(func(tx projection.Tx) error {
				fn(tx)
				return nil
			})
		})
	}
	read := Reads(func(context.Context) (any, error) {
		var on bool
		err := held(func(tx projection.Tx) { on = !limits.Off(tx.DB) })
		return rateLimitsJSON{&on}, err
	})
	return map[string]http.HandlerFunc{
		http.MethodGet: read,
		http.MethodPut: func(w http.ResponseWriter, r *http.Request) {
			var body rateLimitsJSON
			dec := json.NewDecoder(r.Body)
			dec.DisallowUnknownFields()
			if err := dec.Decode(&body); err != nil || body.Enabled == nil {
				Fail(w, fmt.Errorf(`%w: want {"enabled": false}, or true for full budgets again`, ErrBadRequest))
				return
			}
			if err := held(func(tx projection.Tx) { limits.Switch(tx, budgets, *body.Enabled) }); err != nil {
				Fail(w, err)
				return
			}
			read(w, r)
		},
	}
}
