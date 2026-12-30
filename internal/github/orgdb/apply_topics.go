package orgdb

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// topicFeature is card 074's: repositories' topics.
func topicFeature() feature {
	return feature{
		tables: topicTables(),
		writes: []change{
			// A guess, like the settings: topics are edited beside the
			// description in GitHub's UI.
			{statedb.Checked(checkRepoTopicsReplaced, applyRepoTopicsReplaced), on("the repository", "domain.md Repository (topics, beside the description in GitHub's UI)",
				func(p orgdomain.RepoTopicsReplaced) bump { return repoBump(p.Repo) })},
		},
	}
}

// applyRepoTopicsReplaced makes the repository's topics the write's names, in
// order (card 074). A topic is GitHub's, not the repository's: the first
// write to name one creates it (its ID the write's i'th child), and it stays
// when no repository has it any more (believed: GitHub's topics outlive
// their repositories, and Query.topic finds one by name). A topic the
// repository still has keeps its RepositoryTopic row and ID, moved to its new
// position (believed); one it gains gets a row whose ID is the write's
// child; one it loses is deleted.
func applyRepoTopicsReplaced(tx statedb.Tx, w write.Write, p orgdomain.RepoTopicsReplaced) {
	names := settingsJSON(p.Names)
	tx.ExecAll(`DELETE FROM repo_topics WHERE repo_id = `+repoID+`
		AND topic_id NOT IN (SELECT t.id FROM topics t JOIN json_each(?) j ON j.value = t.name)`,
		key(p.Repo), names)
	for i, name := range p.Names {
		id := ids.Child(w.Seq, i+1)
		tx.ExecAll(`INSERT INTO topics (id, name) VALUES (?, ?) ON CONFLICT (name) DO NOTHING`, id, name)
		tx.Exec(`INSERT INTO repo_topics (id, repo_id, topic_id, position)
			VALUES (?, `+repoID+`, (SELECT id FROM topics WHERE name = ?), ?)
			ON CONFLICT (repo_id, topic_id) DO UPDATE SET position = excluded.position`,
			id, key(p.Repo), name, i+1)
	}
}
