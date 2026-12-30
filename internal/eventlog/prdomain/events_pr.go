package prdomain

import (
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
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

func (p PROpened) check(d *Domain, ev eventlog.Event) error {
	need := orgdomain.Write // believed: write, because the head is in the repository
	if p.Cross() {
		need = orgdomain.Read
	}
	a, err := d.repoAccess(ev, p.Repo, need)
	if err != nil {
		return err
	}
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
	g := d.git(a.rs)
	base, ok := g.Tip(p.Base)
	if !ok {
		return fmt.Errorf("%w: base branch %q in %s", eventlog.ErrReference, p.Base, p.Repo)
	}
	headGit, headID := g, int64(0)
	if p.Cross() {
		h, err := d.forkHead(ev, p)
		if err != nil {
			return err
		}
		headGit, headID = d.git(h.rs), h.info.ID
	} else if p.MaintainerCanModify {
		return fmt.Errorf("%w: maintainer_can_modify is for a head in a fork", eventlog.ErrInvalid)
	}
	head, ok := headGit.Tip(p.Head)
	if !ok {
		return fmt.Errorf("%w: head branch %q in %s", eventlog.ErrReference, p.Head, p.headRepo())
	}
	both, err := commitsBetween(g, headGit, p.Base, p.Head, base.SHA, head.SHA)
	if err != nil {
		return err
	}
	if err := a.rs.checkNoOpenPull(p.Base, p.Head, headID, 0); err != nil {
		return err
	}
	_, err = d.openingOwners(ev, a.rs, both, p, head.SHA)
	return err
}

// commitsBetween refuses a pull request whose head has nothing that its base hasn't, to be
// opened or reopened. It gives both histories, as the base has them once it fetches the head.
func commitsBetween(baseGit, headGit *gitmodel.Store, base, head, baseSHA, headSHA string) (*gitmodel.Store, error) {
	both := gitmodel.NewStore()
	both.Fetch(baseGit, baseSHA)
	both.Fetch(headGit, headSHA)
	if mb, _ := both.MergeBase(baseSHA, headSHA); len(both.Between(mb, headSHA)) == 0 {
		return nil, fmt.Errorf("%w: no commits between %s and %s", eventlog.ErrInvalid, base, head)
	}
	return both, nil
}

// headRepo is the repository the head branch is in.
func (p PROpened) headRepo() string {
	if p.Cross() {
		return p.HeadRepo
	}
	return p.Repo
}

// forkHead checks a head in a fork: the fork exists and the actor can read
// it (one they can't is unknown, as GitHub's), it is in the base's fork
// network, and maintainer_can_modify is only asked of a user's fork.
func (d *Domain) forkHead(ev eventlog.Event, p PROpened) (access, error) {
	if _, _, err := orgdomain.SplitRepo(p.HeadRepo); err != nil {
		return access{}, fmt.Errorf("head repository: %w", err)
	}
	info, ok := d.org.Repo(p.HeadRepo)
	if !ok || !d.org.CanReadOf(ev, p.HeadRepo) {
		return access{}, fmt.Errorf("%w: head repository %q", eventlog.ErrReference, p.HeadRepo)
	}
	root, _ := d.org.Network(p.HeadRepo)
	baseRoot, _ := d.org.Network(p.Repo)
	if fold(root) != fold(baseRoot) {
		return access{}, fmt.Errorf("%w: %s is not in %s's fork network", eventlog.ErrInvalid, p.HeadRepo, p.Repo)
	}
	if p.MaintainerCanModify && info.OwnerIsOrg {
		return access{}, fmt.Errorf("%w: maintainer_can_modify is not for a fork an organisation owns", eventlog.ErrInvalid)
	}
	return access{rs: d.state(p.HeadRepo), info: info}, nil
}

// checkNoOpenPull refuses a second open pull request from head (in the head
// repository headID, 0 for the repository itself) into base. except is a pull
// request to ignore (the one being reopened or edited).
func (rs *repoState) checkNoOpenPull(base, head string, headID int64, except int) error {
	for n, pr := range rs.prs {
		if n != except && pr.state == Open && pr.base == base && pr.head == head && pr.headRepoID == headID {
			return fmt.Errorf("%w: pull request #%d from %s into %s is open", eventlog.ErrExists, n, head, base)
		}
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

func (p PREdited) check(d *Domain, ev eventlog.Event) error {
	a, pr, err := d.pullAccess(ev, p.Repo, p.Number, orgdomain.Read)
	if err != nil {
		return err
	}
	if err := a.authorOrWrite(pr.issue, ev, "edit it"); err != nil {
		return err
	}
	if p.Title == nil && p.Body == nil && p.Base == nil {
		return fmt.Errorf("%w: changes nothing", eventlog.ErrInvalid)
	}
	if p.Title != nil && *p.Title == "" {
		return fmt.Errorf("%w: a pull request needs a title", eventlog.ErrInvalid)
	}
	if p.Base != nil {
		if err := pr.whileQueued("a new base"); err != nil {
			return err
		}
		return d.checkNewBase(a, pr, p)
	}
	return nil
}

// checkNewBase checks a change of base branch.
func (d *Domain) checkNewBase(a access, pr *pull, p PREdited) error {
	if pr.state == Merged {
		return fmt.Errorf("%w: #%d is merged, so its base can't change", eventlog.ErrNotAllowed, p.Number)
	}
	if err := errors.Join(validBranch(*p.Base), QueueBranchRefused(*p.Base)); err != nil {
		return err
	}
	if *p.Base == pr.head && !pr.cross() {
		return fmt.Errorf("%w: the base can't be the head %q", eventlog.ErrInvalid, pr.head)
	}
	g := d.git(a.rs)
	if _, ok := g.Tip(*p.Base); !ok {
		return fmt.Errorf("%w: base branch %q in %s", eventlog.ErrReference, *p.Base, p.Repo)
	}
	if pr.state != Open {
		return nil
	}
	if pr.auto != nil && !a.perm.AtLeast(orgdomain.Write) {
		// GitHub's docs say it disables auto-merge; the reason it gives isn't
		// known.
		return UnmodelledAutoMerge("a new base, by someone without write, for a pull request with it enabled")
	}
	if pr.auto != nil {
		if err := d.noAutoMergeInto(a.rs, *p.Base); err != nil {
			return err
		}
	}
	// The head must still have commits the new base doesn't, as opening
	// needs (believed: GitHub's "There are no new commits between" refusal).
	head, _, ok := d.span(a.rs, pr)
	if !ok {
		return fmt.Errorf("%w: #%d's head branch %q is gone", eventlog.ErrNotAllowed, p.Number, pr.head)
	}
	if base, _ := g.Tip(*p.Base); base != nil {
		if mb, _ := g.MergeBase(base.SHA, head); len(g.Between(mb, head)) == 0 {
			return fmt.Errorf("%w: no commits between %s and %s", eventlog.ErrInvalid, *p.Base, pr.head)
		}
	}
	// Whether a base change dismisses approvals under a rule that dismisses
	// stale ones isn't documented or captured, so the case is refused rather
	// than guessed (card 132).
	if AsksOf(d.layers(a.rs, pr.base)).DismissStale || AsksOf(d.layers(a.rs, *p.Base)).DismissStale {
		for _, r := range pr.reviews {
			if r.state == Approved && !r.dismissed {
				return fmt.Errorf("%w: %w: #%d has an approval a stale-approval rule might dismiss", eventlog.ErrInvalid, ErrBaseChangeUnmodelled, p.Number)
			}
		}
	}
	if err := a.rs.checkNoOpenPull(*p.Base, pr.head, pr.headRepoID, p.Number); err != nil || pr.draft {
		return err
	}
	_, err := d.broughtOwners(a.rs, g, pr, *p.Base, head)
	return err
}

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

func (p PRClosed) check(d *Domain, ev eventlog.Event) error {
	a, pr, err := d.pullAccess(ev, p.Repo, p.Number, orgdomain.Read)
	if err != nil {
		return err
	}
	if err := a.authorOrWrite(pr.issue, ev, "close it"); err != nil {
		return err
	}
	if pr.state != Open {
		return fmt.Errorf("%w: #%d is already %s", eventlog.ErrInvalid, p.Number, pr.state)
	}
	return pr.whileQueued("closing it")
}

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

func (p PRReopened) check(d *Domain, ev eventlog.Event) error {
	a, pr, err := d.pullAccess(ev, p.Repo, p.Number, orgdomain.Read)
	if err != nil {
		return err
	}
	if err := a.authorOrWrite(pr.issue, ev, "reopen it"); err != nil {
		return err
	}
	switch {
	case pr.state == Merged:
		return fmt.Errorf("%w: #%d is merged and can't be reopened", eventlog.ErrNotAllowed, p.Number)
	case pr.state == Open:
		return fmt.Errorf("%w: #%d is already open", eventlog.ErrInvalid, p.Number)
	case pr.headDeleted:
		return fmt.Errorf("%w: #%d's head branch %q was deleted", eventlog.ErrNotAllowed, p.Number, pr.head)
	}
	// A closed pull request keeps its base's name when that branch is
	// deleted (card 133c); with no base to follow it can't be reopened
	// (believed, unrecorded).
	base, ok := d.git(a.rs).Tip(pr.base)
	if !ok {
		return fmt.Errorf("%w: #%d's base branch %q was deleted", eventlog.ErrNotAllowed, p.Number, pr.base)
	}
	headRepo, ok := d.headState(pr)
	if pr.cross() && !ok {
		return fmt.Errorf("%w: #%d's head repository %s was deleted", eventlog.ErrNotAllowed, p.Number, pr.headRepo)
	}
	head, ok := d.liveHead(a.rs, pr)
	if !ok {
		return fmt.Errorf("%w: head branch %q in %s", eventlog.ErrReference, pr.head, p.Repo)
	}
	headGit := d.git(a.rs)
	if pr.cross() {
		headGit = d.git(headRepo)
	}
	// One whose commits its base took in while it was closed would be open with nothing to
	// merge (docs/domain-pull-requests.md#merged-another-way).
	if _, err := commitsBetween(d.git(a.rs), headGit, pr.base, pr.head, base.SHA, head.SHA); err != nil {
		return err
	}
	if err := a.rs.checkNoOpenPull(pr.base, pr.head, pr.headRepoID, p.Number); err != nil || pr.draft {
		return err
	}
	return d.checkReopenOwners(a.rs, pr, head.SHA)
}

func (p PRReopened) apply(d *Domain, _ eventlog.Event) {
	rs := d.state(p.Repo)
	pr := rs.prs[p.Number]
	pr.state = Open
	pr.frozenHead, pr.frozenMergeBase = "", ""
	if pr.cross() {
		d.fetchHead(rs, pr)
	}
}
