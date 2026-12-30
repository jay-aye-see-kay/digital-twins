package orgdb

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/consistency"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Stars and subscriptions (card 069). The counts REST and GraphQL serve
// (stargazers_count, watchers_count, subscribers_count, stargazerCount) are
// counted from these rows at read time, never stored.

// starFeature is card 069's: stars and subscriptions.
func starFeature() feature {
	return feature{
		tables: starTables(),
		// starBumpRules are card 069's. A star moves the repository's updated_at,
		// and so does watching it (captured: org-writes repo-2, cap-writes'
		// updated_at a second after alpha starred it, 080 to 083, and a second
		// after alpha watched it, 073 to 076). Believed: unstarring and every other
		// subscription change do too, as the counts are the repository's own.
		writes: []change{
			{statedb.Checked(checkRepoStarred, applyRepoStarred), on("the repository", "org-writes repo-2 080 to 083",
				func(p orgdomain.RepoStarred) bump { return repoBump(p.Repo) })},
			{statedb.Checked(checkRepoUnstarred, applyRepoUnstarred), on("the repository", "domain.md Stars and watching (believed)",
				func(p orgdomain.RepoUnstarred) bump { return repoBump(p.Repo) })},
			{statedb.Checked(checkRepoSubscriptionSet, applyRepoSubscriptionSet), on("the repository", "org-writes repo-2 073 to 076",
				func(p orgdomain.RepoSubscriptionSet) bump { return repoBump(p.Repo) })},
		},
	}
}

// starTables are the stars and subscriptions, after the repositories they
// belong to.
func starTables() []string {
	return []string{
		// One user's star on one repository: the repo_starred write's
		// sequence (the star's ID, for cursors and ties) and time
		// (starred_at). Unstarring deletes it.
		`CREATE TABLE stars (
		id INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		user_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		starred_at TEXT NOT NULL,
		UNIQUE (repo_id, user_id)
	) STRICT`,
		`CREATE INDEX stars_by_user ON stars (user_id, id)`,

		// The search index's star counts: a repository's count as the
		// index has it, a row each time the live count changes (the
		// write's sequence), readable from indexed_at, the change's time
		// plus the consistency setting search_delay then (runStarIndex).
		// Search's stars: and sort=stars read the newest row the clock
		// has reached (IndexedStars); every other read counts stars.
		`CREATE TABLE star_index (
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		seq INTEGER NOT NULL,
		stars INTEGER NOT NULL,
		indexed_at TEXT NOT NULL,
		PRIMARY KEY (repo_id, seq)
	) STRICT`,

		// One user's subscription to one repository, watching or ignoring
		// it: the latest repo_subscription_set's sequence and time (GitHub's
		// created_at moves with each change, believed). Removing it deletes
		// the row.
		`CREATE TABLE subscriptions (
		id INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		user_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		state TEXT NOT NULL CHECK (state IN ('subscribed', 'ignored')),
		created_at TEXT NOT NULL,
		UNIQUE (repo_id, user_id)
	) STRICT`,
		`CREATE INDEX subscriptions_by_user ON subscriptions (user_id, id)`,
	}
}

// repoIDOf and userIDOf find a write's repository, by its full name, and
// its user, by the actor's login.
const (
	repoIDOf = `(SELECT id FROM repos WHERE full_name_key = ?)`
	userIDOf = `(SELECT id FROM actors WHERE login_key = ? AND kind = 'User')`
)

func applyRepoStarred(tx statedb.Tx, w write.Write, p orgdomain.RepoStarred) {
	tx.Exec(`INSERT INTO stars (id, repo_id, user_id, starred_at)
		VALUES (?, `+repoIDOf+`, `+userIDOf+`, ?)`, w.Seq, key(p.Repo), key(w.Actor), ts(w))
}

func applyRepoUnstarred(tx statedb.Tx, w write.Write, p orgdomain.RepoUnstarred) {
	tx.Exec(`DELETE FROM stars WHERE repo_id = `+repoIDOf+` AND user_id = `+userIDOf,
		key(p.Repo), key(w.Actor))
}

func applyRepoSubscriptionSet(tx statedb.Tx, w write.Write, p orgdomain.RepoSubscriptionSet) {
	if p.State == orgdomain.Unsubscribed {
		tx.Exec(`DELETE FROM subscriptions WHERE repo_id = `+repoIDOf+` AND user_id = `+userIDOf,
			key(p.Repo), key(w.Actor))
		return
	}
	tx.Exec(`INSERT INTO subscriptions (id, repo_id, user_id, state, created_at)
		VALUES (?, `+repoIDOf+`, `+userIDOf+`, ?, ?)
		ON CONFLICT (repo_id, user_id) DO UPDATE SET id = excluded.id, state = excluded.state, created_at = excluded.created_at`,
		w.Seq, key(p.Repo), key(w.Actor), string(p.State), ts(w))
}

// eraseStars takes a repository's stars and watchers as it goes private; its ignored subscriptions
// stay.
func eraseStars(tx statedb.Tx, repo string) {
	tx.ExecAll(`DELETE FROM stars WHERE repo_id = `+repoIDOf, key(repo))
	tx.ExecAll(`DELETE FROM subscriptions WHERE state = 'subscribed' AND repo_id = `+repoIDOf, key(repo))
}

// runStarIndex gives every repository whose star count no longer matches the
// search index's last count a new one, which the index has search_delay
// seconds after this write (captured: search 082 to 088, a search in the
// second of a star didn't find the repository by stars:>=1 and one 6 s
// later did; one in the second of the unstar still found it, with
// stargazers_count already 0, and one 31 s later didn't). Brute force over
// every repository, so a star that goes any way (an unstar, a block, lost
// access, a deleted repository) reaches the index the same way.
func runStarIndex(tx statedb.Tx, w write.Write) {
	settings := statedb.Must(consistency.Load(tx.Context(), tx))
	indexed := statedb.FormatTime(w.At.Add(time.Duration(settings.SearchDelay) * time.Second))
	tx.ExecAll(`INSERT INTO star_index (repo_id, seq, stars, indexed_at)
		SELECT id, ?, live, ? FROM (SELECT r.id AS id,
			(SELECT count(*) FROM stars s WHERE s.repo_id = r.id) AS live,
			COALESCE((SELECT i.stars FROM star_index i WHERE i.repo_id = r.id ORDER BY i.seq DESC LIMIT 1), 0) AS last
			FROM repos r)
		WHERE live != last`, w.Seq, indexed)
}
