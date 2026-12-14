package prproj

import (
	"context"
	"database/sql"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// GitHub makes a new repository's default labels after it has finished
// creating it, five a second: captured twice (2026-12-02, new-repos), the
// first five a second or three after pushed_at and the other five a second
// later. The twin makes the first five defaultLabelsAfter the repository's
// setup and each next five a second later, which keeps GitHub's order.
const (
	defaultLabelsAfter     = time.Second
	defaultLabelsPerSecond = 5
)

// runDefaultLabels gives a new repository, but not a fork, GitHub's default
// labels (prdomain.DefaultLabels), as the domain's index does: one made from
// a template too, which has no SetupTime (believed: GitHub's docs say a
// template's issues aren't copied, and say nothing of its labels). Their IDs
// are children of the repository's creation, in the order GitHub makes them.
func runDefaultLabels(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
	var (
		repo  string
		setUp time.Duration
	)
	switch p := ev.Payload.(type) {
	case orgdomain.RepoCreated:
		repo, setUp = p.Owner+"/"+p.Name, orgdomain.SetupTime
	case orgdomain.RepoGenerated:
		repo = p.Owner + "/" + p.Name
	default:
		return nil
	}
	repoID, err := repoIDOf(ctx, tx, repo)
	if err != nil {
		return err
	}
	first := ev.At.Add(setUp + defaultLabelsAfter)
	for i, l := range prdomain.DefaultLabels() {
		at := projection.FormatTime(first.Add(time.Duration(i/defaultLabelsPerSecond) * time.Second))
		if err := exec(ctx, tx, `INSERT INTO labels (id, repo_id, name, name_key, color, description, is_default, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?)`, ids.Child(ev.Seq, i+1), repoID, l.Name, key(l.Name), l.Color, null(l.Description), at, at); err != nil {
			return err
		}
	}
	return nil
}

// runDeletedLabels removes the labels label_deleted marked, and by cascade
// takes them off the pull requests that carried them.
func runDeletedLabels(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
	if _, ok := ev.Payload.(prdomain.LabelDeleted); !ok {
		return nil
	}
	return exec(ctx, tx, `DELETE FROM labels WHERE deleted = 1`)
}

// runDeletedMilestones removes the milestones milestone_deleted marked; the
// issues and pull requests in them lose it by the column's ON DELETE SET NULL.
func runDeletedMilestones(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
	if _, ok := ev.Payload.(prdomain.MilestoneDeleted); !ok {
		return nil
	}
	return exec(ctx, tx, `DELETE FROM milestones WHERE deleted = 1`)
}
