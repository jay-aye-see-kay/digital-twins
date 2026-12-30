package prdomain

import (
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// Event types for a pull request's own life.
const (
	TypePROpened               eventlog.Type = "pr_opened"
	TypePREdited               eventlog.Type = "pr_edited"
	TypePRClosed               eventlog.Type = "pr_closed"
	TypePRReopened             eventlog.Type = "pr_reopened"
	TypePRMerged               eventlog.Type = "pr_merged"
	TypePRReadyForReview       eventlog.Type = "pr_ready_for_review"
	TypePRConvertedToDraft     eventlog.Type = "pr_converted_to_draft"
	TypePRReviewRequested      eventlog.Type = "pr_review_requested"
	TypePRReviewRequestRemoved eventlog.Type = "pr_review_request_removed"
	TypeHeadRefDeleted         eventlog.Type = "head_ref_deleted"
)

func prPayloads() []eventlog.Payload {
	return []eventlog.Payload{
		PROpened{}, PREdited{}, PRClosed{}, PRReopened{}, PRMerged{}, PRReadyForReview{}, PRConvertedToDraft{}, PRReviewRequested{},
		PRReviewRequestRemoved{}, HeadRefDeleted{},
	}
}

// PROpened is someone opening a pull request from a branch into another. The
// head is a branch of the repository itself, or of HeadRepo: a fork in the
// same fork network (REST's head "owner:branch"; captured 2026-12-02, forks).
// It needs read on the repository and, for a head in the repository itself,
// write; for a head in a fork, read on the fork (believed:
// docs/domain-pull-requests.md, GitHub's docs on pull requests from forks).
// The head must have commits the base doesn't, as GitHub refuses a pull
// request with "No commits between" the branches, and no open pull request
// may already join the two. The number is the repository's next.
//
// MaintainerCanModify lets the base's maintainers push to a fork's head
// branch (REST's maintainer_can_modify). It is only for a head in a fork that
// a user owns (believed, from GitHub's docs: not an organisation's fork, nor
// a head in the repository itself, which maintainers can push to anyway).
type PROpened struct {
	Repo                string `json:"repo"`
	Title               string `json:"title"`
	Body                string `json:"body,omitempty"`
	Base                string `json:"base"`
	Head                string `json:"head"`
	HeadRepo            string `json:"head_repo,omitempty"`
	Draft               bool   `json:"draft,omitempty"`
	MaintainerCanModify bool   `json:"maintainer_can_modify,omitempty"`
}

// EventType implements eventlog.Payload.
func (PROpened) EventType() eventlog.Type { return TypePROpened }

// Cross reports whether the head is in another repository than the base: a
// fork. A HeadRepo naming the repository itself is the same as none.
func (p PROpened) Cross() bool { return p.HeadRepo != "" && fold(p.HeadRepo) != fold(p.Repo) }

// Valid refuses what no pull request is, whatever branches there are.
func (p PROpened) Valid() error {
	if p.Title == "" {
		return fmt.Errorf("%w: a pull request needs a title", eventlog.ErrInvalid)
	}
	if err := validBranch(p.Base); err != nil {
		return err
	}
	if err := validBranch(p.Head); err != nil {
		return err
	}
	if err := errors.Join(QueueBranchRefused(p.Base), QueueBranchRefused(p.Head)); err != nil {
		return err
	}
	if p.Base == p.Head && !p.Cross() {
		return fmt.Errorf("%w: the head and the base are both %q", eventlog.ErrInvalid, p.Base)
	}
	return nil
}

func (p PROpened) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	pr := &pull{
		issue: newIssue(rs.nextNumber, ev.Actor, p.Title, p.Body), draft: p.Draft, base: p.Base, head: p.Head,
		requested: map[string]bool{}, requestedTeams: map[int64]bool{}, reviews: map[int64]*review{}, reviewCmts: map[int64]*reviewComment{},
		threads: map[int64]*thread{}, ownerAsked: map[ownerKey]bool{}, withdrawn: map[ownerKey]bool{}, asOwner: map[ownerKey]bool{},
	}
	pr.pull = pr
	if p.Cross() {
		info, _ := d.org.Repo(p.HeadRepo)
		pr.headRepo, pr.headRepoID, pr.maintainerCanModify = info.FullName, info.ID, p.MaintainerCanModify
		pr.headOwner, _, _ = orgdomain.SplitRepo(info.FullName)
		d.fetchHead(rs, pr)
	}
	rs.issues[rs.nextNumber] = pr.issue
	rs.prs[rs.nextNumber] = pr
	rs.nextNumber++
	if head, _, ok := d.span(rs, pr); ok {
		owners, _ := d.openingOwners(ev, rs, d.git(rs), p, head) // Check passed, so they are known
		pr.ask(owners)
	}
}

// PREdited is the author, or someone with write, changing a pull request's
// title, body or base branch. Only set fields change.
type PREdited struct {
	Repo   string  `json:"repo"`
	Number int     `json:"number"`
	Title  *string `json:"title,omitempty"`
	Body   *string `json:"body,omitempty"`
	Base   *string `json:"base,omitempty"`
}

// EventType implements eventlog.Payload.
func (PREdited) EventType() eventlog.Type { return TypePREdited }

// ErrBaseChangeUnmodelled is a change of base branch whose effects the twin
// doesn't model: an open pull request's approval under a base branch rule
// that dismisses stale approvals, the old base's or the new one's.
var ErrBaseChangeUnmodelled = errors.New("base change not modelled")

func (p PREdited) apply(d *Domain, _ eventlog.Event) {
	pr := d.state(p.Repo).prs[p.Number]
	if p.Title != nil {
		pr.title = *p.Title
	}
	if p.Body != nil {
		pr.body = *p.Body
	}
	if p.Base != nil {
		pr.base = *p.Base
		// A closed pull request keeps the commits it was closed with.
	}
}

// PRClosed is the author, or someone with write, closing a pull request
// without merging it. The pull request is frozen at the commits it spans.
type PRClosed struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// EventType implements eventlog.Payload.
func (PRClosed) EventType() eventlog.Type { return TypePRClosed }

func (p PRClosed) apply(d *Domain, _ eventlog.Event) {
	rs := d.state(p.Repo)
	pr := rs.prs[p.Number]
	d.freeze(rs, pr)
	pr.state = Closed
}

// PRReopened is the author, or someone with write, reopening a closed pull
// request. A merged one can't be reopened, nor one whose head branch is gone
// (believed: GitHub's rules, from its UI), its fork included, nor one that
// duplicates an open pull request. A head in a fork is fetched again.
type PRReopened struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// EventType implements eventlog.Payload.
func (PRReopened) EventType() eventlog.Type { return TypePRReopened }

func (p PRReopened) apply(d *Domain, _ eventlog.Event) {
	rs := d.state(p.Repo)
	pr := rs.prs[p.Number]
	pr.state = Open
	pr.frozenHead, pr.frozenMergeBase = "", ""
	if pr.cross() {
		d.fetchHead(rs, pr)
	}
}
