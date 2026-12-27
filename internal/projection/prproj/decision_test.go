package prproj_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj/prtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// reviewWorld is acme/api with bob's pull request #1 from "feature" into
// main, and its possible reviewers: alice (owner), carol (write) and dana
// (read). With rule true, main requires one approval and dismisses stale
// ones, before the pull request is opened (the review-decision capture's
// setup). The repository handle is alice's, to change permissions.
func reviewWorld(rule bool) (*story.World, *story.PR, *story.Repo) {
	w := story.New(prtest.Start(), story.WithStep(time.Second))
	for _, u := range []string{"alice", "bob", "carol", "dana"} {
		w.User(u)
	}
	acme := w.Org("acme", "alice")
	for _, u := range []string{"bob", "carol", "dana"} {
		acme.Member(u)
	}
	repo := acme.Repo("api").AutoInit().
		Collaborator("bob", orgdomain.Write).
		Collaborator("carol", orgdomain.Write).
		Collaborator("dana", orgdomain.Read)
	if rule {
		w.Repo("acme/api").By("alice").RequireReviews("main", 1, true)
	}
	w.Repo("acme/api").Branch("feature").From("main").By("bob").
		Push(story.Commit("Add a").File("a.txt", "one\n"))
	pr := w.Repo("acme/api").By("bob").OpenPR("bob", "Add a").Head("feature")
	pr.Number()
	return w, pr, repo
}

// stepper replays a story into one twin as it grows, so a test can check the
// projection after each step.
type stepper struct {
	t       *testing.T
	w       *story.World
	tw      *twin
	applied int
}

func newStepper(t *testing.T, w *story.World) *stepper {
	t.Helper()
	return &stepper{t: t, w: w, tw: newTwin(t)}
}

// catchUp appends what the story added since the last call.
func (s *stepper) catchUp() *twin {
	s.t.Helper()
	events, err := s.w.Events()
	if err != nil {
		s.t.Fatal(err)
	}
	s.tw.replay(events[s.applied:], nil)
	s.applied = len(events)
	return s.tw
}

// decision is acme/api#1's reviewDecision once the story so far is applied,
// "null" for NULL.
func (s *stepper) decision() string {
	s.t.Helper()
	return s.catchUp().pull(`coalesce(p.review_decision, 'null')`)
}

func (s *stepper) want(step, decision string) {
	s.t.Helper()
	if got := s.decision(); got != decision {
		s.t.Errorf("%s: reviewDecision %s, want %s", step, got, decision)
	}
}

// reviews lists acme/api#1's reviews in order as "author state", with
// "dismissed" when dismissed.
func (s *stepper) reviews() []string {
	s.t.Helper()
	return s.catchUp().strings(`SELECT a.login || ' ' || rv.state || iif(rv.dismissed = 1, ' dismissed', '') FROM reviews rv
		JOIN actors a ON a.id = rv.author_id JOIN pulls p ON p.id = rv.pull_id JOIN repos r ON r.id = p.repo_id
		WHERE r.full_name_key = 'acme/api' AND p.number = 1 ORDER BY rv.id`)
}

// TestReviewDecisionUnderARule follows the review-decision capture on
// sandbox-b (docs/raw-captures.md), step by step: a rule of one approval that
// dismisses stale ones, then two approvals, then one without dismissal.
func TestReviewDecisionUnderARule(t *testing.T) {
	t.Parallel()
	w, pr, _ := reviewWorld(true)
	s := newStepper(t, w)
	api := w.Repo("acme/api")

	s.want("opened under the rule", "REVIEW_REQUIRED")
	pr.By("carol").ReviewComment("Only a comment.")
	s.want("a comment-only review", "REVIEW_REQUIRED")
	carolApproval := pr.By("carol").Approve("")
	s.want("one approval of one", "APPROVED")
	pr.By("alice").RequestChanges("Please rename it.")
	s.want("a change request beside an approval", "CHANGES_REQUESTED")
	pr.By("alice").ReviewComment("Any news?")
	s.want("a comment after a change request", "CHANGES_REQUESTED")
	pr.By("alice").Approve("")
	s.want("the change request replaced by an approval", "APPROVED")

	api.Branch("feature").By("bob").Push(story.Commit("More").File("a.txt", "one\ntwo\n"))
	s.want("a push dismisses stale approvals", "REVIEW_REQUIRED")
	got := s.reviews()
	want := []string{"carol commented", "carol approved dismissed", "alice changes_requested", "alice commented", "alice approved dismissed"}
	if !slices.Equal(got, want) {
		t.Errorf("after the push: %q, want %q", got, want)
	}
	pushedAt := s.tw.pull(`i.updated_at`)
	stale := s.tw.strings(`SELECT updated_at || ' ' || submitted_at FROM reviews WHERE id = ?`, carolApproval.ID())
	if len(stale) != 1 || stale[0][:len(pushedAt)] != pushedAt || stale[0][len(pushedAt)+1:] == pushedAt {
		t.Errorf("the stale approval's updated and submitted times %q, want updated at the push (%s) and submitted before", stale, pushedAt)
	}

	pr.By("carol").Approve("Again.")
	s.want("approved again after the push", "APPROVED")
	api.By("alice").RequireReviews("main", 2, true)
	s.want("the rule raised to two", "REVIEW_REQUIRED")
	pr.By("alice").Approve("")
	s.want("two approvals of two", "APPROVED")
	pr.By("dana").Approve("I can only read.")
	s.want("a read-only approval adds nothing", "APPROVED")
}

// TestReviewDecisionDismissalAndStaleness covers a manual dismissal under a
// rule of two, a rule that keeps approvals across a push, and the decision
// after a re-review and a close.
func TestReviewDecisionDismissalAndStaleness(t *testing.T) {
	t.Parallel()
	w, pr, _ := reviewWorld(true)
	s := newStepper(t, w)
	api := w.Repo("acme/api")

	api.By("alice").RequireReviews("main", 2, true)
	carol := pr.By("carol").Approve("")
	pr.By("alice").Approve("")
	s.want("two approvals of two", "APPROVED")
	carol.By("alice").Dismiss("Not this one.")
	s.want("one of two required approvals dismissed", "REVIEW_REQUIRED")
	api.By("alice").RequireReviews("main", 1, false)
	s.want("the rule lowered to one, stale approvals kept", "APPROVED")
	api.Branch("feature").By("bob").Push(story.Commit("More").File("a.txt", "one\ntwo\n"))
	s.want("an approval survives a push without dismissal", "APPROVED")
	if got := s.reviews(); !slices.Equal(got, []string{"carol approved dismissed", "alice approved"}) {
		t.Errorf("after the push: %q", got)
	}
	pr.By("carol").RequestChanges("Wait.")
	s.want("a change request beats an approval", "CHANGES_REQUESTED")
	pr.By("carol").Approve("OK now.")
	s.want("re-reviewed: the change request replaced", "APPROVED")
	pr.By("bob").Close()
	s.want("closed", "APPROVED")
}

// TestReviewDecisionWithoutARule follows the captures on sandbox-a: null
// until someone gives a verdict, then the verdict; a dismissal removes a
// vote; a read-only reviewer counts for nothing until given write (believed);
// a merge keeps the decision.
func TestReviewDecisionWithoutARule(t *testing.T) {
	t.Parallel()
	w, pr, repo := reviewWorld(false)
	s := newStepper(t, w)

	s.want("opened", "null")
	pr.By("carol").ReviewComment("Hmm.")
	s.want("a comment-only review", "null")
	pr.By("dana").Approve("")
	s.want("an approval by a reader", "null")
	repo.SetCollaborator("dana", orgdomain.Write)
	s.want("the reader given write", "APPROVED")
	changes := pr.By("carol").RequestChanges("No.")
	s.want("a change request", "CHANGES_REQUESTED")
	changes.By("alice").Dismiss("Overruled.")
	s.want("the only change request dismissed", "APPROVED")
	pr.By("alice").Merge(gitmodel.MergeCommit)
	s.want("merged", "APPROVED")
}

// TestStaleApprovalCanNotBeDismissedAgain: a push dismissed it, so the domain
// refuses a review_dismissed of it, as GitHub refuses dismissing a dismissed
// review.
func TestStaleApprovalCanNotBeDismissedAgain(t *testing.T) {
	t.Parallel()
	w, pr, _ := reviewWorld(true)
	approval := pr.By("carol").Approve("")
	w.Repo("acme/api").Branch("feature").By("bob").Push(story.Commit("More").File("a.txt", "one\ntwo\n"))
	approval.By("alice").Dismiss("Again.")
	if _, err := w.Events(); !errors.Is(err, eventlog.ErrInvalid) {
		t.Errorf("dismissing a stale approval: %v, want ErrInvalid", err)
	}
}
