package prproj

import (
	"context"
	"database/sql"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// A repository's latest push (card 268), which a webhook's test push sends again
// (docs/webhooks.md#a-repositorys-own-webhooks): the last event that moved, made
// or deleted a ref, and what the refs and commits were before it. The
// latest_push system finds it by comparing the refs with those it saw last, so it
// depends on no list of what each event does to them.

// latestPushFeature has only tables: the system writes their rows.
func latestPushFeature() feature {
	return feature{Name: "latest push", Tables: []string{
		// Every ref with its full name, as PushState has them.
		`CREATE VIEW all_refs AS SELECT repo_id, 'refs/heads/' || name AS name, tip_sha AS sha, 0 AS tag FROM git_branches
		UNION ALL SELECT repo_id, name, sha, kind = 'tag' FROM git_refs`,
		// Each ref there is or was, by the last event that moved it: where it
		// was before (was_sha NULL for one made) and is (sha NULL for one
		// deleted). tag is whether that is an annotated tag's object.
		`CREATE TABLE ref_moves (
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		seq INTEGER NOT NULL,
		sha TEXT,
		tag INTEGER NOT NULL,
		was_sha TEXT,
		was_tag INTEGER NOT NULL,
		PRIMARY KEY (repo_id, name)
	) STRICT, WITHOUT ROWID`,
		`CREATE INDEX ref_moves_by_seq ON ref_moves (seq)`,
		// The last event that moved a ref of the repository: its type, its actor's
		// login, the write of several refs it came in (prdomain.RefsTogether, 0
		// for one that came alone), and the default branch's name then.
		`CREATE TABLE latest_pushes (
		repo_id INTEGER PRIMARY KEY REFERENCES repos (id) ON DELETE CASCADE,
		seq INTEGER NOT NULL,
		type TEXT NOT NULL,
		actor TEXT NOT NULL,
		together_branches INTEGER NOT NULL,
		together_tags INTEGER NOT NULL,
		together_api INTEGER NOT NULL,
		default_branch TEXT NOT NULL
	) STRICT`,
	}}
}

// runLatestPush is the latest_push system. It runs after every system that
// writes a ref or a commit.
func runLatestPush(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
	if err := exec(ctx, tx, `UPDATE git_commits SET seq = ? WHERE seq IS NULL`, ev.Seq); err != nil {
		return err
	}
	// Whatever moves a merge queue's branches is among these too.
	if !prdomain.MovesQueues(ev.Payload) {
		return nil
	}
	if err := exec(ctx, tx, `INSERT INTO ref_moves (repo_id, name, seq, sha, tag, was_sha, was_tag)
		SELECT r.repo_id, r.name, ?, r.sha, r.tag, NULL, 0 FROM all_refs r
		WHERE NOT EXISTS (SELECT 1 FROM ref_moves m WHERE m.repo_id = r.repo_id AND m.name = r.name AND m.sha = r.sha)
		ON CONFLICT (repo_id, name) DO UPDATE SET was_sha = sha, was_tag = tag, sha = excluded.sha, tag = excluded.tag, seq = excluded.seq`, ev.Seq); err != nil {
		return err
	}
	if err := exec(ctx, tx, `UPDATE ref_moves SET was_sha = sha, was_tag = tag, sha = NULL, tag = 0, seq = ?
		WHERE sha IS NOT NULL AND NOT EXISTS (SELECT 1 FROM all_refs r WHERE r.repo_id = ref_moves.repo_id AND r.name = ref_moves.name)`, ev.Seq); err != nil {
		return err
	}
	var together prdomain.RefsTogether
	if t := prdomain.WrittenTogether(ev.Payload); t != nil {
		together = *t
	}
	return exec(ctx, tx, `INSERT INTO latest_pushes (repo_id, seq, type, actor, together_branches, together_tags, together_api, default_branch)
		SELECT DISTINCT m.repo_id, m.seq, ?, ?, ?, ?, ?, r.default_branch FROM ref_moves m JOIN repos r ON r.id = m.repo_id WHERE m.seq = ?
		ON CONFLICT (repo_id) DO UPDATE SET seq = excluded.seq, type = excluded.type, actor = excluded.actor, together_branches = excluded.together_branches,
			together_tags = excluded.together_tags, together_api = excluded.together_api, default_branch = excluded.default_branch`,
		string(ev.Type()), ev.Actor, together.Branches, together.Tags, b2i(together.API), ev.Seq)
}
