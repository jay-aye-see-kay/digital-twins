// Package pullwrite is what REST's and GraphQL's pull request writes share
// (milestone 4, docs/rest-pull-requests.md#writes,
// docs/graphql-pull-requests.md#lifecycle-and-review-requests): finding the
// fork a cross-repository head is in, and the cases of a review rerequest
// the twin refuses before appending. As reviewwrite, it only names the cases
// the domain can't hold, or that no capture shows GitHub answer, so both
// APIs refuse the same cases with the same words; each answers a
// reviewwrite.Unsupported its own way (REST a named 501, GraphQL
// NOT_IMPLEMENTED).
package pullwrite

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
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

// RerequestTeam refuses rerequesting a team's review: whether a member's
// review ends a team's request isn't modelled (as pulls/create-review
// refuses while a team is asked), so there is no team review to ask again.
func RerequestTeam() *reviewwrite.Unsupported {
	return &reviewwrite.Unsupported{What: "rerequesting a team's review (a team's review isn't modelled)"}
}

// Merge names each merge of p the domain refuses and no capture shows
// GitHub's answer to (REST's pulls/merge, GraphQL's mergePullRequest), so
// both refuse it before appending; nil for one the domain decides. A merged
// pull request is the caller's to answer: REST answers an empty merge again
// with the first one's 200 (captured: merge-ok 034).
func Merge(p prproj.Pull) *reviewwrite.Unsupported {
	switch {
	case !p.Repository.Permission.AtLeast(orgdomain.Write):
		return &reviewwrite.Unsupported{What: "merging without write", Unrecorded: true}
	case p.State == prdomain.Merged:
		return &reviewwrite.Unsupported{What: "merging a merged pull request whose merge commit isn't read", Unrecorded: true}
	case p.State != prdomain.Open:
		return &reviewwrite.Unsupported{What: "merging a closed pull request", Unrecorded: true}
	case p.IsDraft:
		return &reviewwrite.Unsupported{What: "merging a draft", Unrecorded: true}
	}
	return nil
}

// MergeDeletion is the deletion a merge of p appends right after its
// pr_merged, in one batch, when the repository deletes head branches on
// merge (delete_branch_on_merge, card 133b): the domain's head_ref_deleted,
// by the merger, or nil when the branch stays. use is what else uses the
// head branch (prproj.Reader.HeadBranchUse). A non-nil Unsupported is a
// merge refused before appending.
//
// The deletion is its own cause, not an effect the projection derives from
// the merge: GitHub's timeline shows it as its own event by an actor
// (head_ref_deleted, the same item the "Delete branch" button leaves), the
// setting is a policy the button and the API follow rather than a rule of
// the merge, and the domain already models what deleting a head branch does
// (prdomain.HeadRefDeleted freezes every pull request from the branch).
// So a seed tells a merge under the setting as two events, and the twin's
// handlers append both.
//
// Believed, from GitHub's docs ("Managing the automatic deletion of
// branches") and not captured: the actor is the merger; a head in a fork,
// the default branch and a branch with a review rule (protected) are not
// deleted, and the merge goes ahead. An open pull request based on the head
// branch is retargeted onto this one's base by the deletion itself, which
// the domain decides (prdomain.HeadRefDeleted, card 133c): a retarget it
// can't make is refused as MergeRetargetUnmodelled. Not implemented, as
// GitHub's answer isn't known: a head branch another open pull request also
// heads (whether GitHub deletes it from under that one, closing it, or keeps
// it).
func MergeDeletion(p prproj.Pull, use prproj.HeadBranchUse) (*prdomain.HeadRefDeleted, *reviewwrite.Unsupported) {
	switch {
	case !p.Repository.Settings.DeleteBranchOnMerge, p.IsCrossRepository, p.HeadDeleted,
		p.HeadBranch == p.Repository.DefaultBranch, use.Protected:
		return nil, nil
	case use.OtherHeads > 0:
		return nil, &reviewwrite.Unsupported{What: MergeDeletesSharedHead, Unrecorded: true}
	}
	return &prdomain.HeadRefDeleted{Repo: p.Repository.FullName(), Number: p.Number}, nil
}

// MergeCauses is what a merge of p appends, in one batch: merge, and the
// head branch's deletion when the repository deletes it on merge
// (MergeDeletion). A non-nil Unsupported refuses the merge before
// appending.
func MergeCauses(ctx context.Context, reader *prproj.Reader, v prproj.Viewer, p prproj.Pull, merge prdomain.PRMerged) ([]eventlog.Payload, *reviewwrite.Unsupported, error) {
	if !p.Repository.Settings.DeleteBranchOnMerge {
		return []eventlog.Payload{merge}, nil, nil
	}
	use, err := reader.HeadBranchUse(ctx, v, p)
	if err != nil {
		return nil, nil, fmt.Errorf("what else uses %s: %w", p.HeadBranch, err)
	}
	del, u := MergeDeletion(p, use)
	switch {
	case u != nil:
		return nil, u, nil
	case del == nil:
		return []eventlog.Payload{merge}, nil, nil
	}
	return []eventlog.Payload{merge, *del}, nil, nil
}

// What a merge that deletes its head branch (MergeDeletion) refuses by name:
// a head branch another open pull request also heads, before appending, and
// the deletion's retarget of an open pull request based on the head branch
// that the domain can't make (prdomain.ErrRefUnmodelled on the
// head_ref_deleted: it has no commits the new base lacks, another open pull
// request from its head is already into the new base, or a stale-approval
// rule might dismiss its approval), GitHub's automatic_base_change_failed,
// whose effects aren't known.
const (
	MergeDeletesSharedHead  = "merging, where head branches are deleted on merge (delete_branch_on_merge), a pull request whose head branch another open pull request also heads"
	MergeRetargetUnmodelled = "merging, where head branches are deleted on merge (delete_branch_on_merge), a pull request whose head branch is the base of an open pull request that can't be retargeted onto its base (GitHub's automatic_base_change_failed)"
)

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
// baseRefName don't take: they name a branch of the base repository), and
// the head branch itself.
func BaseChange(p prproj.Pull, base string) *reviewwrite.Unsupported {
	switch {
	case p.State != prdomain.Open:
		return &reviewwrite.Unsupported{What: "a change of base branch of a " + string(p.State) + " pull request", Unrecorded: true}
	case strings.Contains(base, ":"):
		return &reviewwrite.Unsupported{What: "a base branch in another repository", Unrecorded: true}
	case base == p.HeadBranch && !p.IsCrossRepository:
		return &reviewwrite.Unsupported{What: "a base branch that is the head branch", Unrecorded: true}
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
