package webhook

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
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
	return Family{Event: "label", Causes: map[write.Type]Rule{
		prdomain.TypeLabelCreated: after(func(ctx context.Context, c *Cause, p prdomain.LabelCreated) error {
			return c.oweIn(ctx, p.Repo, Notice{Action: created, About: AboutLabel{ID: ids.Child(c.Write.Seq, 1)}})
		}),
		prdomain.TypeLabelChanged: before(func(ctx context.Context, c *Cause, p prdomain.LabelChanged) (After, error) {
			was, err := c.labelOf(ctx, p.Repo, p.Label)
			if err != nil {
				return nil, err
			}
			return func(ctx context.Context) error {
				name := p.Label
				if p.Name != nil {
					name = *p.Name
				}
				now, err := c.labelOf(ctx, p.Repo, name)
				if err != nil {
					return err
				}
				about, withheld := labelEdit(was, now)
				if about == (AboutLabel{ID: was.ID}) && withheld == "" {
					return nil // what was there, restated, which no API makes an event of
				}
				return c.oweIn(ctx, p.Repo, Notice{Action: edited, About: about, Withheld: withheld})
			}, nil
		}),
		// The label as it was, so rendered before it goes.
		prdomain.TypeLabelDeleted: before(func(ctx context.Context, c *Cause, p prdomain.LabelDeleted) (After, error) {
			was, err := c.labelOf(ctx, p.Repo, p.Label)
			if err != nil {
				return nil, err
			}
			return nil, c.oweIn(ctx, p.Repo, Notice{Action: deleted, About: AboutLabel{ID: was.ID}})
		}),
		// A fork starts without labels.
		orgdomain.TypeRepoCreated:   withheld(created, labelsOfARepo),
		orgdomain.TypeRepoGenerated: withheld(created, labelsOfARepo),
	}}
}

// labelEdit is the old value of what differs, and why its payload can't be made.
func labelEdit(was, now prdb.Label) (about AboutLabel, withheld string) {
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

func (c *Cause) labelOf(ctx context.Context, repo, name string) (prdb.Label, error) {
	l, err := c.Pulls.LabelState(ctx, repo, name)
	if err != nil {
		return prdb.Label{}, fmt.Errorf("%s: %w", c.event, err)
	}
	return l, nil
}
