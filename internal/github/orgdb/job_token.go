package orgdb

import (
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
func AddJobToken(tx statedb.Tx, w write.Write, token string, job, repo int64, permissions map[string]string) {
	tx.Exec(`INSERT INTO tokens (token, actor_id, created_at, oauth_client_id) VALUES (?, ?, ?, '')`,
		token, orgdomain.ActionsAppID, ts(w))
	tx.Exec(`INSERT INTO installation_tokens (token, id, expires_at, permissions_told, repos_told, job_id) VALUES (?, ?, ?, 1, 1, ?)`,
		token, w.Seq, statedb.FormatTime(w.At.Add(orgdomain.JobTokenLifetime)), job)
	for _, name := range slices.Sorted(maps.Keys(permissions)) {
		tx.ExecAll(`INSERT INTO installation_token_permissions (token, name, level) VALUES (?, ?, ?)`, token, name, permissions[name])
	}
	tx.Exec(`INSERT INTO installation_token_repos (token, repo_id) VALUES (?, ?)`, token, repo)
	addTokenAccess(tx, w.Seq)
}

// EndJobToken ends the token of a job that is over, if it was given one.
func EndJobToken(tx statedb.Tx, job int64) {
	if tx.ExecAll(`UPDATE installation_tokens SET ended = 1 WHERE job_id = ? AND ended = 0`, job) > 0 {
		dropTokenAccess(tx, `it.job_id = ?`, job)
	}
}
