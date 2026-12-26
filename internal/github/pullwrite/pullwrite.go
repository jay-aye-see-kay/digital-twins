// Package pullwrite is what REST's and GraphQL's pull request writes share
// (milestone 4, docs/rest-pull-requests.md#writes,
// docs/graphql-pull-requests.md#lifecycle-and-review-requests): finding the
// fork a cross-repository head is in, and the cases of a review rerequest
// the twin refuses before appending. As reviewwrite, it only names the cases
// the domain can't hold, or that no capture shows GitHub answer, so both
// APIs refuse the same cases with the same words; each answers a
// reviewwrite.Unsupported its own way (REST a named 501, GraphQL
// NOT_IMPLEMENTED).
//
// A merge, an update and a review are shared whole: Merge, Update and Review are the
// commands every way of making them calls (docs/event-log.md#commands). An App's grants and reach are each API's to
// check before them (docs/app-writers.md#merges).
package pullwrite

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/reviewwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// pageSize is how many forks a page of the fork walk reads.
const pageSize = 100

// HeadFork is owner's repository in base's fork network that the viewer can
// see: the head repository of "owner:branch" (captured: forks 017, admin's
// fork). None is unrecorded (GitHub's answer isn't captured), and more than
// one isn't modelled (GitHub answers which it picks nowhere captured).
func HeadFork(ctx context.Context, reader *orgproj.Reader, v orgproj.Viewer, base orgproj.Repo, owner string) (string, *reviewwrite.Unsupported, error) {
	root := base
	for root.Fork && root.ParentID != nil {
		up, err := reader.RepoByID(ctx, v, *root.ParentID)
		if errors.Is(err, orgproj.ErrNotFound) {
			break
		}
		if err != nil {
			return "", nil, fmt.Errorf("fork network: %w", err)
		}
		root = up
	}
	var found []string
	queue := []orgproj.Repo{root}
	for len(queue) > 0 {
		at := queue[0]
		queue = queue[1:]
		if orgdomain.Fold(at.Owner.Login) == orgdomain.Fold(owner) {
			found = append(found, at.FullName())
		}
		forks, err := allForks(ctx, reader, v, at.FullName())
		if err != nil {
			return "", nil, err
		}
		queue = append(queue, forks...)
	}
	switch len(found) {
	case 1:
		return found[0], nil, nil
	case 0:
		return "", &reviewwrite.Unsupported{What: "a head whose owner " + owner + " has no fork in the network", Unrecorded: true}, nil
	}
	return "", &reviewwrite.Unsupported{What: "a head whose owner " + owner + " has more than one fork in the network"}, nil
}

// allForks is every direct fork of the repository the viewer can see.
func allForks(ctx context.Context, reader *orgproj.Reader, v orgproj.Viewer, fullName string) ([]orgproj.Repo, error) {
	var out []orgproj.Repo
	q := orgproj.RepoQuery{Sort: orgproj.SortCreated, Page: projection.PageArgs{Size: pageSize}}
	for {
		page, err := reader.Forks(ctx, v, fullName, q)
		if err != nil {
			return nil, fmt.Errorf("forks of %s: %w", fullName, err)
		}
		out = append(out, page.Items...)
		if !page.HasNext || page.EndCursor == "" {
			return out, nil
		}
		q.Page.After = page.EndCursor
	}
}

// Rerequest is what a review rerequest of the user login refuses before
// appending (GraphQL's rerequestReviews, REST's pulls/rerequest-reviewers):
// a rerequest asks again someone who has reviewed, so it is the domain's
// pr_review_requested of a user whose request their review ended (believed:
// GitHub's docs describe it as asking for a fresh review; the timeline shows
// a review request either way). A user who hasn't submitted a review of the
// pull request, and one already asked, have answers no capture shows.
func Rerequest(login string, reviewed, asked bool) *reviewwrite.Unsupported {
	switch {
	case asked:
		return &reviewwrite.Unsupported{What: "rerequesting a review of " + login + ", who is already asked", Unrecorded: true}
	case !reviewed:
		return &reviewwrite.Unsupported{What: "rerequesting a review of " + login + ", who hasn't reviewed the pull request", Unrecorded: true}
	}
	return nil
}

// RerequestTeam is Rerequest for the team with the slug: reviewed says a review
// was made on its behalf (prproj.Reader.TeamReviewed), which ended its request.
func RerequestTeam(slug string, reviewed, asked bool) *reviewwrite.Unsupported {
	return Rerequest("the team "+slug, reviewed, asked)
}

// AppPushesHead reports whether an App's installation token (g, nil for a
// person's, which passes) may push to the branch p's head is in, as updating it
// needs besides pull_requests:write: contents:write, on the head's repository
// ("If making a request on behalf of a GitHub App you must also have
// permissions to write the contents of the head repository", GitHub's
// description of pulls/update-branch). A fork the token doesn't reach, can't
// see, or that was deleted, is no grant (inferred): so every fork, as a token is
// for one account's repositories and a fork is in another's.
func AppPushesHead(ctx context.Context, reader *orgproj.Reader, g *orgproj.Grant, p prproj.Pull) (bool, error) {
	if g == nil {
		return true, nil
	}
	if orgdomain.LevelRank(g.Permissions["contents"]) < orgdomain.LevelRank("write") || p.HeadRepository == nil {
		return false, nil
	}
	covers, err := reader.GrantCovers(ctx, g, *p.HeadRepository)
	if err != nil {
		return false, fmt.Errorf("the head's repository: %w", err)
	}
	return covers, nil
}

// UpdateBranch names each update of p's head branch (REST's
// pulls/update-branch, GraphQL's updatePullRequestBranch) refused before
// appending: a caller without write and a pull request that isn't open
// (unrecorded), and a head in a fork (the domain merges within one
// repository).
func UpdateBranch(p prproj.Pull) *reviewwrite.Unsupported {
	switch {
	case !p.Repository.Permission.AtLeast(orgdomain.Write):
		return &reviewwrite.Unsupported{What: "updating a pull request's branch without write", Unrecorded: true}
	case p.State != prdomain.Open:
		return &reviewwrite.Unsupported{What: "updating the branch of a pull request that isn't open", Unrecorded: true}
	case p.IsCrossRepository:
		return &reviewwrite.Unsupported{What: "updating a head branch in a fork"}
	}
	return nil
}

// UpdateBranchMerge is the domain's branches_merged an update of p's head
// branch appends: the base's tip merged into the head, with git's message
// "Merge branch '<base>' into <head>" (believed).
func UpdateBranchMerge(p prproj.Pull) prdomain.BranchesMerged {
	return prdomain.BranchesMerged{
		Repo: p.Repository.FullName(), Base: p.HeadBranch, Head: p.BaseBranch,
		CommitMessage: "Merge branch '" + p.BaseBranch + "' into " + p.HeadBranch,
	}
}

// BaseChange is the case of a change of p's base branch to base that the
// twin refuses before appending (card 132), or nil if the domain decides it.
// All unrecorded: GitHub's docs say only that the base can be changed to
// another branch of the repository ("Changing the base branch of a pull
// request"), and no capture shows a refusal. A pull request that isn't open
// (GitHub's web UI offers no base change once it is closed), a base in
// another repository ("owner:branch", which REST's base and GraphQL's
// baseRefName don't take: they name a branch of the base repository), the head
// branch itself, and, by someone without write, a pull request with auto-merge
// enabled.
func BaseChange(p prproj.Pull, base string) *reviewwrite.Unsupported {
	switch {
	case p.State != prdomain.Open:
		return &reviewwrite.Unsupported{What: "a change of base branch of a " + string(p.State) + " pull request", Unrecorded: true}
	case strings.Contains(base, ":"):
		return &reviewwrite.Unsupported{What: "a base branch in another repository", Unrecorded: true}
	case base == p.HeadBranch && !p.IsCrossRepository:
		return &reviewwrite.Unsupported{What: "a base branch that is the head branch", Unrecorded: true}
	case p.AutoMerge != nil && !p.Repository.Permission.AtLeast(orgdomain.Write):
		// GitHub's docs say it disables auto-merge, for a reason not known.
		return &reviewwrite.Unsupported{What: "a change of base branch, by someone without write, of a pull request with auto-merge enabled"}
	}
	return nil
}

// Words for the domain's refusals of a base change, which both APIs answer
// as unrecorded (REST a named 501, GraphQL NOT_IMPLEMENTED), and the one
// case the twin doesn't model (prdomain.ErrBaseChangeUnmodelled).
const (
	BaseMissing    = "a base branch that isn't there"
	BaseInvalid    = "a base branch it refuses (a bad name, or one that has every commit of the head)"
	BaseDuplicate  = "a base an open pull request from the same head already has"
	BaseNotAllowed = "a change of base branch by someone who may not edit the pull request"
	BaseUnmodelled = "a change of base branch of a pull request with an approval a stale-approval rule might dismiss"
)
