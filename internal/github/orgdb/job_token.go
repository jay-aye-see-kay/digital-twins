package orgdb

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// A GitHub Actions job's token (card 325, docs/actions.md#job-tokens) is an installation
// token of no installation: a row of installation_tokens with its job, narrowed to the
// job's repository and to its permissions. The pull request module, which has the jobs,
// adds and ends them.

// CheckTokenFree refuses a token's string that isn't one, or that a token has or had.
func CheckTokenFree(db statedb.DB, token string) error {
	if err := orgdomain.ValidToken(token); err != nil {
		return err
	}
	if db.Has(`SELECT 1 FROM tokens WHERE token = ?`, token) {
		return fmt.Errorf("%w: token %q", write.ErrExists, token)
	}
	return nil
}

// AddJobToken adds the token of a job of a repository, with its permissions, made by the
// write, and what it reaches.
func AddJobToken(ctx context.Context, tx statedb.Tx, w write.Write, token string, job, repo int64, permissions map[string]string) error {
	if err := execOne(ctx, tx, `INSERT INTO tokens (token, actor_id, created_at, oauth_client_id) VALUES (?, ?, ?, '')`,
		token, orgdomain.ActionsAppID, ts(w)); err != nil {
		return err
	}
	if err := execOne(ctx, tx, `INSERT INTO installation_tokens (token, id, expires_at, permissions_told, repos_told, job_id) VALUES (?, ?, ?, 1, 1, ?)`,
		token, w.Seq, statedb.FormatTime(w.At.Add(orgdomain.JobTokenLifetime)), job); err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(permissions)) {
		if err := exec(ctx, tx, `INSERT INTO installation_token_permissions (token, name, level) VALUES (?, ?, ?)`, token, name, permissions[name]); err != nil {
			return err
		}
	}
	if err := execOne(ctx, tx, `INSERT INTO installation_token_repos (token, repo_id) VALUES (?, ?)`, token, repo); err != nil {
		return err
	}
	return runPermissions(ctx, tx, w)
}

// EndJobToken ends the token of a job that is over, if it was given one.
func EndJobToken(ctx context.Context, tx statedb.Tx, w write.Write, job int64) error {
	res, err := tx.ExecContext(ctx, `UPDATE installation_tokens SET ended = 1 WHERE job_id = ? AND ended = 0`, job)
	if err != nil {
		return queryErr(err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return queryErrOrNil(err)
	}
	return runPermissions(ctx, tx, w)
}

func queryErrOrNil(err error) error {
	if err == nil {
		return nil
	}
	return queryErr(err)
}

// jobGrant is what a job's token may do, or ErrNotFound for one whose job is over or whose
// repository is gone.
func (x tokenRow) jobGrant(ctx context.Context, db statedb.Querier, token string) (*Grant, error) {
	if x.ended || !x.org.Valid {
		return nil, fmt.Errorf("%w: the token of job %d", ErrNotFound, x.job.Int64)
	}
	g := &Grant{Token: token, Job: x.job.Int64, Org: x.org.String, App: orgdomain.ActionsApp, Selection: string(orgdomain.SelectionSelected)}
	at, err := statedb.ParseTime(x.expires.String)
	if err != nil {
		return nil, fmt.Errorf("token expiry: %w", err)
	}
	g.ExpiresAt = &at
	if g.Permissions, err = levels(ctx, db, `SELECT name, level FROM installation_token_permissions WHERE token = ? ORDER BY name`, token); err != nil {
		return nil, err
	}
	g.Installed = g.Permissions
	g.Repos, err = queryAll(ctx, db, func(rows *sql.Rows) (int64, error) {
		var id int64
		return id, scanErr(rows.Scan(&id))
	}, `SELECT repo_id FROM installation_token_repos WHERE token = ?`, token)
	return g, err
}
