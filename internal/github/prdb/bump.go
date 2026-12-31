package prdb

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/consistency"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// bump moves updated_at to the write's time on the rows of a table that a condition holds for: a
// fixed one (never built from a write) and its arguments. A bump of issues, which pull requests are
// too, can wait: for the rule's delay, or, a push's (pushed), with the push while the push lag is on
// (lag.go).
type bump struct {
	table, where string
	args         []any
	pushed       bool
}

const (
	inRepo = `repo_id = (SELECT id FROM repos WHERE full_name_key = ?)`
	// bumpNow supersedes a pending bump that is no later than it (a delayed bump), so the
	// readable updatedAt never goes back. A push's on its way (later than it) stays pending.
	bumpNow = `UPDATE issues SET updated_at = ?1,
		pending_updated_at = CASE WHEN pending_updated_at > ?1 THEN pending_updated_at END,
		pending_visible_at = CASE WHEN pending_updated_at > ?1 THEN pending_visible_at END
		WHERE `
	// bumpLater is a delayed bump, by its time and when it is readable. One while another
	// is pending is dropped (captured).
	bumpLater = `UPDATE issues SET pending_updated_at = ?1, pending_visible_at = ?2 WHERE pending_visible_at IS NULL AND `
	// bumpAsPushed is pending until the push arrives, at that moment, and supersedes a delayed
	// bump pending (which is earlier).
	bumpAsPushed = `UPDATE issues SET pending_updated_at = ?1, pending_visible_at = ?1 WHERE `
	// settlePending makes the pending bumps the write's time has reached
	// plain ones, so a delayed bump after one has become readable is kept.
	settlePending = `UPDATE issues SET updated_at = pending_updated_at, pending_updated_at = NULL, pending_visible_at = NULL
		WHERE pending_visible_at <= ?`
)

func pullBump(repo string, number int) bump {
	return bump{table: "issues", where: `number = ? AND ` + inRepo, args: []any{number, key(repo)}}
}

// headPullsBump is every open pull request whose head is the branch: what a
// push to it bumps, a fork's pull requests into their bases included.
func headPullsBump(repo, branch string) bump {
	return bump{table: "issues", where: `state = 'open' AND pull_id IN (SELECT id FROM pulls WHERE head_branch = ? AND head_` + inRepo + `)`, args: []any{branch, key(repo)}}
}

// pushedPullsBump is a push's bump of the open pull requests whose head is
// the branch, which the push lag delays.
func pushedPullsBump(repo, branch string) bump {
	b := headPullsBump(repo, branch)
	b.pushed = true
	return b
}

// movedBump is the pull requests that the write merged another way than by naming them, or moved to
// another base (apply_reached.go, apply_retarget.go), as their timelines say.
func movedBump(seq int64) bump {
	return bump{table: "issues", where: `id IN (SELECT issue_id FROM issue_events WHERE seq = ? AND kind IN ('` + evMerged + `', '` + evAutoBaseChanged + `', '` + evBaseRefChanged + `'))`, args: []any{seq}}
}

// rowBump is one row of a table by its ID.
func rowBump(table string, id int64) bump {
	return bump{table: table, where: `id = ?`, args: []any{id}}
}

// rule is a bump rule and the rows it names. rows is nil for a rule that
// bumps nothing. rows runs after the write is applied, so it sees the new
// state (a renamed label by its new name).
type rule struct {
	statedb.BumpRule
	rows func(tx statedb.Tx, p write.Payload) []bump
}

// none is a rule that bumps nothing.
func none(status statedb.Status, why string) rule {
	return rule{Bumps: "nothing", Status: status, Source: why}
}

// pull is a captured rule that bumps only the issue or pull request the
// write is on, from the pull request doc's row named.
func pull(delayed bool, row string) rule {
	r := issue("domain-pull-requests.md updatedAt: " + row)
	r.Bumps, r.Delayed = "the pull request", delayed
	return r
}

// issue is a captured rule that bumps only the issue (or pull request) the
// write is on, at once.
func issue(source string) rule {
	return rule{
		Bumps: "the issue", Status: statedb.Captured, Source: source,
		rows: rowsOf(func(_ statedb.Tx, pe prdomain.IssueEvent) []bump {
			repo, number := pe.Issue()
			return []bump{pullBump(repo, number)}
		}),
	}
}

// rowsOf is a rule's rows by the payload that its type has.
func rowsOf[P write.Payload](f func(tx statedb.Tx, p P) []bump) func(statedb.Tx, write.Payload) []bump {
	return func(tx statedb.Tx, p write.Payload) []bump {
		return f(tx, p.(P)) //nolint:forcetypeassert // it is found by its type
	}
}

// BumpRules is the one table from write type to what its updated_at bumps
// (card 013): docs/domain-pull-requests.md "updatedAt", row by row, for the
// pull request and for the children with an updatedAt of their own (labels,
// milestones, comments and reviews; each child is a separate rule). Every
// prdomain write type has one (change), and
// TestUpdatedAtFollowsTheDoc checks this table against a second copy written
// from the doc.
//
// A bump sets updated_at to the write's time, a whole second in UTC; times never decrease as the
// sequence rises, so it never goes backwards. Creating something sets its updated_at to created_at,
// without a bump. Rows marked Delayed are GitHub's delayed path: it makes the pull request's bump
// readable about 10 s late and drops a second one while one is pending. The twin bumps them at once
// unless the consistency setting updated_at_delay is on (card 023), when the pull request's bump
// waits that long and coalesces the same way; a child's own bump in the same rule (a dismissed
// review's) is at once either way, as captured.
//
// Each feature declares its own write types' rules, beside their applies; this
// is all of them, for the tests that observe each rule through the APIs.
func BumpRules() map[write.Type]statedb.BumpRule {
	out := map[write.Type]statedb.BumpRule{}
	for _, f := range features() {
		for _, c := range f.writes {
			out[c.Payload.WriteType()] = c.bumps.BumpRule
		}
	}
	return out
}

// runBumps returns the updated_at system: it sets updated_at to the write's
// time on every row the write's rule in the table names, and on the pull
// requests that it moved without naming them.
func runBumps(table map[write.Type]rule) func(statedb.Tx, write.Write) {
	return func(tx statedb.Tx, w write.Write) {
		r := table[w.Type()]
		if r.rows == nil {
			return // another module's write, or one that bumps nothing
		}
		tx.ExecAll(settlePending, ts(w))
		var delay time.Duration
		if r.Delayed {
			s := statedb.Must(consistency.Load(tx.Context(), tx))
			delay = time.Duration(s.UpdatedAtDelay) * time.Second
		}
		lag := pushLag(tx, w)
		for _, b := range append(r.rows(tx, w.Payload), movedBump(w.Seq)) {
			b.apply(tx, w, delay, lag)
		}
	}
}

// apply moves the rows' updated_at, that of issues later by delay if it isn't 0, and a push's with it
// by lag if that isn't 0.
func (b bump) apply(tx statedb.Tx, w write.Write, delay, lag time.Duration) {
	switch at := ts(w); {
	case b.table != "issues":
		tx.ExecAll(`UPDATE `+b.table+` SET updated_at = ? WHERE `+b.where, append([]any{at}, b.args...)...)
	case delay > 0:
		tx.ExecAll(bumpLater+b.where, append([]any{at, statedb.FormatTime(w.At.Add(delay))}, b.args...)...)
	case lag > 0 && b.pushed:
		tx.ExecAll(bumpAsPushed+b.where, append([]any{statedb.FormatTime(w.At.Add(lag))}, b.args...)...)
	default:
		tx.ExecAll(bumpNow+b.where, append([]any{at}, b.args...)...)
	}
}
