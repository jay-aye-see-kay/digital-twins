package graphql

import (
	"context"
	"fmt"
	"html"
	"strings"
	"unicode/utf8"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The rest of milestone 1's Repository fields (card 082,
// docs/graphql-organisation.md "The remaining repository fields"): the
// lists of users, what a repository's files decide, its description as
// HTML, and what depends on the viewer. Believed, all of it: no capture
// selects them.

func (rr repositoryResolver) notFound(obj *model.Repository) string {
	return "Could not resolve to a Repository with the name '" + obj.NameWithOwner + "'."
}

// AssignableUsers are the users the repository's issues and pull requests
// can be assigned to (orgproj.Assignable), by user ID.
func (rr repositoryResolver) AssignableUsers(ctx context.Context, obj *model.Repository, after, before *string, first, last *int, query *string) (*model.UserConnection, error) {
	return rr.repoUsers(ctx, obj, connArgs{first: first, last: last, after: after, before: before, field: "assignableUsers", named: true},
		orgproj.RepoUserQuery{Kind: orgproj.Assignable, Query: deref(query)})
}

// MentionableUsers are the users with access to the repository and those
// who took part in its pull requests (orgproj.Mentionable), by user ID.
func (rr repositoryResolver) MentionableUsers(ctx context.Context, obj *model.Repository, after, before *string, first, last *int, query *string) (*model.UserConnection, error) {
	v := viewerOf(ctx)
	ids, err := rr.r.pulls.Participants(ctx, v, obj.NameWithOwner)
	if err != nil {
		return nil, fail(err, rr.notFound(obj))
	}
	return rr.repoUsers(ctx, obj, connArgs{first: first, last: last, after: after, before: before, field: "mentionableUsers", named: true},
		orgproj.RepoUserQuery{Kind: orgproj.Mentionable, Query: deref(query), Participants: ids})
}

func (rr repositoryResolver) repoUsers(ctx context.Context, obj *model.Repository, args connArgs, q orgproj.RepoUserQuery) (*model.UserConnection, error) {
	p, err := args.page(ctx)
	if err != nil {
		return nil, err
	}
	q.Page = p
	page, err := rr.r.reader.RepoUsers(ctx, viewerOf(ctx), obj.NameWithOwner, q)
	if err != nil {
		return nil, cursorError(fail(err, rr.notFound(obj)), p)
	}
	nodes, edges := mapPage(page, userModel,
		func(cursor string, n *model.User) *model.UserEdge { return &model.UserEdge{Cursor: cursor, Node: n} })
	return &model.UserConnection{Edges: edges, Nodes: nodes, PageInfo: pageInfo(page), TotalCount: page.Total}, nil
}

// maxSuggestedLogins is how many of loginNames GitHub uses ("Only the first
// 10 logins will be used", the argument's description).
const maxSuggestedLogins = 10

// SuggestedActors are the actors that can be attributed to the
// repository's content. CAN_BE_ASSIGNED is the assignable users (believed:
// GitHub adds its Copilot coding agent where it is enabled, which the twin
// doesn't model); CAN_BE_AUTHOR, and no capability, are not implemented,
// as what they list wasn't seen.
func (rr repositoryResolver) SuggestedActors(ctx context.Context, obj *model.Repository, after, before *string, capabilities []model.RepositorySuggestedActorFilter, first, last *int, loginNames, query *string) (*model.ActorConnection, error) {
	if len(capabilities) == 0 || capabilities[0] != model.RepositorySuggestedActorFilterCanBeAssigned ||
		len(capabilities) > 1 && capabilities[1] != model.RepositorySuggestedActorFilterCanBeAssigned {
		return nil, notImplementedArg("Repository.suggestedActors(capabilities:) other than [CAN_BE_ASSIGNED]")
	}
	q := orgproj.RepoUserQuery{Kind: orgproj.Assignable, Query: deref(query)}
	if loginNames != nil {
		q.Logins = []string{}
		for l := range strings.SplitSeq(*loginNames, ",") {
			if l = strings.TrimSpace(l); l != "" && len(q.Logins) < maxSuggestedLogins {
				q.Logins = append(q.Logins, l)
			}
		}
	}
	users, err := rr.repoUsers(ctx, obj, connArgs{first: first, last: last, after: after, before: before, field: "suggestedActors", named: true}, q)
	if err != nil {
		return nil, err
	}
	out := &model.ActorConnection{PageInfo: users.PageInfo, TotalCount: users.TotalCount}
	for _, e := range users.Edges {
		out.Nodes = append(out.Nodes, e.Node)
		out.Edges = append(out.Edges, &model.ActorEdge{Cursor: e.Cursor, Node: e.Node})
	}
	return out, nil
}

// community reads the repository's community health files
// (prproj.CommunityFiles).
func (rr repositoryResolver) community(ctx context.Context, obj *model.Repository) (prproj.CommunityFiles, error) {
	c, err := rr.r.pulls.CommunityFiles(ctx, viewerOf(ctx), obj.NameWithOwner)
	if err != nil {
		return prproj.CommunityFiles{}, fail(err, rr.notFound(obj))
	}
	return c, nil
}

// ContactLinks are the issue template config's contact links: none without
// a config (believed: an empty list, not null). A config's links aren't
// read, so a repository with one is not implemented.
func (rr repositoryResolver) ContactLinks(ctx context.Context, obj *model.Repository) ([]*model.RepositoryContactLink, error) {
	c, err := rr.community(ctx, obj)
	if err != nil {
		return nil, err
	}
	if c.IssueTemplateConfig {
		return nil, notImplementedArg("Repository.contactLinks of a repository with an issue template config")
	}
	return []*model.RepositoryContactLink{}, nil
}

// IsBlankIssuesEnabled is true without an issue template config, which is
// what turns blank issues off; with one it is not implemented, as the
// config isn't read.
func (rr repositoryResolver) IsBlankIssuesEnabled(ctx context.Context, obj *model.Repository) (bool, error) {
	c, err := rr.community(ctx, obj)
	if err != nil {
		return false, err
	}
	if c.IssueTemplateConfig {
		return false, notImplementedArg("Repository.isBlankIssuesEnabled of a repository with an issue template config")
	}
	return true, nil
}

// FundingLinks are FUNDING.yml's links: none without one; with one, not
// implemented, as it isn't read.
func (rr repositoryResolver) FundingLinks(ctx context.Context, obj *model.Repository) ([]*model.FundingLink, error) {
	c, err := rr.community(ctx, obj)
	if err != nil {
		return nil, err
	}
	if c.Funding {
		return nil, notImplementedArg("Repository.fundingLinks of a repository with a FUNDING.yml")
	}
	return []*model.FundingLink{}, nil
}

// IsSecurityPolicyEnabled is whether the repository has a SECURITY.md, its
// own or its owner's .github's.
func (rr repositoryResolver) IsSecurityPolicyEnabled(ctx context.Context, obj *model.Repository) (*bool, error) {
	c, err := rr.community(ctx, obj)
	if err != nil {
		return nil, err
	}
	return &c.SecurityPolicy, nil
}

// SecurityPolicyURL is the repository's security policy page while it has
// one, null otherwise (believed: GitHub's /security/policy page, which shows
// the policy wherever it comes from).
func (rr repositoryResolver) SecurityPolicyURL(ctx context.Context, obj *model.Repository) (*string, error) {
	c, err := rr.community(ctx, obj)
	if err != nil || !c.SecurityPolicy {
		return nil, err
	}
	return new(obj.URL + "/security/policy"), nil
}

// DescriptionHTML is the description in a div, escaped, as the
// organisation's (descriptionText), and an empty div without one (believed:
// the field is non-null).
func (repositoryResolver) DescriptionHTML(_ context.Context, obj *model.Repository) (string, error) {
	if obj.Description == nil {
		return "<div></div>", nil
	}
	text, err := plainDescription("Repository.descriptionHTML", *obj.Description)
	if err != nil {
		return "", err
	}
	return "<div>" + text + "</div>", nil
}

// ShortDescriptionHTML is the description escaped, with no div and no
// links, and "" without one (believed). One longer than limit characters
// is not implemented, as GitHub's truncation wasn't seen.
// shortDescriptionLimit is shortDescriptionHTML's limit by default (the
// schema's).
const shortDescriptionLimit = 200

func (repositoryResolver) ShortDescriptionHTML(_ context.Context, obj *model.Repository, limit *int) (string, error) {
	if obj.Description == nil {
		return "", nil
	}
	n := shortDescriptionLimit
	if limit != nil {
		n = *limit
	}
	if utf8.RuneCountInString(*obj.Description) > n {
		return "", notImplementedArg("Repository.shortDescriptionHTML of a description longer than its limit")
	}
	return plainDescription("Repository.shortDescriptionHTML", *obj.Description)
}

// plainDescription is a description escaped as GitHub renders plain text,
// or not implemented for one GitHub would render more of: mentions, links,
// issue references, :emoji: codes or markup, and an empty one, whose
// rendering wasn't seen (as Organization.descriptionHTML).
func plainDescription(coord, d string) (string, error) {
	if d == "" || strings.ContainsAny(d, "@#:/<>&") || strings.Contains(d, "www.") {
		return "", notImplementedArg(coord + " (a description with mentions, links, references, emoji or markup, or an empty one)")
	}
	return html.EscapeString(d), nil
}

// ViewerCanCreateIssues is whether the viewer may open an issue: the
// repository has issues on and isn't archived, the viewer isn't blocked by
// its owner, and an App's installation has issues: write (believed, from
// GitHub's docs on blocking and on the issues setting). The page on blocking
// says that they cannot "Open issues", so false is documented for someone
// blocked, though the words of createIssue's refusal aren't
// (docs/domain.md#blocks).
func (rr repositoryResolver) ViewerCanCreateIssues(ctx context.Context, obj *model.Repository) (bool, error) {
	if !obj.HasIssuesEnabled || obj.IsArchived {
		return false, nil
	}
	if g := auth.CredentialFrom(ctx).Installation; g != nil {
		return g.Permissions[permIssues] == levelWrite, nil
	}
	v := viewerOf(ctx)
	if v == "" || isBot(v) {
		return false, nil
	}
	repo, err := rr.r.reader.RepoByID(ctx, v, int64(*obj.DatabaseID))
	if err != nil {
		return false, fail(err, rr.notFound(obj))
	}
	blocked, err := rr.r.reader.IsBlocked(ctx, repo.Owner.ID, string(v))
	if err != nil {
		return false, fmt.Errorf("viewer can create issues: %w", err)
	}
	return !blocked, nil
}

// viewerEmails are the viewer's addresses (card 067's), then the noreply
// address, verified and never primary, or nil for a bot, which has none.
// REST's lists leave the noreply address out (captured: org-writes
// profile-1 008 and 009), but a commit may use it.
func (rr repositoryResolver) viewerEmails(ctx context.Context) ([]orgproj.Email, error) {
	v := viewerOf(ctx)
	if v == "" || isBot(v) {
		return nil, nil
	}
	a, err := rr.r.reader.User(ctx, string(v))
	if err != nil {
		return nil, fail(err, "Could not resolve to a User with the login of '"+string(v)+"'.")
	}
	all, err := rr.r.reader.Emails(ctx, a)
	if err != nil {
		return nil, fmt.Errorf("viewer's addresses: %w", err)
	}
	return append(all, orgproj.Email{Email: orgproj.Noreply(a.Actor), Verified: true}), nil
}

// ViewerPossibleCommitEmails are the addresses the viewer may commit with:
// their verified addresses, primary first, then the noreply address
// (believed: GitHub offers these in the web editor), and null for a bot.
func (rr repositoryResolver) ViewerPossibleCommitEmails(ctx context.Context, _ *model.Repository) ([]string, error) {
	all, err := rr.viewerEmails(ctx)
	if err != nil || all == nil {
		return nil, err
	}
	out := []string{}
	for _, e := range all {
		if e.Verified {
			out = append(out, e.Email)
		}
	}
	return out, nil
}

// ViewerDefaultCommitEmail is the address a web commit by the viewer uses:
// the primary address, or the noreply one if they keep their address
// private or have none (believed, from GitHub's docs on commit email
// privacy; the last address used in the web editor, which the description
// names, is the twin's same choice, as nothing commits from the web), and
// null for a bot.
func (rr repositoryResolver) ViewerDefaultCommitEmail(ctx context.Context, _ *model.Repository) (*string, error) {
	all, err := rr.viewerEmails(ctx)
	if err != nil || all == nil {
		return nil, err
	}
	for _, e := range all {
		if e.Primary && e.Verified && (e.Visibility == nil || *e.Visibility != string(orgdomain.EmailPrivate)) {
			return &e.Email, nil
		}
	}
	return &all[len(all)-1].Email, nil // the noreply address, always last
}

// ViewerDefaultMergeMethod is how the viewer last merged one of the
// repository's pull requests, while the repository still allows it, and
// otherwise its first allowed method of merge, squash and rebase (believed:
// GitHub's merge box lists them in that order).
func (rr repositoryResolver) ViewerDefaultMergeMethod(ctx context.Context, obj *model.Repository) (model.PullRequestMergeMethod, error) {
	allowed := map[model.PullRequestMergeMethod]bool{
		model.PullRequestMergeMethodMerge: obj.MergeCommitAllowed, model.PullRequestMergeMethodSquash: obj.SquashMergeAllowed,
		model.PullRequestMergeMethodRebase: obj.RebaseMergeAllowed,
	}
	last, ok, err := rr.r.pulls.LastMergeMethod(ctx, viewerOf(ctx), obj.NameWithOwner)
	if err != nil {
		return "", fail(err, rr.notFound(obj))
	}
	if m := model.PullRequestMergeMethod(strings.ToUpper(last)); ok && allowed[m] {
		return m, nil
	}
	for _, m := range []model.PullRequestMergeMethod{model.PullRequestMergeMethodMerge, model.PullRequestMergeMethodSquash, model.PullRequestMergeMethodRebase} {
		if allowed[m] {
			return m, nil
		}
	}
	return "", fmt.Errorf("%w: %s allows no merge method", ErrUnexpected, obj.NameWithOwner)
}
