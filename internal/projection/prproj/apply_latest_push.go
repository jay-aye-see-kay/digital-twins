package prproj

import (
	"context"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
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
		// The refs written since the system last looked, which it empties.
		`CREATE TABLE touched_refs (
		repo_id INTEGER NOT NULL,
		name TEXT NOT NULL,
		PRIMARY KEY (repo_id, name)
	) STRICT, WITHOUT ROWID`,
		// Each of them as it is now, its sha NULL for one that is gone.
		`CREATE VIEW touched AS SELECT t.repo_id, t.name,
			CASE WHEN t.name GLOB 'refs/heads/*' THEN (SELECT b.tip_sha FROM git_branches b WHERE b.repo_id = t.repo_id AND b.name = substr(t.name, length('refs/heads/') + 1))
				ELSE (SELECT r.sha FROM git_refs r WHERE r.repo_id = t.repo_id AND r.name = t.name) END AS sha,
			coalesce((SELECT r.kind = 'tag' FROM git_refs r WHERE r.repo_id = t.repo_id AND r.name = t.name), 0) AS tag
		FROM touched_refs t`,
		touches("git_branches", "'refs/heads/' || ", "INSERT", "new"),
		touches("git_branches", "'refs/heads/' || ", "UPDATE", "old", "new"),
		touches("git_branches", "'refs/heads/' || ", "DELETE", "old"),
		touches("git_refs", "", "INSERT", "new"),
		touches("git_refs", "", "UPDATE", "old", "new"),
		touches("git_refs", "", "DELETE", "old"),
		// The last write of several refs of the repository (refsWrite): the
		// sequence of its first event, and how many of its branches and tags
		// are still to come.
		`CREATE TABLE refs_writes (
		repo_id INTEGER PRIMARY KEY REFERENCES repos (id) ON DELETE CASCADE,
		write TEXT NOT NULL,
		first_seq INTEGER NOT NULL,
		to_come INTEGER NOT NULL
	) STRICT`,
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

// touches notes in touched_refs the refs that a write to their table makes, moves, renames
// or deletes, so that no code that writes one can leave it out.
func touches(table, prefix, write string, rows ...string) string {
	var b strings.Builder
	b.WriteString(`CREATE TRIGGER ` + table + `_` + strings.ToLower(write) + ` AFTER ` + write + ` ON ` + table + ` BEGIN `)
	for _, row := range rows {
		repo, name := row+`.repo_id`, prefix+row+`.name`
		b.WriteString(`INSERT INTO touched_refs (repo_id, name) SELECT ` + repo + `, ` + name + `
			WHERE NOT EXISTS (SELECT 1 FROM touched_refs t WHERE t.repo_id = ` + repo + ` AND t.name = ` + name + `); `)
	}
	return b.String() + `END`
}

// refsWrite is the write of several refs that an event is of: what tells it from another in the
// repository, and how many branches and tags it has. ok is false for one that came alone, and for
// a ref that is neither, which such a write doesn't count.
func refsWrite(ev eventlog.Event) (write string, refs int, ok bool) {
	t := prdomain.WrittenTogether(ev.Payload)
	if _, ref := prdomain.WrittenRef(ev.Payload); t == nil || ref == "" {
		return "", 0, false
	}
	return fmt.Sprintf("%s at %s: %+v", ev.Actor, ts(ev), *t), t.Branches + t.Tags, true
}

// runLatestPush is the latest_push system. It runs after every system that
// writes a ref or a commit.
func runLatestPush(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
	if err := exec(ctx, tx, `UPDATE git_commits SET seq = ? WHERE seq IS NULL`, ev.Seq); err != nil {
		return err
	}
	// Whatever moves a merge queue's branches is among these too.
	if !prdomain.MovesQueues(ev.Payload) {
		return nil
	}
	if everywhere(ctx) {
		if err := exec(ctx, tx, `INSERT OR IGNORE INTO touched_refs (repo_id, name) SELECT repo_id, name FROM all_refs UNION SELECT repo_id, name FROM ref_moves`); err != nil {
			return err
		}
	}
	if err := exec(ctx, tx, `INSERT INTO ref_moves (repo_id, name, seq, sha, tag, was_sha, was_tag)
		SELECT r.repo_id, r.name, ?, r.sha, r.tag, NULL, 0 FROM touched r
		WHERE r.sha IS NOT NULL AND NOT EXISTS (SELECT 1 FROM ref_moves m WHERE m.repo_id = r.repo_id AND m.name = r.name AND m.sha = r.sha)
		ON CONFLICT (repo_id, name) DO UPDATE SET was_sha = sha, was_tag = tag, sha = excluded.sha, tag = excluded.tag, seq = excluded.seq`, ev.Seq); err != nil {
		return err
	}
	if err := exec(ctx, tx, `UPDATE ref_moves SET was_sha = sha, was_tag = tag, sha = NULL, tag = 0, seq = ?
		WHERE (repo_id, name) IN (SELECT repo_id, name FROM touched WHERE sha IS NULL) AND sha IS NOT NULL`, ev.Seq); err != nil {
		return err
	}
	if err := exec(ctx, tx, `DELETE FROM touched_refs`); err != nil {
		return err
	}
	if write, refs, ok := refsWrite(ev); ok {
		repo, _ := prdomain.WrittenRef(ev.Payload)
		tx.Exec(`INSERT INTO refs_writes (repo_id, write, first_seq, to_come) SELECT id, ?2, ?3, ?4 - 1 FROM repos WHERE full_name_key = ?1
			ON CONFLICT (repo_id) DO UPDATE SET write = excluded.write, first_seq = IIF(write = excluded.write AND to_come > 0, first_seq, excluded.first_seq),
				to_come = IIF(write = excluded.write AND to_come > 0, to_come - 1, excluded.to_come)`, key(repo), write, ev.Seq, refs)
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
