// Package limits is the switch that a twin's rate limits have (control.RateLimits). The limits
// and their budgets are the twin's own, which asks Off before it spends or refuses. Like the
// budgets, it is what requests use up and nobody writes (engine.Held.UseUp), so to switch
// them moves no later ID.
package limits

import "github.com/jay-aye-see-kay/digital-twins/internal/projection"

// Table is the switch, for the schema of the module that has the twin's budgets. It has a row
// while the limits are off.
const Table = `CREATE TABLE rate_limits_off (one INTEGER PRIMARY KEY) STRICT`

// Off says whether the limits are off: a request then spends nothing, and none is refused.
func Off(db projection.DB) bool { return db.Has(`SELECT 1 FROM rate_limits_off`) }

// Switch turns the limits on or off. budgets is the table of what was spent, which goes as
// they are turned off: on again, every budget is full.
func Switch(tx projection.Tx, budgets string, on bool) {
	if on {
		tx.ExecAll(`DELETE FROM rate_limits_off`)
		return
	}
	tx.Exec(`INSERT OR REPLACE INTO rate_limits_off (one) VALUES (1)`)
	tx.ExecAll(`DELETE FROM ` + budgets)
}
