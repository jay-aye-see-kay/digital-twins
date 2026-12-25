package orgproj

import (
	"context"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Sort is a repository listing's order, as REST's sort and GraphQL's
// RepositoryOrderField (docs/domain.md "Ordering").
type Sort string

// Sorts. Each is a sort key followed by the ID tie-break (believed: ties
// break by ID in the sort's direction, so same-second repositories keep
// creation order; every cursor of an order holds the ID after its key, which
// is the evidence: docs/domain.md).
//
// SortID is the order GraphQL gives with no orderBy: by database ID, which is
// creation order, and its cursors hold the ID alone (observed 2026-11-29).
// SortName (GraphQL NAME) orders by the repository's lowercase name and
// SortFullName (REST full_name) by "owner/name". Within one owner they agree;
// across owners (a user's repositories, which can be owned by organisations)
// they differ.
const (
	SortID       Sort = "id"
	SortCreated  Sort = "created"
	SortUpdated  Sort = "updated"
	SortPushed   Sort = "pushed"
	SortName     Sort = "name"
	SortFullName Sort = "full_name"
	// SortStars (GraphQL STARGAZERS) is by the count of stars, every one, as
	// stargazerCount is (StarCounts).
	SortStars Sort = "stars"
)

// sortKey is each sort's key expression, whether its cursor keys are
// timestamps, and false for an unknown sort. believed: a repository never
// pushed sorts as the empty string, before any push, and its pushed cursor key
// is empty (GitHub's null ordering and key were not observed: every test-org
// repository has been pushed). believed: NAME compares lower(name), which
// SQLite folds for ASCII only, so a non-ASCII name's order is unverified (GitHub
// logins and repository names are ASCII). The empty expression is the default
// order, by ID alone.
func sortKey(s Sort) (expr string, timestamp, ok bool) {
	switch s {
	case SortID:
		return "", false, true
	case SortCreated:
		return "r.created_at", true, true
	case SortUpdated:
		return repoUpdatedAt, true, true
	case SortPushed:
		return "COALESCE(" + repoPushedAt + ", '')", true, true
	case SortName:
		return "lower(r.name)", false, true
	case SortFullName:
		return "r.full_name_key", false, true
	case SortStars:
		return projection.CountKeySQL(`(SELECT count(*) FROM stars s WHERE s.repo_id = r.id)`), false, true
	}
	return "", false, false
}

// timeKey says whether a cursor key is a stored timestamp. A never-pushed
// repository's pushed key is empty, so the pushed sort also accepts that.
func timeKey(allowEmpty bool) func(string) bool {
	return func(k string) bool {
		if k == "" && allowEmpty {
			return true
		}
		_, err := projection.ParseTime(k)
		return err == nil
	}
}

// RepoFilter narrows a repository listing, as GraphQL's repositories
// arguments (and REST's type) do. The zero value keeps everything the viewer
// can see.
type RepoFilter struct {
	// Visibility keeps repositories of this visibility; empty keeps all.
	Visibility orgdomain.Visibility
	// IsFork, IsArchived and HasIssues keep repositories that are, or aren't;
	// nil keeps both.
	IsFork, IsArchived, HasIssues *bool
	// Related keeps only repositories the viewer owns, has a direct grant on
	// or reaches as an active member of the owning organisation, not those
	// they merely read because they are public (REST's type=member, observed
	// 2026-11-29: a member gets every repository of the organisation, public
	// ones included, and a non-member none).
	Related bool
	// Installed keeps only repositories an installation of the viewer's App
	// covers: all of an organisation's, or the ones selected. The viewer is
	// the App's bot. Public repositories are readable by every bot, so
	// reading one is not being installed on it.
	Installed bool
	// Installation, with Installed, keeps only that installation's
	// repositories (an installation token's), and Only, if not nil, only the
	// repositories with these IDs (a token narrowed to them, card 081).
	Installation int64
	Only         []int64
}

// RepoQuery is one page of a repository listing: an order, a filter and a
// window.
type RepoQuery struct {
	Sort Sort
	// Descending reverses the order (REST's direction, GraphQL's direction).
	Descending bool
	Filter     RepoFilter
	Page       projection.PageArgs
}

// Affiliation is how an account relates to a repository, as GraphQL's
// RepositoryAffiliation.
type Affiliation string

// Affiliations. An owner owns the repository, a collaborator has a direct
// grant on one it doesn't own, and an organisation member is a member of the
// organisation that owns it.
const (
	AffiliationOwner              Affiliation = "owner"
	AffiliationCollaborator       Affiliation = "collaborator"
	AffiliationOrganizationMember Affiliation = "organization_member"
)

// UserRepoRelation is the two affiliation filters of a user's repositories
// (GraphQL's ownerAffiliations and affiliations). Observed 2026-11-29 against
// the test org, from a handful of cases, so believed in general:
//
//   - OwnerAffiliations is how the listed user relates to each repository. It
//     defaults to owner and collaborator. A user is a collaborator on
//     repositories with a direct grant, so an organisation's repositories
//     appear in its members' lists; a member's base permission is no grant. A
//     user's organisation membership counts only where the viewer may see
//     it (public, or the viewer belongs to the organisation, or is the user).
//   - ViewerAffiliations is how the viewer relates to each repository. When
//     none is given the viewer sees public repositories and those they own or
//     have a direct grant on, not the private repositories they reach only
//     through an organisation (an owner of the organisation included). When
//     some are given, only repositories the viewer is so related to appear,
//     public or not.
type UserRepoRelation struct {
	OwnerAffiliations  []Affiliation
	ViewerAffiliations []Affiliation
}

// OwnerRepos lists the repositories an account (organisation or user) owns
// that the viewer can see, in keyset order: (sort key, ID) inside the window
// the cursors bound. A repository created or changed while the consumer pages
// moves in and out of the pages not yet read, as on GitHub.
func (r *Reader) OwnerRepos(ctx context.Context, v Viewer, owner string, q RepoQuery) (projection.Paged[Repo], error) {
	return r.listRepos(ctx, v, q, []string{`o.login_key = ?`}, []any{key(owner)})
}

// Forks lists the forks of the repository "owner/name" (its direct forks,
// not theirs) that the viewer can see, as GraphQL's Repository.forks and
// REST's GET /repos/{o}/{r}/forks do. An unknown or hidden repository is
// ErrNotFound.
func (r *Reader) Forks(ctx context.Context, v Viewer, fullName string, q RepoQuery) (projection.Paged[Repo], error) {
	src, err := r.Repo(ctx, v, fullName)
	if err != nil {
		return projection.Paged[Repo]{}, err
	}
	return r.listRepos(ctx, v, q, []string{`r.parent_id = ?`}, []any{src.ID})
}

// UserRepos lists the repositories related to a user, as GraphQL's
// User.repositories does (see UserRepoRelation), among those the viewer can
// see. An unknown user has none.
func (r *Reader) UserRepos(ctx context.Context, v Viewer, user string, rel UserRepoRelation, q RepoQuery) (projection.Paged[Repo], error) {
	// subject and viewer are the two accounts' IDs, a NULL for an unknown one,
	// which no relation matches.
	const (
		subject = `(SELECT id FROM actors WHERE login_key = ? AND kind = 'User')`
		viewer  = `(SELECT id FROM actors WHERE login_key = ? AND kind IN ('User', 'Bot'))`
		direct  = `EXISTS (SELECT 1 FROM collaborations c WHERE c.repo_id = r.id AND c.user_id = %s)`
		member  = `EXISTS (SELECT 1 FROM memberships vm WHERE vm.org_id = r.owner_id AND vm.user_id = ` + viewer + ` AND vm.state = 'active')`
	)
	var (
		ownerConds, viewerConds []string
		args                    []any
	)
	for _, a := range orDefault(rel.OwnerAffiliations, AffiliationOwner, AffiliationCollaborator) {
		switch a {
		case AffiliationOwner:
			ownerConds = append(ownerConds, `r.owner_id = `+subject)
			args = append(args, key(user))
		case AffiliationCollaborator:
			ownerConds = append(ownerConds, `(r.owner_id <> `+subject+` AND `+fmt.Sprintf(direct, subject)+`)`)
			args = append(args, key(user), key(user))
		case AffiliationOrganizationMember:
			ownerConds = append(ownerConds, `EXISTS (SELECT 1 FROM memberships m WHERE m.org_id = r.owner_id AND m.user_id = `+subject+
				` AND m.state = 'active' AND (m.public = 1 OR m.user_id = `+viewer+` OR `+member+`))`)
			args = append(args, key(user), key(string(v)), key(string(v)))
		}
	}
	if len(rel.ViewerAffiliations) == 0 {
		viewerConds = append(viewerConds, `r.visibility = 'public'`, `r.owner_id = `+viewer, fmt.Sprintf(direct, viewer))
		args = append(args, key(string(v)), key(string(v)))
	}
	for _, a := range rel.ViewerAffiliations {
		switch a {
		case AffiliationOwner:
			viewerConds = append(viewerConds, `r.owner_id = `+viewer)
		case AffiliationCollaborator:
			viewerConds = append(viewerConds, fmt.Sprintf(direct, viewer))
		case AffiliationOrganizationMember:
			viewerConds = append(viewerConds, member)
		}
		args = append(args, key(string(v)))
	}
	return r.listRepos(ctx, v, q,
		[]string{strings.Join(ownerConds, ` OR `), strings.Join(viewerConds, ` OR `)}, args)
}

func orDefault[T any](given []T, def ...T) []T {
	if len(given) == 0 {
		return def
	}
	return given
}

// listRepos pages the repositories the viewer can see that meet extra
// conditions, with their arguments.
func (r *Reader) listRepos(ctx context.Context, v Viewer, q RepoQuery, extra []string, extraArgs []any) (projection.Paged[Repo], error) {
	keyExpr, timestamp, ok := sortKey(q.Sort)
	if !ok {
		return projection.Paged[Repo]{}, fmt.Errorf("%w: %q", ErrSort, q.Sort)
	}
	conds := append([]string{repoVisible}, extra...)
	args := append([]any{AccessKey(ctx, v)}, extraArgs...) // the viewer is bound in repoFrom
	f := q.Filter
	if f.Visibility != "" {
		conds, args = append(conds, `r.visibility = ?`), append(args, string(f.Visibility))
	}
	if f.Related {
		const viewer = `(SELECT id FROM actors WHERE login_key = ? AND kind = 'User')`
		conds = append(conds, `(r.owner_id = `+viewer+`
			OR EXISTS (SELECT 1 FROM collaborations c WHERE c.repo_id = r.id AND c.user_id = `+viewer+`)
			OR EXISTS (SELECT 1 FROM memberships vm WHERE vm.org_id = r.owner_id AND vm.user_id = `+viewer+` AND vm.state = 'active'))`)
		args = append(args, key(string(v)), key(string(v)), key(string(v)))
	}
	if f.Installed {
		conds = append(conds, `EXISTS (SELECT 1 FROM installations i JOIN actors b ON b.id = i.app_id AND b.kind = 'Bot'
			WHERE b.login_key = ? AND i.org_id = r.owner_id
				AND (i.selection = 'all' OR EXISTS (SELECT 1 FROM installation_repos ir WHERE ir.installation_id = i.id AND ir.repo_id = r.id))
				AND (? = 0 OR i.id = ?))`)
		args = append(args, key(string(v)), f.Installation, f.Installation)
	}
	if f.Only != nil {
		marks := strings.TrimSuffix(strings.Repeat("?, ", len(f.Only)), ", ")
		if marks == "" {
			conds = append(conds, `0`)
		} else {
			conds = append(conds, `r.id IN (`+marks+`)`)
			for _, id := range f.Only {
				args = append(args, id)
			}
		}
	}
	for _, c := range []struct {
		want *bool
		col  string
	}{{f.IsFork, "r.fork"}, {f.IsArchived, "r.archived"}, {f.HasIssues, "r.has_issues"}} {
		if c.want != nil {
			conds, args = append(conds, c.col+` = ?`), append(args, boolInt(*c.want))
		}
	}
	spec := projection.Spec[Repo]{
		Select: repoColumns, From: strings.TrimSpace(repoFrom), Where: conds, Args: args,
		Key: keyExpr, NumberKey: q.Sort == SortStars, ID: "r.id", Descending: q.Descending, Page: q.Page,
		// GraphQL's totalDiskUsage: the listing's sizes, in KB.
		Sum:  "r.size",
		Scan: scanRepo,
	}
	if timestamp {
		spec.CheckKey = timeKey(q.Sort == SortPushed)
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return projection.Paged[Repo]{}, fmt.Errorf("read repositories: %w", err)
	}
	page, err := projection.Paginate(ctx, db, spec)
	if err != nil {
		return projection.Paged[Repo]{}, fmt.Errorf("list repositories: %w", err)
	}
	return page, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
