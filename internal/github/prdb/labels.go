package prdb

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/consistency"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// GitHub makes a new repository's default labels after it has finished
// creating it, five a second: captured twice (2026-12-02, new-repos), the
// first five a second or three after pushed_at and the other five a second
// later. The twin dates the first five defaultLabelsAfter the repository's
// set-up and each next five a second later, which keeps GitHub's order. They are
// there from the creation's write, dated by it until the clock reaches the last
// of those times (labelCreatedAt).
const (
	defaultLabelsAfter     = time.Second
	defaultLabelsPerSecond = 5
)

// setupDelay is how long after its creation GitHub finishes creating a
// repository made in this write (repo_setup_delay).
func setupDelay(tx statedb.Tx) time.Duration {
	s := statedb.Must(consistency.Load(tx.Context(), tx))
	return time.Duration(s.RepoSetupDelay) * time.Second
}

// runDefaultLabels gives a new repository, but not a fork, GitHub's default
// labels (prdomain.DefaultLabels): one made from a template too, which has no set-up delay
// (believed: GitHub's docs say a template's issues aren't copied, and say nothing of its labels).
// Their IDs are children of the repository's creation, in the order GitHub makes them.
func runDefaultLabels(tx statedb.Tx, w write.Write) {
	var (
		repo  string
		setUp time.Duration
	)
	atOnce := false
	switch p := w.Payload.(type) {
	case orgdomain.RepoCreated:
		setUp = setupDelay(tx)
		repo, atOnce = p.Owner+"/"+p.Name, setUp == 0
	case orgdomain.RepoGenerated:
		repo = p.Owner + "/" + p.Name
	default:
		return
	}
	repoID := repoIDOf(tx, repo)
	labels := prdomain.DefaultLabels()
	first := w.At.Add(setUp + defaultLabelsAfter)
	madeAt := func(i int) string {
		if atOnce {
			return ""
		}
		return statedb.FormatTime(first.Add(time.Duration(i/defaultLabelsPerSecond) * time.Second))
	}
	for i, l := range labels {
		tx.ExecAll(`INSERT INTO labels (id, repo_id, name, name_key, color, description, is_default, created_at, updated_at, made_at, made_visible_at)
			VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?, ?, ?)`, ids.Child(w.Seq, i+1), repoID, l.Name, key(l.Name), l.Color, null(l.Description), ts(w), ts(w), null(madeAt(i)), null(madeAt(len(labels)-1)))
	}
}

// runDeletedLabels removes the labels label_deleted marked, and by cascade
// takes them off the pull requests that carried them.
func runDeletedLabels(tx statedb.Tx, w write.Write) {
	if _, ok := w.Payload.(prdomain.LabelDeleted); !ok {
		return
	}
	tx.ExecAll(`DELETE FROM labels WHERE deleted = 1`)
}

// runDeletedMilestones removes the milestones milestone_deleted marked; the
// issues and pull requests in them lose it by the column's ON DELETE SET NULL.
func runDeletedMilestones(tx statedb.Tx, w write.Write) {
	if _, ok := w.Payload.(prdomain.MilestoneDeleted); !ok {
		return
	}
	tx.ExecAll(`DELETE FROM milestones WHERE deleted = 1`)
}
