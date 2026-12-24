package graphql

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The rest of Query, Organization and User (card 083,
// docs/graphql-organisation.md "Accounts"). None of it was captured: each
// rule is believed from the schema's descriptions and GitHub's docs.
//
// Sponsors and pins are documented constants: no event makes a sponsors
// listing, a sponsorship or a pin, so an account has none, whoever asks.
// REST's TestConstantsNameTheirLimit guards the event list (constants.go's
// accountSafe), so whoever adds such a cause makes these read the
// projection.

// ---- Query ----

// queryID is Query.id: GitHub's legacy node ID of the query root,
// base64("05:Query") (believed: the one value every query root has).
const queryID = "MDU6UXVlcnk="

func (queryResolver) ID(context.Context) (string, error) { return queryID, nil }

// Relay is the query root again ("Workaround for re-exposing the root query
// object"). gqlgen answers it itself, without calling this; it is here so
// the field has one answer whichever way it is reached.
func (queryResolver) Relay(context.Context) (*model.Query, error) { return &model.Query{}, nil }

// Resource is what a GitHub URL names: a user or organisation
// (/login), a repository (/owner/name) or a pull request
// (/owner/name/pull/n), as the viewer may see it (captured for an
// organisation's URL, org-users 1215 to 1257; believed for the rest). A URL on
// another host, or naming something that isn't there or the viewer can't
// see, is null without an error (believed, as repositoryOwner's missing
// login). Any other path on GitHub (issues, commits, an App, the site's own
// pages, a team, which isn't a UniformResourceLocatable) is "not
// implemented": the twin doesn't know what GitHub resolves them to.
func (q queryResolver) Resource(ctx context.Context, raw string) (model.UniformResourceLocatable, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, notImplementedArg("Query.resource(url) of a URL that doesn't parse")
	}
	if u.Host != "" && !strings.EqualFold(u.Host, "github.com") && !strings.EqualFold(u.Host, "www.github.com") {
		return nil, nil //nolint:nilnil // not GitHub's: no resource
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	switch {
	case len(parts) == 1 && parts[0] != "":
		return q.ownerResource(ctx, parts[0])
	case len(parts) == 2 && !strings.EqualFold(parts[0], "orgs") && !strings.EqualFold(parts[0], "apps"):
		return nullIfMissing(q.Repository(ctx, nil, parts[1], parts[0]))
	case len(parts) == 4 && parts[2] == "pull":
		if n, err := strconv.Atoi(parts[3]); err == nil && n > 0 {
			return q.pullResource(ctx, parts[0], parts[1], n)
		}
		return nil, nil //nolint:nilnil // not a pull request number: no resource
	}
	return nil, notImplementedArg("Query.resource(url) of a URL that names no user, organisation, repository or pull request")
}

// nullIfMissing is a lookup's answer as a resource: null for one that isn't
// found.
func nullIfMissing[T model.UniformResourceLocatable](v T, err error) (model.UniformResourceLocatable, error) {
	if errors.Is(err, ErrNotFound) {
		return nil, nil //nolint:nilnil // nothing there the viewer can see: null
	}
	if err != nil {
		return nil, err
	}
	return v, nil
}

func (q queryResolver) ownerResource(ctx context.Context, login string) (model.UniformResourceLocatable, error) {
	a, err := orWebFlow(login)(q.r.reader.Owner(ctx, login))
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, nil //nolint:nilnil // no such account: null
	}
	if err != nil {
		return nil, fail(err, "Could not resolve to a RepositoryOwner with the login of '"+login+"'.")
	}
	o, err := q.r.owner(ctx, a)
	if err != nil {
		return nil, err
	}
	switch v := o.(type) {
	case *model.User:
		return v, nil
	case *model.Organization:
		return v, nil
	}
	return nil, fmt.Errorf("%w: owner %T", ErrUnexpected, o)
}

func (q queryResolver) pullResource(ctx context.Context, owner, name string, number int) (model.UniformResourceLocatable, error) {
	v := viewerOf(ctx)
	p, err := q.r.pulls.Pull(ctx, v, owner+"/"+name, number)
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, nil //nolint:nilnil // no such pull request the viewer may see: null
	}
	if err != nil {
		return nil, fail(err, fmt.Sprintf(missingPull, number))
	}
	return pullModel(p, v)
}

// ---- Pins ----

// pinLimit is how many items a profile may pin: GitHub's six ("You can pin
// up to six", GitHub's docs). pinnedItemsRemaining is all of them, as
// nothing pins one.
const pinLimit = 6

func pinnedItemsRemaining(orgproj.Account) int { return pinLimit }

// pinnable says whether a profile can pin items of the type (nil for any):
// a profile pins repositories and gists alone (GitHub's docs), and the twin
// has no gist, so it is whether repos counts any. Believed: which
// repositories may be pinned is GitHub's docs' "public repositories you own
// or have contributed to".
func pinnable(typ *model.PinnableItemType, repos func() (int, error)) (bool, error) {
	if typ != nil && *typ != model.PinnableItemTypeRepository {
		return false, nil
	}
	n, err := repos()
	return n > 0, err
}

// publicOnly is a count of a listing's public repositories.
func publicOnly() orgproj.RepoQuery {
	return orgproj.RepoQuery{Sort: orgproj.SortID, Filter: orgproj.RepoFilter{Visibility: orgdomain.Public}}
}

// AnyPinnableItems is whether the organisation owns a public repository.
func (o organizationResolver) AnyPinnableItems(ctx context.Context, obj *model.Organization, typ *model.PinnableItemType) (bool, error) {
	return pinnable(typ, func() (int, error) {
		page, err := o.r.reader.OwnerRepos(ctx, viewerOf(ctx), obj.Login, publicOnly())
		if err != nil {
			return 0, fail(err, "Could not resolve to an Organization with the login of '"+obj.Login+"'.")
		}
		return page.Total, nil
	})
}

// AnyPinnableItems is whether the user has a public repository of their own
// or among those they contributed to (contributedTo's rule).
func (u userResolver) AnyPinnableItems(ctx context.Context, obj *model.User, typ *model.PinnableItemType) (bool, error) {
	return pinnable(typ, func() (int, error) {
		page, err := u.r.reader.UserRepos(ctx, viewerOf(ctx), obj.Login, contributedTo(true), publicOnly())
		if err != nil {
			return 0, fail(err, "Could not resolve to a User with the login of '"+obj.Login+"'.")
		}
		return page.Total, nil
	})
}

// ViewerCanChangePinnedItems is whether the viewer may change the user's pins:
// the user alone, never an App's bot (believed: "Can the viewer pin
// repositories and gists to the profile?"; only you edit your profile).
func (userResolver) ViewerCanChangePinnedItems(ctx context.Context, obj *model.User) (bool, error) {
	v := viewerOf(ctx)
	return v != "" && !isBot(v) && strings.EqualFold(string(v), obj.Login), nil
}

// viewerCanChangeOrgPins: an organisation's owners pin its repositories
// (believed, GitHub's docs: "organization owners can pin"), and no one
// else; an App's bot is no owner.
func viewerCanChangeOrgPins(o orgproj.Org) bool { return o.ViewerIsOwner }

// ---- Sponsors ----

// No account has a sponsors listing or a sponsorship, so: no listing,
// nobody sponsors anybody, and nobody can sponsor an account without a
// listing (believed: GitHub's "Sponsor" button needs one); the payouts and
// income are 0 cents.

func hasSponsorsListing(orgproj.Account) bool { return false }

func isSponsoring(orgproj.Account) bool { return false }

func viewerCanSponsor(orgproj.Account) bool { return false }

func sponsorsCents(orgproj.Account) int { return 0 }

// sponsoredBy is isSponsoredBy(accountLogin): false for any account, and
// "not implemented" for a login that isn't one (GitHub's answer for it
// isn't known).
func (r *Resolver) sponsoredBy(ctx context.Context, coord, login string) (bool, error) {
	if _, err := r.reader.Owner(ctx, login); err != nil {
		if errors.Is(err, orgproj.ErrNotFound) {
			return false, notImplementedArg(coord + "(accountLogin) of a login that isn't a user or organisation")
		}
		return false, fmt.Errorf("twin: %w", err)
	}
	return false, nil
}

func (o organizationResolver) IsSponsoredBy(ctx context.Context, _ *model.Organization, accountLogin string) (bool, error) {
	return o.r.sponsoredBy(ctx, "Organization.isSponsoredBy", accountLogin)
}

func (u userResolver) IsSponsoredBy(ctx context.Context, _ *model.User, accountLogin string) (bool, error) {
	return u.r.sponsoredBy(ctx, "User.isSponsoredBy", accountLogin)
}

// spentOnSponsorships is totalSponsorshipAmountAsSponsorInCents: 0, as no
// one sponsors, to those who may see it, and null to everyone else ("Only
// returns a value when viewed by the user themselves or by a user who can
// manage sponsorships for the requested organization"). Whatever since,
// until and sponsorableLogins say, there is nothing to add up.
func spentOnSponsorships(sees bool) *int {
	if !sees {
		return nil
	}
	return new(0)
}

// TotalSponsorshipAmountAsSponsorInCents: the organisation's owners manage
// its sponsorships (believed; billing managers too on GitHub, which the
// twin doesn't model).
func (o organizationResolver) TotalSponsorshipAmountAsSponsorInCents(ctx context.Context, obj *model.Organization, _ *string, _ []string, _ *string) (*int, error) {
	org, err := o.r.reader.Org(ctx, viewerOf(ctx), obj.Login)
	if err != nil {
		return nil, fail(err, "Could not resolve to an Organization with the login of '"+obj.Login+"'.")
	}
	return spentOnSponsorships(org.ViewerIsOwner), nil
}

func (u userResolver) TotalSponsorshipAmountAsSponsorInCents(ctx context.Context, obj *model.User, _ *string, _ []string, _ *string) (*int, error) {
	v := viewerOf(ctx)
	return spentOnSponsorships(v != "" && !isBot(v) && strings.EqualFold(string(v), obj.Login)), nil
}

// ---- Contributions ----

// contributedTo is the believed rule for the repositories a user has
// contributed to, until the twin counts contributions (commits, issues,
// pull requests and reviews: milestones 2 to 4): the repositories they were
// given a direct grant on, and with own their own, as User.repositories'
// owner and collaborator affiliations find them, among those the viewer can
// see.
func contributedTo(own bool) orgproj.UserRepoRelation {
	rel := orgproj.UserRepoRelation{OwnerAffiliations: []orgproj.Affiliation{orgproj.AffiliationCollaborator}}
	if own {
		rel.OwnerAffiliations = append(rel.OwnerAffiliations, orgproj.AffiliationOwner)
	}
	return rel
}

func (u userResolver) contributions(ctx context.Context, obj *model.User, own bool, q orgproj.RepoQuery) (*model.RepositoryConnection, error) {
	v := viewerOf(ctx)
	page, err := u.r.reader.UserRepos(ctx, v, obj.Login, contributedTo(own), q)
	if err != nil {
		return nil, cursorError(fail(err, "Could not resolve to a User with the login of '"+obj.Login+"'."), q.Page)
	}
	return repoConnection(page, v)
}

// RepositoriesContributedTo is contributedTo's repositories, the user's own
// only with includeUserRepositories (GitHub leaves them out by default). The
// rule stands in for every kind of contribution at once, so contributionTypes
// is "not implemented".
func (u userResolver) RepositoriesContributedTo(ctx context.Context, obj *model.User, after, before *string, contributionTypes []*model.RepositoryContributionType, first *int, hasIssues, includeUserRepositories, isLocked *bool, last *int, orderBy *model.RepositoryOrder, privacy *model.RepositoryPrivacy) (*model.RepositoryConnection, error) {
	const coord = "User.repositoriesContributedTo"
	if contributionTypes != nil {
		return nil, notImplementedArg(coord + "(contributionTypes)")
	}
	q, err := repoQuery(ctx, coord, connArgs{first: first, last: last, after: after, before: before, field: "repositoriesContributedTo", named: true},
		repoArgs{hasIssues: hasIssues, isLocked: isLocked, orderBy: orderBy, privacy: privacy})
	if err != nil {
		return nil, err
	}
	return u.contributions(ctx, obj, includeUserRepositories != nil && *includeUserRepositories, q)
}

// TopRepositories is contributedTo's repositories with the user's own ("plus
// repositories the user has created"), in orderBy's order: the twin ranks no
// contributions. The rule has no dates, so since is "not implemented".
func (u userResolver) TopRepositories(ctx context.Context, obj *model.User, after, before *string, first, last *int, orderBy model.RepositoryOrder, since *string) (*model.RepositoryConnection, error) {
	const coord = "User.topRepositories"
	if since != nil {
		return nil, notImplementedArg(coord + "(since)")
	}
	q, err := repoQuery(ctx, coord, connArgs{first: first, last: last, after: after, before: before, field: "topRepositories", named: true},
		repoArgs{orderBy: &orderBy})
	if err != nil {
		return nil, err
	}
	return u.contributions(ctx, obj, true, q)
}
