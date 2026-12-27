package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
)

// The push lag (card 032, docs/consistency.md): GitHub takes a push to the
// pull requests whose head or base it moved a couple of seconds after the
// push, and a read before then sees none of it. The twin does all the work in
// the push's tick, as it does for every delay, and hides it at read time:
//
//   - the pull_git system keeps what was readable before the push (head SHA,
//     merge base, counts, commits, files, mergeable) in the pulls row's
//     before_ columns and the _before tables, readable until
//     before_visible_at, the push's time plus push_visibility_delay;
//   - the updated_at system makes the head pull requests' bump pending until
//     then, at that moment (bump.go);
//   - the mergeable system makes the test merge at that moment, so mergeable
//     reads null from then for mergeable_push_delay (movedAt).
//
// A second push while one is on its way keeps the first's before state and
// moves the moment to its own: the twin keeps one state back, not a queue.
// With a delay of 0 nothing is kept and nothing is hidden.

// lagFeature is what a pull request keeps from before a push (card 032).
func lagFeature() feature {
	return feature{Name: "push lag", Tables: lagTables()}
}

// lagTables are where a pull request keeps what a read saw before a push on
// its way to it: until the clock reaches pulls.before_visible_at, reads see
// the before_ columns (before_conflicting NULL for unknown) and the _before
// tables instead.
func lagTables() []string {
	columns := []string{
		"before_visible_at TEXT", "before_head_sha TEXT", "before_merge_base_sha TEXT",
		"before_additions INTEGER", "before_deletions INTEGER", "before_changed_files INTEGER", "before_commit_count INTEGER",
		"before_conflicting INTEGER", "before_merge_sha TEXT", "before_rebaseable INTEGER",
	}
	out := make([]string, 0, len(columns)+2)
	for _, c := range columns {
		out = append(out, `ALTER TABLE pulls ADD COLUMN `+c)
	}
	return append(out,
		`CREATE INDEX pulls_by_before_head_sha ON pulls (repo_id, before_head_sha) WHERE before_head_sha IS NOT NULL`,
		`CREATE TABLE pull_commits_before (
		pull_id INTEGER NOT NULL REFERENCES pulls (id) ON DELETE CASCADE,
		pos INTEGER NOT NULL,
		sha TEXT NOT NULL,
		PRIMARY KEY (pull_id, pos)
	) STRICT, WITHOUT ROWID`,
		`CREATE TABLE pull_files_before (
		pull_id INTEGER NOT NULL REFERENCES pulls (id) ON DELETE CASCADE,
		path TEXT NOT NULL,
		status TEXT NOT NULL,
		previous_path TEXT,
		additions INTEGER NOT NULL,
		deletions INTEGER NOT NULL,
		patch TEXT NOT NULL,
		PRIMARY KEY (pull_id, path)
	) STRICT, WITHOUT ROWID`,
	)
}

// pushLag is how long the event takes to reach the pull requests it moves: the
// push visibility delay for a push or a branch's ref moved (believed: as a
// push), 0 for everything else (a merge moves its
// branches at once: no capture shows otherwise).
func pushLag(ctx context.Context, tx *sql.Tx, ev eventlog.Event) (time.Duration, error) {
	if _, _, ok := prdomain.MovedBranchOf(ev.Payload); !ok {
		return 0, nil
	}
	s, err := consistproj.Load(ctx, tx)
	if err != nil {
		return 0, fmt.Errorf("push lag: %w", err)
	}
	return time.Duration(s.PushVisibilityDelay) * time.Second, nil
}

// holdBefore keeps what pull request id read at the event's time as its
// before state until the push reaches it at reach. It must run before the
// event changes the row's git or mergeable state. If a push is already on its
// way, the state from before that one stays, and only the moment moves.
func holdBefore(ctx context.Context, tx *sql.Tx, id int64, ev eventlog.Event, reach time.Time) error {
	now := ts(ev)
	var pending int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(before_visible_at > ?, 0) FROM pulls WHERE id = ?`, now, id).Scan(&pending); err != nil {
		return fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	if pending == 0 {
		// What a read at now sees: mergeable as pullColumns works it out.
		if err := exec(ctx, tx, `UPDATE pulls SET before_head_sha = head_sha, before_merge_base_sha = merge_base_sha,
				before_additions = additions, before_deletions = deletions, before_changed_files = changed_files, before_commit_count = commit_count,
				before_conflicting = CASE WHEN mergeable_hidden_until > ?1 THEN NULL ELSE conflicting END,
				before_merge_sha = CASE WHEN mergeable_hidden_until > ?1 THEN shown_merge_sha ELSE test_merge_sha END,
				before_rebaseable = CASE WHEN mergeable_hidden_until > ?1 THEN NULL ELSE rebaseable END,
				before_base_branch = base_branch, before_base_in_head = base_in_head,
				before_checks_gate = checks_gate, before_checks_behind = checks_behind, before_conversations_open = conversations_open,
				before_base_locked = base_locked, before_signatures = signatures
			WHERE id = ?2`, now, id); err != nil {
			return err
		}
		for _, q := range []string{
			`DELETE FROM pull_commits_before WHERE pull_id = ?`,
			`INSERT INTO pull_commits_before (pull_id, pos, sha) SELECT pull_id, pos, sha FROM pull_commits WHERE pull_id = ?`,
			`DELETE FROM pull_files_before WHERE pull_id = ?`,
			`INSERT INTO pull_files_before (pull_id, path, status, previous_path, additions, deletions, patch)
				SELECT pull_id, path, status, previous_path, additions, deletions, patch FROM pull_files WHERE pull_id = ?`,
		} {
			if err := exec(ctx, tx, q, id); err != nil {
				return err
			}
		}
	}
	return execOne(ctx, tx, `UPDATE pulls SET before_visible_at = ? WHERE id = ?`, projection.FormatTime(reach), id)
}

// lagPending is SQL for "a push is on its way to pull request p": reads then
// see its before state.
const lagPending = `p.before_visible_at > ` + projection.ReadNow

// The pull request's git-derived columns as a read sees them (pullColumns).
const (
	shownHeadSHA      = `CASE WHEN ` + lagPending + ` THEN p.before_head_sha ELSE p.head_sha END`
	shownMergeBaseSHA = `CASE WHEN ` + lagPending + ` THEN p.before_merge_base_sha ELSE p.merge_base_sha END`
	shownCounts       = `CASE WHEN ` + lagPending + ` THEN p.before_additions ELSE p.additions END,
	CASE WHEN ` + lagPending + ` THEN p.before_deletions ELSE p.deletions END,
	CASE WHEN ` + lagPending + ` THEN p.before_changed_files ELSE p.changed_files END,
	CASE WHEN ` + lagPending + ` THEN p.before_commit_count ELSE p.commit_count END`
	// shownConflicting is NULL while mergeable reads null (UNKNOWN), and
	// shownMergeSHA REST's merge_commit_sha for an unmerged pull request.
	shownConflicting = `CASE WHEN ` + lagPending + ` THEN p.before_conflicting
		WHEN p.mergeable_hidden_until > ` + projection.ReadNow + ` THEN NULL ELSE p.conflicting END`
	shownMergeSHA = `CASE WHEN ` + lagPending + ` THEN p.before_merge_sha
		WHEN p.mergeable_hidden_until > ` + projection.ReadNow + ` THEN p.shown_merge_sha ELSE p.test_merge_sha END`
	// shownRebaseable is REST's rebaseable for an unmerged pull request: NULL
	// while mergeable is, and false once it has been closed for a moment
	// (captured: pr-bumps 367 and 368, review-decision 129 and 130, forks 045
	// and 047: the close's own answer keeps the value, a read a second later
	// says false).
	shownRebaseable = `CASE WHEN ` + lagPending + ` THEN p.before_rebaseable
		WHEN p.mergeable_hidden_until > ` + projection.ReadNow + ` THEN NULL
		WHEN i.state = 'closed' AND i.closed_at < ` + projection.ReadNow + ` THEN 0 ELSE p.rebaseable END`
	// The gate's verdicts (gate.go) belong to the same test merge.
	shownChecksGate        = `CASE WHEN ` + lagPending + ` THEN p.before_checks_gate ELSE p.checks_gate END`
	shownChecksBehind      = `CASE WHEN ` + lagPending + ` THEN p.before_checks_behind ELSE p.checks_behind END`
	shownConversationsOpen = `CASE WHEN ` + lagPending + ` THEN p.before_conversations_open ELSE p.conversations_open END`
	shownBaseLocked        = `CASE WHEN ` + lagPending + ` THEN p.before_base_locked ELSE p.base_locked END`
	shownSignatures        = `CASE WHEN ` + lagPending + ` THEN p.before_signatures ELSE p.signatures END`
)

// shownTables are the tables of a pull request's commits and files a read
// sees: the _before ones while a push is on its way.
func (e *env) shownTables(ctx context.Context, pullID int64) (commits, files string, err error) {
	var pending int
	if err := e.db.QueryRowContext(ctx, `SELECT COALESCE(`+lagPending+`, 0) FROM pulls p WHERE p.id = ?`, pullID).Scan(&pending); err != nil {
		return "", "", fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	if pending != 0 {
		return "pull_commits_before", "pull_files_before", nil
	}
	return "pull_commits", "pull_files", nil
}
