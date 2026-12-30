package prproj

import (
	"context"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
)

// bump is one statement that moves updated_at to the event's time: a fixed
// query (never built from an event) and its arguments after the time. later,
// for a pull request's bump, is the statement that delays it instead: its
// arguments are the time, when it becomes readable, then args. lagged, for a
// push's, is the statement that sends it with the push when the push lag is
// on (lag.go): its arguments are the moment the push arrives, then args.
type bump struct {
	query  string
	args   []any
	later  string
	lagged string
}

const (
	// A bump at once supersedes a pending one that is no later than it (a
	// delayed bump), so the readable updatedAt never goes back. A push's on
	// its way (later than it) stays pending.
	bumpPull = `UPDATE issues SET updated_at = ?1,
		pending_updated_at = CASE WHEN pending_updated_at > ?1 THEN pending_updated_at END,
		pending_visible_at = CASE WHEN pending_updated_at > ?1 THEN pending_visible_at END
		WHERE number = ?2 AND repo_id = (SELECT id FROM repos WHERE full_name_key = ?3)`
	// A delayed bump while one is pending is dropped (captured).
	bumpPullLater = `UPDATE issues SET pending_updated_at = ?, pending_visible_at = ? WHERE pending_visible_at IS NULL AND number = ?
		AND repo_id = (SELECT id FROM repos WHERE full_name_key = ?)`
	bumpHeadPulls = `UPDATE issues SET updated_at = ?1,
		pending_updated_at = CASE WHEN pending_updated_at > ?1 THEN pending_updated_at END,
		pending_visible_at = CASE WHEN pending_updated_at > ?1 THEN pending_visible_at END
		WHERE state = 'open' AND pull_id IN (SELECT id FROM pulls WHERE head_branch = ?2 AND head_repo_id = (SELECT id FROM repos WHERE full_name_key = ?3))`
	// A push's bump on its way is pending until it arrives, at that moment,
	// superseding a delayed bump pending (which is earlier).
	bumpHeadPullsLagged = `UPDATE issues SET pending_updated_at = ?1, pending_visible_at = ?1 WHERE state = 'open'
		AND pull_id IN (SELECT id FROM pulls WHERE head_branch = ?2 AND head_repo_id = (SELECT id FROM repos WHERE full_name_key = ?3))`
	// settlePending makes the pending bumps the event's time has reached
	// plain ones, so a delayed bump after one has become readable is kept.
	settlePending = `UPDATE issues SET updated_at = pending_updated_at, pending_updated_at = NULL, pending_visible_at = NULL
		WHERE pending_visible_at <= ?`
	bumpLabel = `UPDATE labels SET updated_at = ? WHERE name_key = ?
		AND repo_id = (SELECT id FROM repos WHERE full_name_key = ?)`
	bumpMilestone = `UPDATE milestones SET updated_at = ? WHERE number = ?
		AND repo_id = (SELECT id FROM repos WHERE full_name_key = ?)`
	// bumpRetargeted bumps the pull requests the head_ref_deleted of the
	// pull request numbered retargeted (apply_retarget.go): its row's
	// events, as a head is deleted once.
	bumpRetargeted = `UPDATE issues SET updated_at = ?1,
		pending_updated_at = CASE WHEN pending_updated_at > ?1 THEN pending_updated_at END,
		pending_visible_at = CASE WHEN pending_updated_at > ?1 THEN pending_visible_at END
		WHERE id IN (SELECT e.issue_id FROM issue_events e WHERE e.kind = '` + evAutoBaseChanged + `' AND e.seq = (
			SELECT MAX(h.seq) FROM issue_events h JOIN issues i ON i.id = h.issue_id
			WHERE h.kind = '` + evHeadRefDeleted + `' AND i.number = ?2 AND i.repo_id = (SELECT id FROM repos WHERE full_name_key = ?3)))`
	// bumpBasePulls bumps the open pull requests based on a branch: after a
	// rename, those it retargeted, as no open pull request is based on a
	// name that wasn't a branch.
	bumpBasePulls = `UPDATE issues SET updated_at = ?1,
		pending_updated_at = CASE WHEN pending_updated_at > ?1 THEN pending_updated_at END,
		pending_visible_at = CASE WHEN pending_updated_at > ?1 THEN pending_visible_at END
		WHERE state = 'open' AND pull_id IN (SELECT id FROM pulls WHERE base_branch = ?2 AND repo_id = (SELECT id FROM repos WHERE full_name_key = ?3))`
	bumpIssueComment  = `UPDATE issue_comments SET updated_at = ? WHERE id = ?`
	bumpReviewComment = `UPDATE review_comments SET updated_at = ? WHERE id = ?`
	bumpReview        = `UPDATE reviews SET updated_at = ? WHERE id = ?`
)

func pullBump(repo string, number int) bump {
	return bump{query: bumpPull, args: []any{number, key(repo)}, later: bumpPullLater}
}

// headPullsBump is every open pull request whose head is the branch: what a
// push to it bumps, a fork's pull requests into their bases included.
func headPullsBump(repo, branch string) bump {
	return bump{query: bumpHeadPulls, args: []any{branch, key(repo)}}
}

// pushedPullsBump is a push's bump of the open pull requests whose head is
// the branch, which the push lag delays.
func pushedPullsBump(repo, branch string) bump {
	b := headPullsBump(repo, branch)
	b.lagged = bumpHeadPullsLagged
	return b
}

// rule is a bump rule and the rows it names. rows is nil for a rule that
// bumps nothing. rows runs after the event is applied, so it sees the new
// state (a renamed label by its new name).
type rule struct {
	projection.BumpRule
	rows func(ctx context.Context, tx projection.Tx, p eventlog.Payload) ([]bump, error)
}

// none is a rule that bumps nothing.
func none(status projection.Status, why string) rule {
	return rule{Bumps: "nothing", Status: status, Source: why}
}

// pull is a captured rule that bumps only the issue or pull request the
// event is on, from the pull request doc's row named.
func pull(delayed bool, row string) rule {
	r := issue("domain-pull-requests.md updatedAt: " + row)
	r.Bumps, r.Delayed = "the pull request", delayed
	return r
}

// issue is a captured rule that bumps only the issue (or pull request) the
// event is on, at once.
func issue(source string) rule {
	return rule{
		Bumps: "the issue", Status: projection.Captured, Source: source,
		rows: func(_ context.Context, _ projection.Tx, p eventlog.Payload) ([]bump, error) {
			pe, ok := p.(prdomain.IssueEvent)
			if !ok {
				return nil, fmt.Errorf("%w: %T is not on an issue", ErrPayload, p)
			}
			repo, number := pe.Issue()
			return []bump{pullBump(repo, number)}, nil
		},
	}
}

// rowsOf adapts a typed function that needs only the payload.
func rowsOf[P eventlog.Payload](f func(P) []bump) func(context.Context, projection.Tx, eventlog.Payload) ([]bump, error) {
	return func(_ context.Context, _ projection.Tx, p eventlog.Payload) ([]bump, error) {
		typed, ok := p.(P)
		if !ok {
			return nil, fmt.Errorf("%w: %T", ErrPayload, p)
		}
		return f(typed), nil
	}
}

// BumpRules is the one table from event type to what its updated_at bumps
// (card 013): docs/domain-pull-requests.md "updatedAt", row by row, for the
// pull request and for the children with an updatedAt of their own (labels,
// milestones, comments and reviews; each child is a separate rule). Every
// prdomain event type has a row (TestEveryEventTypeHasABumpRule), and
// TestUpdatedAtFollowsTheDoc checks this table against a second copy written
// from the doc.
//
// A bump sets updated_at to the event's time, a whole second in UTC; the log
// keeps timestamps from decreasing as the sequence rises, so it never goes
// backwards. Creating something sets its updated_at to created_at, without a
// bump. Rows marked Delayed are GitHub's delayed path: it makes the pull
// request's bump readable about 10 s late and drops a second one while one is
// pending. The twin bumps them at once unless the consistency setting
// updated_at_delay is on (card 023), when the pull request's bump waits that
// long and coalesces the same way; a child's own bump in the same rule (a
// dismissed review's) is at once either way, as captured.
//
// Each feature declares its own event types' rules, beside their applies; this
// is all of them, for the tests that observe each rule through the APIs.
func BumpRules() map[eventlog.Type]projection.BumpRule {
	rules := wiring(blob.InlineOnly{}).Bumps
	out := make(map[eventlog.Type]projection.BumpRule, len(rules))
	for t, r := range rules {
		out[t] = r.BumpRule
	}
	return out
}

// runBumps returns the updated_at system: it sets updated_at to the event's
// time on every row the event's rule in the table names.
func runBumps(table map[eventlog.Type]rule) handler {
	return func(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
		r, ok := table[ev.Type()]
		if !ok || r.rows == nil {
			return nil // another module's event, or one that bumps nothing
		}
		rows, err := r.rows(ctx, tx, ev.Payload)
		if err != nil {
			return err
		}
		var delay time.Duration
		if r.Delayed {
			s, err := consistproj.Load(ctx, tx)
			if err != nil {
				return fmt.Errorf("delayed bump: %w", err)
			}
			delay = time.Duration(s.UpdatedAtDelay) * time.Second
		}
		lag, err := pushLag(ctx, tx, ev)
		if err != nil {
			return err
		}
		if err := applyBumps(ctx, tx, ev, rows, delay, lag); err != nil {
			return err
		}
		if _, _, _, lands := prdomain.LandedOn(ev.Payload); !lands {
			return nil
		}
		return exec(ctx, tx, bumpReached, ts(ev), ev.Seq) // merged another way (apply_reached.go)
	}
}

// applyBumps runs the bumps a rule named, delaying the pull requests' by
// delay if it isn't 0, and sending a push's with it by lag if that isn't 0.
func applyBumps(ctx context.Context, tx projection.Tx, ev eventlog.Event, rows []bump, delay, lag time.Duration) error {
	if err := exec(ctx, tx, settlePending, ts(ev)); err != nil {
		return err
	}
	for _, b := range rows {
		query, args := b.query, append([]any{ts(ev)}, b.args...)
		switch {
		case delay > 0 && b.later != "":
			query, args = b.later, append([]any{ts(ev), projection.FormatTime(ev.At.Add(delay))}, b.args...)
		case lag > 0 && b.lagged != "":
			query, args = b.lagged, append([]any{projection.FormatTime(ev.At.Add(lag))}, b.args...)
		}
		if err := exec(ctx, tx, query, args...); err != nil {
			return err
		}
	}
	return nil
}
