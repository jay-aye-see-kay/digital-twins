package webhook

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// AboutIssueLink is what a sub_issues or an issue_dependencies payload is about:
// two plain issues, by their IDs. Over is the parent, or the issue that blocks;
// Under is the sub-issue, or the issue that is blocked.
type AboutIssueLink struct{ Over, Under int64 }

const (
	subIssueReplaced = "whether a sub-issue that gets another parent in one write is announced as leaving the one it had isn't documented (open question W180)"
	issueLinkLost    = "whether a link that goes with its issue, deleted or transferred, or with its repository is announced isn't documented (open question W181)"
)

// issueLink is a kind of link between issues, and what each end's repository is
// told: the actions, without how they end.
type issueLink struct {
	kind        prdb.IssueLinkKind
	over, under string
}

const (
	linkAdded   = "_added"
	linkRemoved = "_removed"
)

func subIssueLink() issueLink {
	return issueLink{kind: prdb.SubIssueLink, over: "sub_issue", under: "parent_issue"}
}

// subIssues is the sub_issues event: the parent's repository hears of the
// sub-issue, and the sub-issue's of the parent. Another place in the parent's
// list is announced by nothing: GitHub has no action for it.
func subIssues() Family {
	l := subIssueLink()
	return Family{Event: "sub_issues", Causes: map[write.Type]Rule{
		prdomain.TypeSubIssueAdded: before(subIssueAdded),
		prdomain.TypeSubIssueRemoved: after(func(ctx context.Context, c *Cause, p prdomain.SubIssueRemoved) error {
			return c.oweLinked(ctx, l, linkRemoved, prdomain.IssueKey{Repo: p.Repo, Number: p.Number}, prdomain.IssueKey{Repo: p.SubRepo, Number: p.SubNumber})
		}),
		prdomain.TypeIssueDeleted:     issueLinksLost[prdomain.IssueDeleted](l),
		prdomain.TypeIssueTransferred: issueLinksLost[prdomain.IssueTransferred](l),
		orgdomain.TypeRepoDeleted:     repoLinksLost(l),
	}}
}

func subIssueAdded(ctx context.Context, c *Cause, p prdomain.SubIssueAdded) (After, error) {
	l := subIssueLink()
	links, err := c.linksOf(ctx, l, p.SubRepo, p.SubNumber)
	if err != nil {
		return nil, err
	}
	subs, err := c.issuesThat(ctx, prdb.IssueStateFilter{Repo: p.SubRepo, Number: p.SubNumber})
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context) error {
		for _, was := range links {
			if len(subs) != 1 || was.Under.ID != subs[0].ID {
				continue // one of its own sub-issues, which it keeps
			}
			if err := c.oweLink(ctx, l, linkRemoved, was, subIssueReplaced); err != nil {
				return err
			}
		}
		return c.oweLinked(ctx, l, linkAdded, prdomain.IssueKey{Repo: p.Repo, Number: p.Number}, prdomain.IssueKey{Repo: p.SubRepo, Number: p.SubNumber})
	}, nil
}

// issueLinksLost withholds the end of each link of an issue that goes.
func issueLinksLost[P prdomain.IssueEvent](l issueLink) Rule {
	return before(func(ctx context.Context, c *Cause, p P) (After, error) {
		repo, number := p.Issue()
		lost, err := c.linksOf(ctx, l, repo, number)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) error {
			for _, link := range lost {
				if err := c.oweLink(ctx, l, linkRemoved, link, issueLinkLost); err != nil {
					return err
				}
			}
			return nil
		}, nil
	})
}

// repoLinksLost withholds the end of each link into a repository that is
// deleted, from the repository at its other end.
func repoLinksLost(l issueLink) Rule {
	return before(func(ctx context.Context, c *Cause, p orgdomain.RepoDeleted) (After, error) {
		gone, err := c.Orgs.RepoID(ctx, p.Repo)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.event, err)
		}
		lost, err := c.linksOf(ctx, l, p.Repo, 0)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) error {
			for _, link := range lost {
				for _, n := range l.notices(linkRemoved, link, issueLinkLost) {
					if n.To.repo == gone {
						continue
					}
					if err := c.Owe(ctx, n); err != nil {
						return err
					}
				}
			}
			return nil
		}, nil
	})
}

func (c *Cause) linksOf(ctx context.Context, l issueLink, repo string, number int) ([]prdb.IssueLinkState, error) {
	links, err := c.Pulls.IssueLinkStates(ctx, l.kind, repo, number)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", c.event, err)
	}
	return links, nil
}

// oweLinked owes both ends of a link that an event names.
func (c *Cause) oweLinked(ctx context.Context, l issueLink, change string, over, under prdomain.IssueKey) error {
	var ends [2]prdb.IssueEnd
	for i, k := range []prdomain.IssueKey{over, under} {
		found, err := c.issuesThat(ctx, prdb.IssueStateFilter{Repo: k.Repo, Number: k.Number})
		if err != nil {
			return err
		}
		if len(found) != 1 {
			return fmt.Errorf("%w: %s names no issue %s#%d", ErrRule, c.Write.Type(), k.Repo, k.Number)
		}
		ends[i] = prdb.IssueEnd{ID: found[0].ID, RepoID: found[0].RepoID}
	}
	return c.oweLink(ctx, l, change, prdb.IssueLinkState{Over: ends[0], Under: ends[1]}, "")
}

func (c *Cause) oweLink(ctx context.Context, l issueLink, change string, link prdb.IssueLinkState, withheld string) error {
	for _, n := range l.notices(change, link, withheld) {
		if err := c.Owe(ctx, n); err != nil {
			return err
		}
	}
	return nil
}

// notices are what a link's change owes: to the repository of the parent or the
// blocking issue, then to the other's, the order both issues' timelines have the
// same in (captured: docs/domain-issues.md#events-and-the-timeline).
func (l issueLink) notices(change string, link prdb.IssueLinkState, withheld string) []Notice {
	about := AboutIssueLink{Over: link.Over.ID, Under: link.Under.ID}
	return []Notice{
		{Action: l.over + change, To: Repository(link.Over.RepoID), About: about, Withheld: withheld},
		{Action: l.under + change, To: Repository(link.Under.RepoID), About: about, Withheld: withheld},
	}
}
