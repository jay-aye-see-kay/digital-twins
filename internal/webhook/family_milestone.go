package webhook

import (
	"context"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// AboutMilestone is what a milestone payload is about: the milestone, by its ID.
type AboutMilestone struct {
	ID int64
	// Title, Description and DueOn are edited's: the old values, nil for what
	// didn't change.
	Title, Description *string
	DueOn              *time.Time
}

// milestone is the milestone event: a repository's milestone made, edited,
// closed, opened again or deleted.
func milestone() Family {
	return Family{Event: "milestone", Causes: map[eventlog.Type]Rule{
		prdomain.TypeMilestoneCreated: after(func(ctx context.Context, t *Tick, p prdomain.MilestoneCreated) error {
			return t.oweIn(ctx, p.Repo, Notice{Action: created, About: AboutMilestone{ID: t.Event.Seq}})
		}),
		prdomain.TypeMilestoneChanged: before(func(ctx context.Context, t *Tick, p prdomain.MilestoneChanged) (After, error) {
			was, err := t.milestoneOf(ctx, p.Repo, p.Number)
			if err != nil {
				return nil, err
			}
			return func(ctx context.Context) error {
				now, err := t.milestoneOf(ctx, p.Repo, p.Number)
				if err != nil {
					return err
				}
				for _, n := range milestoneChanged(was, now) {
					if err := t.oweIn(ctx, p.Repo, n); err != nil {
						return err
					}
				}
				return nil
			}, nil
		}),
		// The milestone as it was, so rendered before it goes.
		prdomain.TypeMilestoneDeleted: before(func(ctx context.Context, t *Tick, p prdomain.MilestoneDeleted) (After, error) {
			was, err := t.milestoneOf(ctx, p.Repo, p.Number)
			if err != nil {
				return nil, err
			}
			return nil, t.oweIn(ctx, p.Repo, Notice{Action: deleted, About: AboutMilestone{ID: was.ID}})
		}),
	}}
}

// milestoneChanged announces what a change edited, and that it closed the
// milestone or opened it again: two notices for one that does both (open
// question W89), and none for one that restates what was there, which no API
// makes an event of.
func milestoneChanged(was, now prproj.Milestone) []Notice {
	var out []Notice
	about := AboutMilestone{ID: was.ID}
	if was.Title != now.Title {
		about.Title = &was.Title
	}
	var withheld string
	about.Description, withheld = oldText(was.Description, now.Description)
	switch {
	case now.DueOn == nil || was.DueOn != nil && was.DueOn.Equal(*now.DueOn): // it can't be taken away
	case was.DueOn == nil:
		withheld = facetHadNone
	default:
		about.DueOn = was.DueOn
	}
	if about != (AboutMilestone{ID: was.ID}) || withheld != "" {
		out = append(out, Notice{Action: edited, About: about, Withheld: withheld})
	}
	if was.Closed != now.Closed {
		action := opened
		if now.Closed {
			action = closed
		}
		out = append(out, Notice{Action: action, About: AboutMilestone{ID: was.ID}})
	}
	return out
}

func (t *Tick) milestoneOf(ctx context.Context, repo string, number int) (prproj.Milestone, error) {
	m, err := t.Pulls.MilestoneState(ctx, repo, number)
	if err != nil {
		return prproj.Milestone{}, fmt.Errorf("%s: %w", t.event, err)
	}
	return m, nil
}
