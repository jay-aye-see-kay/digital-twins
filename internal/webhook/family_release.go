package webhook

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// AboutRelease is what a release payload is about: the release, by its ID.
type AboutRelease struct {
	ID int64
	// Name, Body and TagName are edited's: the old values, nil for what didn't
	// change. MakeLatest is what the edit said of the latest release, nil for
	// nothing.
	Name, Body, TagName *string
	MakeLatest          *bool
}

// The release event's own actions.
const (
	published   = "published"
	released    = "released"
	prereleased = "prereleased"
)

// releaseHadNone is why an edit that gives a release its first name or notes
// has no payload: changes has only "from", a string.
const releaseHadNone = "what changes says of a release's name or body that wasn't there isn't documented (open question RL20)"

// release is the release event (docs/domain-releases.md#webhooks). All of it
// is believed, from the list of its actions on "Webhook events and payloads"
// and the notes under `release` on "Events that trigger workflows":
//
//   - created: "A draft was saved, or a release or pre-release was published
//     without previously being saved as a draft."
//   - published: "A release, pre-release, or draft of a release was published."
//   - released: "A release was published, or a pre-release was changed to a
//     release."
//   - prereleased: "A release was created and identified as a pre-release", and
//     not "for pre-releases published from draft releases".
//   - edited and deleted, of a draft too.
//
// unpublished has no cause here: the twin refuses to make a published release
// a draft again.
func release() Family {
	return Family{Event: "release", Causes: map[eventlog.Type]Rule{
		prdomain.TypeReleaseCreated: after(func(ctx context.Context, t *Tick, p prdomain.ReleaseCreated) error {
			actions := []string{created}
			switch {
			case p.Draft:
			case p.Prerelease:
				actions = append(actions, published, prereleased)
			default:
				actions = append(actions, published, released)
			}
			return t.oweRelease(ctx, p.Repo, AboutRelease{ID: t.Event.Seq}, actions...)
		}),
		prdomain.TypeReleasePublished: after(func(ctx context.Context, t *Tick, p prdomain.ReleasePublished) error {
			now, err := t.Pulls.ReleaseState(ctx, p.Release)
			if err != nil {
				return fmt.Errorf("%s: %w", t.event, err)
			}
			actions := []string{published}
			if !now.Prerelease {
				actions = append(actions, released)
			}
			return t.oweRelease(ctx, p.Repo, AboutRelease{ID: p.Release}, actions...)
		}),
		prdomain.TypeReleaseEdited: before(func(ctx context.Context, t *Tick, p prdomain.ReleaseEdited) (After, error) {
			was, err := t.Pulls.ReleaseState(ctx, p.Release)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", t.event, err)
			}
			return func(ctx context.Context) error {
				now, err := t.Pulls.ReleaseState(ctx, p.Release)
				if err != nil {
					return fmt.Errorf("%s: %w", t.event, err)
				}
				about, withheld := releaseEdit(was, now, p.MakeLatest)
				if err := t.oweIn(ctx, p.Repo, Notice{Action: edited, About: about, Withheld: withheld}); err != nil {
					return err
				}
				if was.Prerelease && !now.Prerelease && !now.Draft {
					return t.oweRelease(ctx, p.Repo, AboutRelease{ID: p.Release}, released)
				}
				return nil
			}, nil
		}),
		// The release as it was, so rendered before it goes.
		prdomain.TypeReleaseDeleted: before(func(ctx context.Context, t *Tick, p prdomain.ReleaseDeleted) (After, error) {
			return nil, t.oweRelease(ctx, p.Repo, AboutRelease{ID: p.Release}, deleted)
		}),
	}}
}

func (t *Tick) oweRelease(ctx context.Context, repo string, about AboutRelease, actions ...string) error {
	for _, action := range actions {
		if err := t.oweIn(ctx, repo, Notice{Action: action, About: about}); err != nil {
			return err
		}
	}
	return nil
}

// releaseEdit is the old value of what an edit changed, and why its payload
// can't be made.
func releaseEdit(was, now prproj.Release, asked prdomain.ReleaseLatest) (about AboutRelease, withheld string) {
	about.ID = was.ID
	if was.TagName != now.TagName {
		about.TagName = &was.TagName
	}
	for _, f := range []struct {
		was, now *string
		to       **string
	}{{was.Name, now.Name, &about.Name}, {was.Body, now.Body, &about.Body}} {
		switch {
		case text(f.was) == text(f.now) && (f.was == nil) == (f.now == nil):
		case f.was == nil:
			withheld = releaseHadNone
		default:
			*f.to = f.was
		}
	}
	if asked == prdomain.LatestTrue || asked == prdomain.LatestFalse {
		to := asked == prdomain.LatestTrue
		about.MakeLatest = &to
	}
	return about, withheld
}
