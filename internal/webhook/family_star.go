package webhook

import (
	"context"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

const starLost = "whether a star that GitHub takes back with its user's access, or as they are blocked, or as the repository goes private, is announced isn't documented (open question W118)"

// star is the star event: a repository starred, and a star taken back.
func star() Family {
	return Family{Event: "star", Causes: map[eventlog.Type]Rule{
		orgdomain.TypeRepoStarred:         onRepo(created),
		orgdomain.TypeRepoUnstarred:       onRepo(deleted),
		orgdomain.TypeCollaboratorRemoved: starsLost(func(p orgdomain.CollaboratorRemoved) string { return p.User }),
		orgdomain.TypeOutsideCollaboratorRemoved: starsLost(
			func(p orgdomain.OutsideCollaboratorRemoved) string { return p.User }),
		orgdomain.TypeUserBlocked:           starsLost(func(p orgdomain.UserBlocked) string { return p.User }),
		orgdomain.TypeRepoVisibilityChanged: starsErased(),
	}}
}

// starsErased withholds deleted for each star a repository loses as it goes
// private.
func starsErased() Rule {
	return before(func(ctx context.Context, t *Tick, p orgdomain.RepoVisibilityChanged) (After, error) {
		if p.Visibility != orgdomain.Private {
			return nil, nil
		}
		n, err := t.Orgs.Stars(ctx, p.Repo)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", t.event, err)
		}
		return func(ctx context.Context) error {
			for range n {
				if err := t.oweIn(ctx, p.Repo, Notice{Action: deleted, Withheld: starLost}); err != nil {
					return err
				}
			}
			return nil
		}, nil
	})
}

// starsLost withholds deleted for each star of the user's that the event takes.
func starsLost[P eventlog.Payload](user func(P) string) Rule {
	return before(func(ctx context.Context, t *Tick, p P) (After, error) {
		was, err := t.Orgs.StarredBy(ctx, user(p))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", t.event, err)
		}
		if len(was) == 0 {
			return nil, nil
		}
		return func(ctx context.Context) error {
			now, err := t.Orgs.StarredBy(ctx, user(p))
			if err != nil {
				return fmt.Errorf("%s: %w", t.event, err)
			}
			for _, repo := range was {
				if slices.Contains(now, repo) {
					continue
				}
				if err := t.Owe(ctx, Notice{Action: deleted, To: Repository(repo), Withheld: starLost}); err != nil {
					return err
				}
			}
			return nil
		}, nil
	})
}
