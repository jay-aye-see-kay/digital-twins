package webhook

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// AboutLabel is what a label payload is about: the label, by its ID.
type AboutLabel struct {
	ID int64
	// Name, Color and Description are edited's: the old values, nil for what
	// didn't change.
	Name, Color, Description *string
}

// Why the twin can't make a label or a milestone delivery.
const (
	facetHadNone  = "what changes says of a description or a due date that wasn't there isn't documented (open question W85)"
	labelsOfARepo = "whether a new repository's default labels are announced isn't documented (open question W86)"
)

// label is the label event: a repository's label made, edited or deleted.
func label() Family {
	return Family{Event: "label", Causes: map[eventlog.Type]Rule{
		prdomain.TypeLabelCreated: after(func(ctx context.Context, t *Tick, p prdomain.LabelCreated) error {
			return t.oweIn(ctx, p.Repo, Notice{Action: created, About: AboutLabel{ID: ids.Child(t.Event.Seq, 1)}})
		}),
		prdomain.TypeLabelChanged: before(func(ctx context.Context, t *Tick, p prdomain.LabelChanged) (After, error) {
			was, err := t.labelOf(ctx, p.Repo, p.Label)
			if err != nil {
				return nil, err
			}
			return func(ctx context.Context) error {
				name := p.Label
				if p.Name != nil {
					name = *p.Name
				}
				now, err := t.labelOf(ctx, p.Repo, name)
				if err != nil {
					return err
				}
				about, withheld := labelEdit(was, now)
				if about == (AboutLabel{ID: was.ID}) && withheld == "" {
					return nil // what was there, restated, which no API makes an event of
				}
				return t.oweIn(ctx, p.Repo, Notice{Action: edited, About: about, Withheld: withheld})
			}, nil
		}),
		// The label as it was, so rendered before it goes.
		prdomain.TypeLabelDeleted: before(func(ctx context.Context, t *Tick, p prdomain.LabelDeleted) (After, error) {
			was, err := t.labelOf(ctx, p.Repo, p.Label)
			if err != nil {
				return nil, err
			}
			return nil, t.oweIn(ctx, p.Repo, Notice{Action: deleted, About: AboutLabel{ID: was.ID}})
		}),
		// A fork starts without labels.
		orgdomain.TypeRepoCreated:   withheld(created, labelsOfARepo),
		orgdomain.TypeRepoGenerated: withheld(created, labelsOfARepo),
	}}
}

// labelEdit is the old value of what differs, and why its payload can't be made.
func labelEdit(was, now prproj.Label) (about AboutLabel, withheld string) {
	about.ID = was.ID
	if was.Name != now.Name {
		about.Name = &was.Name
	}
	if was.Color != now.Color {
		about.Color = &was.Color
	}
	about.Description, withheld = oldText(was.Description, now.Description)
	return about, withheld
}

// oldText is a description's old value if it is another now, and why its payload
// can't be made if there was none.
func oldText(was, now *string) (from *string, withheld string) {
	switch {
	case text(was) == text(now):
		return nil, ""
	case text(was) == "":
		return nil, facetHadNone
	}
	return was, ""
}

func (t *Tick) labelOf(ctx context.Context, repo, name string) (prproj.Label, error) {
	l, err := t.Pulls.LabelState(ctx, repo, name)
	if err != nil {
		return prproj.Label{}, fmt.Errorf("%s: %w", t.event, err)
	}
	return l, nil
}
