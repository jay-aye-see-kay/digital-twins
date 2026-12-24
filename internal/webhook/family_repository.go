package webhook

import (
	"context"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// AboutRepository is what an edited repository's payload says besides the
// repository: each field that changed, in the schema's order.
type AboutRepository struct{ Changes []RepositoryChange }

// RepositoryChange is a changed field with its old value: a string, a list of
// topics, or nil for a description or a homepage there wasn't.
type RepositoryChange struct {
	Field string
	From  any
}

// Why the twin can't make a repository delivery.
const (
	repoForked    = "whether a fork is announced as a repository created too, in the account it is made in, isn't documented (open question W113)"
	repoHadNone   = "whether changes.topics.from is null or empty when there were no topics isn't documented (open question W114)"
	repoBranchNow = "whether renaming the default branch is announced as an edit of the repository isn't documented (open question W115)"
)

// repository is the repository event. A deletion is an organisation's own webhooks'
// alone: "GitHub Apps and repository webhooks will not receive this event". No event renames a repository or transfers one.
func repository() Family {
	return Family{Event: "repository", Causes: map[eventlog.Type]Rule{
		orgdomain.TypeRepoCreated:    onRepo(created),
		orgdomain.TypeRepoGenerated:  onRepo(created),
		orgdomain.TypeRepoForked:     withheld(created, repoForked),
		orgdomain.TypeRepoArchived:   onRepo("archived"),
		orgdomain.TypeRepoUnarchived: onRepo("unarchived"),
		orgdomain.TypeRepoDeleted: before(func(ctx context.Context, t *Tick, p orgdomain.RepoDeleted) (After, error) {
			id, err := t.Orgs.RepoID(ctx, p.Repo)
			if err != nil {
				return nil, fmt.Errorf("repository: %w", err)
			}
			return nil, t.Owe(ctx, Notice{Action: deleted, To: Repository(id).OrgHooks()})
		}),
		orgdomain.TypeRepoSettingsChanged: repoEdited(""),
		orgdomain.TypeRepoTopicsReplaced:  repoEdited(""),
		prdomain.TypeBranchRenamed:        repoEdited(repoBranchNow),
		orgdomain.TypeRepoVisibilityChanged: after(func(ctx context.Context, t *Tick, p orgdomain.RepoVisibilityChanged) error {
			action := "privatized"
			if p.Visibility == orgdomain.Public {
				action = "publicized"
			}
			return t.oweIn(ctx, p.Repo, Notice{Action: action})
		}),
	}}
}

// onRepo owes an action that says nothing besides the repository.
func onRepo(action string) Rule {
	return after(func(ctx context.Context, t *Tick, p eventlog.Payload) error {
		name, err := repoOf(p)
		if err != nil {
			return err
		}
		return t.oweIn(ctx, name, Notice{Action: action})
	})
}

// repoEdited owes edited when what the docs name changed: "The topics, default
// branch, description, or homepage of a repository was changed." Any other
// setting owes nothing. reason, if there is one, withholds it.
func repoEdited(reason string) Rule {
	return before(func(ctx context.Context, t *Tick, p eventlog.Payload) (After, error) {
		name, err := repoOf(p)
		if err != nil {
			return nil, err
		}
		was, err := t.repoState(ctx, name)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) error {
			now, err := t.repoState(ctx, name)
			if err != nil {
				return err
			}
			changes := repoChanges(was, now)
			if len(changes) == 0 {
				return nil
			}
			n := Notice{Action: edited, About: AboutRepository{Changes: changes}, Withheld: reason}
			if reason == "" && len(was.Topics) == 0 && len(now.Topics) > 0 {
				n.Withheld = repoHadNone
			}
			return t.oweIn(ctx, name, n)
		}, nil
	})
}

func repoChanges(was, now orgproj.RepoState) []RepositoryChange {
	var out []RepositoryChange
	if was.DefaultBranch != now.DefaultBranch {
		out = append(out, RepositoryChange{"default_branch", was.DefaultBranch})
	}
	for _, f := range []struct {
		field    string
		was, now *string
	}{{"description", was.Description, now.Description}, {"homepage", was.Homepage, now.Homepage}} {
		if text(f.was) != text(f.now) {
			out = append(out, RepositoryChange{f.field, f.was})
		}
	}
	if !slices.Equal(was.Topics, now.Topics) {
		out = append(out, RepositoryChange{"topics", was.Topics})
	}
	return out
}

func (t *Tick) repoState(ctx context.Context, repo string) (orgproj.RepoState, error) {
	s, err := t.Orgs.RepoState(ctx, repo)
	if err != nil {
		return orgproj.RepoState{}, fmt.Errorf("%s: %w", t.event, err)
	}
	return s, nil
}
