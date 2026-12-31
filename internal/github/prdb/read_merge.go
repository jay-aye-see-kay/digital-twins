package prdb

import (
	"context"
	"database/sql"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// MergeRequest is an asynchronous merge request (REST's merge-async, card
// 121): what was sent, as its result echoes it, who asked, the merge commit
// it made and when it last changed. The twin merges in the request's own
// write, so every request it keeps has merged, or enqueued: that result never
// changes, whatever the queue does later.
type MergeRequest struct {
	UUID string
	// Requester is the login of who asked.
	Requester string
	// Method and Action are the merge_method and merge_action sent, or
	// "default"; ExpectedHeadSHA is the head the merge was made at.
	Method, Action, ExpectedHeadSHA string
	BypassRules                     bool
	// MergeCommitSHA is "" for a request that enqueued.
	MergeCommitSHA string
	At             time.Time
}

// MergeRequest is the asynchronous merge request uuid of p, a pull request
// the viewer has read: ErrNotFound if p has none by that UUID.
func (r *Reader) MergeRequest(ctx context.Context, v Viewer, p Pull, uuid string) (MergeRequest, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return MergeRequest{}, err
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (MergeRequest, error) {
		var m MergeRequest
		return m, rows.Scan(&m.UUID, &m.Requester, &m.Method, &m.Action, &m.ExpectedHeadSHA, &m.BypassRules, &m.MergeCommitSHA, statedb.ScanTime(&m.At))
	}, `SELECT m.uuid, a.login, m.method, m.action, m.expected_head_sha, m.bypass_rules, COALESCE(m.merge_commit_sha, ''), m.at
		FROM merge_requests m JOIN actors a ON a.id = m.requester_id
		WHERE m.pull_id = ? AND m.uuid = ?`, p.ID, uuid)
	if err != nil {
		return MergeRequest{}, err
	}
	if len(rows) == 0 {
		return MergeRequest{}, ErrNotFound
	}
	return rows[0], nil
}
