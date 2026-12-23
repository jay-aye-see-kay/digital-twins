package prdomain

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// Why a merge is refused, beyond the kinds every event has. Each is wrapped
// with eventlog's kind (ErrInvalid, ErrNotAllowed), so both errors.Is checks
// work. MergeRefusal maps them to GitHub's answer.
var (
	// ErrMergeConflicts means the pull request conflicts with its base.
	ErrMergeConflicts = errors.New("the pull request has merge conflicts")
	// ErrReviewRequired means the base branch's review rule isn't met.
	ErrReviewRequired = errors.New("the review rule is not met")
	// ErrReviewUnmodelled means whether the review rule is met turns on an
	// App's verdict whose effect isn't known (DecisionUnmodelled): the twin's
	// refusal, not GitHub's, so MergeRefusal has no answer for it.
	ErrReviewUnmodelled = errors.New("whether the review rule is met isn't modelled")
	// ErrHeadModified means the head isn't the SHA the merger expected.
	ErrHeadModified = errors.New("the head branch was modified")
	// ErrMergeMethod means the merge method is none of the three.
	ErrMergeMethod = errors.New("not a merge method")
	// ErrAlreadyMerged means the pull request was merged before. GitHub
	// answers the first merge again (captured); nothing is recorded.
	ErrAlreadyMerged = errors.New("the pull request is already merged")
	// ErrMethodNotAllowed means the repository's settings don't allow the
	// merge method (orgdomain.RepoSettings, card 133).
	ErrMethodNotAllowed = errors.New("the repository doesn't allow the merge method")
	// ErrNotRebaseable means a rebase merge can't rebase the pull request's
	// commits onto its base (gitmodel.Store.TestRebase, card 136).
	ErrNotRebaseable = errors.New("the pull request can't be rebased")
)

// GitHubIdentity is who commits what GitHub's merge button makes: a merge
// commit and a squash (observed on both, 2026-12-02 merge-ok, signed with
// its web-flow key, which the twin can't reproduce). A rebase's commits are
// committed by the merger instead (observed).
func GitHubIdentity() gitmodel.Identity {
	return gitmodel.Identity{Name: "GitHub", Email: "noreply@github.com"}
}

// PRMerged is someone with write (an App with contents:write) merging a pull
// request, by merge commit, squash or rebase. The twin makes the merge in git: base moves to the commit
// (or commits) it makes, whose tree is git's three-way merge
// (gitmodel.Store.PlanMerge), and the merge commit's SHA is the new tip.
//
// It is refused as GitHub refuses PUT /pulls/{n}/merge (captured 2026-12-02
// in merge-gate; MergeRefusal), checked in GitHub's order: an unknown method;
// a pull request that isn't open (a merged one answers its first merge again
// on GitHub, ErrAlreadyMerged) or is a draft; a SHA that isn't the head; a
// conflict with the base, for everyone, an admin included; and what the base
// branch's rule holds a merge for (ruleGates): the branch locked, a merger
// who may not push to it, its reviews missing, a review thread left unresolved, a required check that hasn't
// passed, an unsigned commit, a head without the base's tip, and a merge commit
// where the history is to be linear. Who gets past each of those is
// WhoPasses. believed: the draft check's place, the SHA check before the
// conflict, and the order after the reviews.
//
// A merge never deletes the head branch itself. In a repository with
// delete_branch_on_merge on, the merge's command handlers append the
// deletion as its own cause, a head_ref_deleted by the merger, right after
// it in one batch (pullwrite.MergeDeletion, card 133b); a seed tells it the
// same way, as two events.
type PRMerged struct {
	Repo   string               `json:"repo"`
	Number int                  `json:"number"`
	Method gitmodel.MergeMethod `json:"method"`
	// SHA, if set, is the head the merger expects (REST's sha).
	SHA string `json:"sha,omitempty"`
	// CommitTitle and CommitMessage, if set, replace the title and the body
	// of the commit a merge commit or a squash makes (REST's commit_title and
	// commit_message; a rebase keeps each commit's own).
	CommitTitle   string  `json:"commit_title,omitempty"`
	CommitMessage *string `json:"commit_message,omitempty"`
	// Async, if set, says the merge was asked for asynchronously (REST's
	// merge-async, card 121): the request the projection keeps, by a UUID
	// from the event's sequence (ids.MergeRequestUUID), for its result.
	Async *AsyncMerge `json:"async,omitempty"`
}

// AsyncMerge is how an asynchronous merge was asked for, as its result
// echoes it: the merge_method sent ("default" when none was, the method
// itself being PRMerged's), the merge_action ("default" or "direct_merge":
// the twin has no merge queue) and bypass_rules.
type AsyncMerge struct {
	Method      string `json:"method"`
	Action      string `json:"action"`
	BypassRules bool   `json:"bypass_rules,omitempty"`
}

// The values an asynchronous merge's request takes: "default", for a
// merge_method or merge_action not sent, and "direct_merge". A merge queue
// ("merge_queue") isn't modelled, so "default" merges directly.
const (
	AsyncDefault      = "default"
	AsyncActionDirect = "direct_merge"
)

// EventType implements eventlog.Payload.
func (PRMerged) EventType() eventlog.Type { return TypePRMerged }

func (p PRMerged) check(d *Domain, ev eventlog.Event) error {
	a, pr, err := d.pullPushAccess(ev, p.Repo, p.Number)
	if err != nil {
		return err
	}
	if !p.Method.Valid() {
		return fmt.Errorf("%w: %w: %q (want merge, squash or rebase)", eventlog.ErrInvalid, ErrMergeMethod, p.Method)
	}
	if err := p.Async.check(p.Method); err != nil {
		return err
	}
	if !MethodAllowed(a.info.Settings, p.Method) {
		return fmt.Errorf("%w: %w: %s doesn't allow %s", eventlog.ErrNotAllowed, ErrMethodNotAllowed, p.Repo, p.Method)
	}
	switch {
	case pr.state == Merged:
		return fmt.Errorf("%w: %w: #%d", eventlog.ErrNotAllowed, ErrAlreadyMerged, p.Number)
	case pr.state != Open:
		return fmt.Errorf("%w: #%d is %s, not open", eventlog.ErrNotAllowed, p.Number, pr.state)
	case pr.draft:
		return fmt.Errorf("%w: #%d is a draft", eventlog.ErrNotAllowed, p.Number)
	}
	head, _, ok := d.span(a.rs, pr)
	if !ok {
		return fmt.Errorf("%w: head branch %q in %s", eventlog.ErrReference, pr.head, p.Repo)
	}
	if p.SHA != "" && p.SHA != head {
		return fmt.Errorf("%w: %w: #%d's head is %s, not %s", eventlog.ErrNotAllowed, ErrHeadModified, p.Number, head, p.SHA)
	}
	conflicts, err := d.conflicts(a.rs, pr)
	if err != nil {
		return err
	}
	if len(conflicts) > 0 {
		return fmt.Errorf("%w: %w: #%d: %s", eventlog.ErrNotAllowed, ErrMergeConflicts, p.Number, strings.Join(conflicts, ", "))
	}
	if p.Method == gitmodel.Rebase {
		if err := d.rebaseable(a.rs, pr, p.Number); err != nil {
			return err
		}
	}
	if err := d.ruleGates(ev, a, pr, p); err != nil {
		return err
	}
	commits, err := d.planMerge(a.rs, pr, p, ev)
	if err != nil {
		return err
	}
	// The base may be the head of another pull request.
	return d.checkHeadOwners(a, d.git(a.rs), pr.base, commits[len(commits)-1].SHA, commits...)
}

// ruleGates refuses a merge the base branch's rule holds, naming the first
// block in the doc's order (believed, B7).
func (d *Domain) ruleGates(ev eventlog.Event, a access, pr *pull, p PRMerged) error {
	for _, gate := range []func() error{
		func() error { return d.lockGate(ev, a, pr) },
		func() error { return d.restrictedGate(ev, a, pr) },
		func() error { return d.reviewGate(ev, a, pr, p.Repo) },
		func() error { return d.conversationsGate(ev, a, pr) },
		func() error { return d.checksPass(ev, a, pr) },
		func() error { return d.signaturesGate(ev, a, pr, p.Method) },
		func() error { return d.upToDate(ev, a, pr) },
		func() error { return d.linearGate(ev, a, pr, p.Method) },
	} {
		if err := gate(); err != nil {
			return err
		}
	}
	return nil
}

// MethodAllowed reports whether the repository's settings allow merging by
// method, for the merge and for GraphQL's fields that ask before one
// (believed: GitHub refuses a method its settings turn off, whoever
// merges, an admin included; docs "About merge methods on GitHub").
func MethodAllowed(s orgdomain.RepoSettings, method gitmodel.MergeMethod) bool {
	switch method {
	case gitmodel.MergeCommit:
		return s.AllowMergeCommit
	case gitmodel.Squash:
		return s.AllowSquashMerge
	case gitmodel.Rebase:
		return s.AllowRebaseMerge
	}
	return false
}

// check refuses an asynchronous request the twin can't make: a merge queue,
// or a method sent that isn't the merge's.
func (a *AsyncMerge) check(method gitmodel.MergeMethod) error {
	switch {
	case a == nil:
		return nil
	case a.Action != AsyncDefault && a.Action != AsyncActionDirect:
		return fmt.Errorf("%w: merge_action %q (want default or direct_merge: no merge queue is modelled)", eventlog.ErrInvalid, a.Action)
	case a.Method != AsyncDefault && a.Method != string(method):
		return fmt.Errorf("%w: the merge_method sent, %q, isn't the merge's %q", eventlog.ErrInvalid, a.Method, method)
	case a.Method == AsyncDefault && method != gitmodel.MergeCommit:
		return fmt.Errorf("%w: no merge_method sent, so the merge is a merge commit, not %q", eventlog.ErrInvalid, method)
	}
	return nil
}

// MergeRefusal is GitHub's answer to PUT /repos/{o}/{r}/pulls/{n}/merge for a
// merge the domain refused with err: the status and message (captured
// 2026-12-02 in merge-gate, except where marked believed). ok is false for
// an error that isn't one of the merge's own refusals.
func MergeRefusal(err error, method gitmodel.MergeMethod, required int) (status int, message string, ok bool) {
	switch {
	case errors.Is(err, ErrMergeMethod):
		return http.StatusUnprocessableEntity, fmt.Sprintf("Invalid request.\n\n%s is not a member of [\"merge\", \"squash\", \"rebase\"].", method), true
	case errors.Is(err, ErrMethodNotAllowed): // believed: GitHub's 405 and its words per method
		return http.StatusMethodNotAllowed, MethodNotAllowed(method), true
	case errors.Is(err, ErrHeadModified):
		return http.StatusConflict, "Head branch was modified. Review and try the merge again.", true
	case errors.Is(err, ErrMergeConflicts):
		return http.StatusMethodNotAllowed, "Pull Request has merge conflicts", true
	case errors.Is(err, ErrNotRebaseable): // believed: the words GitHub's merge endpoint is reported to give
		return http.StatusMethodNotAllowed, MsgNotRebaseable, true
	case errors.Is(err, ErrBaseLocked): // believed (card 174), as the next two
		return http.StatusMethodNotAllowed, MsgLocked, true
	case errors.Is(err, ErrMergeRestricted): // believed (card 175)
		return http.StatusMethodNotAllowed, MsgRestricted, true
	case errors.Is(err, ErrUnsignedCommits):
		return http.StatusMethodNotAllowed, MsgUnsigned, true
	case errors.Is(err, ErrMergeCommitRefused):
		return http.StatusMethodNotAllowed, MsgNoMergeCommits, true
	case errors.Is(err, ErrReviewRequired) && required > 1: // believed: the plural
		return http.StatusMethodNotAllowed, fmt.Sprintf("At least %d approving reviews are required by reviewers with write access.", required), true
	case errors.Is(err, ErrReviewRequired):
		return http.StatusMethodNotAllowed, "At least 1 approving review is required by reviewers with write access.", true
	case errors.Is(err, ErrConversationsOpen): // believed
		return http.StatusMethodNotAllowed, MsgConversationsOpen, true
	case errors.Is(err, ErrChecksRequired): // believed (card 145, C7)
		if refusal, ok := errors.AsType[*requiredCheckError](err); ok {
			return http.StatusMethodNotAllowed, refusal.message, true
		}
		return http.StatusMethodNotAllowed, ErrChecksRequired.Error(), true
	case errors.Is(err, ErrBehind): // believed (card 145, C7)
		return http.StatusMethodNotAllowed, MsgBehind, true
	}
	return 0, "", false
}

// MsgNotRebaseable is GitHub's message for a rebase merge it can't make,
// REST's 405 and GraphQL's error (believed, not captured).
const MsgNotRebaseable = "This branch can't be rebased"

// MethodNotAllowed is GitHub's message for a merge by a method the
// repository doesn't allow, REST's 405 and GraphQL's error (believed: not captured; the words GitHub's
// merge endpoint is reported to give, one per method).
func MethodNotAllowed(method gitmodel.MergeMethod) string {
	switch method {
	case gitmodel.Squash:
		return "Squash merges are not allowed on this repository."
	case gitmodel.Rebase:
		return "Rebase merges are not allowed on this repository."
	case gitmodel.MergeCommit:
	}
	return "Merge commits are not allowed on this repository."
}

// conflicts are the paths that conflict when the pull request's head is
// merged into its base now: GitHub's test merge, the same one the projection
// makes (mergeable.go). There are none without a base or a head branch; the
// test merge failing (a commit missing from the store) is an error.
func (d *Domain) conflicts(rs *repoState, pr *pull) ([]string, error) {
	g := d.git(rs)
	base, ok := g.Tip(pr.base)
	if !ok {
		return nil, nil
	}
	head, _, ok := d.span(rs, pr)
	if !ok {
		return nil, nil
	}
	_, conflicts, err := g.TestMerge(base.SHA, head)
	if err != nil {
		return nil, fmt.Errorf("test merge of #%d: %w", pr.number, err)
	}
	return conflicts, nil
}

// rebaseable refuses a rebase merge that can't rebase: its commits conflict
// one at a time with the base, or would make another tree than the merge
// (gitmodel.Store.TestRebase, the test REST's rebaseable reads; believed:
// GitHub's docs, not captured). It is checked after a conflict, as a
// conflict refuses every method first.
func (d *Domain) rebaseable(rs *repoState, pr *pull, number int) error {
	g := d.git(rs)
	base, ok := g.Tip(pr.base)
	head, _, okHead := d.span(rs, pr)
	if !ok || !okHead {
		return nil
	}
	can, err := g.TestRebase(base.SHA, head)
	switch {
	case err != nil:
		return fmt.Errorf("test rebase of #%d: %w", number, err)
	case !can:
		return fmt.Errorf("%w: %w: #%d", eventlog.ErrNotAllowed, ErrNotRebaseable, number)
	}
	return nil
}

// reviewGate refuses a merge into a branch whose review rule isn't met: a
// standing change request, or fewer approvals than it requires, counted as
// reviewDecision counts them (decision), unless the merger gets past it
// (held; captured: an admin squash-merged with no approval, enforce_admins
// false). The author doesn't (captured: refused alike). believed: a standing
// change request refuses with the same answer as a missing approval. Where the
// decision turns on an App's verdict whose effect isn't known, so does the
// merge.
func (d *Domain) reviewGate(ev eventlog.Event, a access, pr *pull, repo string) error {
	required := a.rs.reviewRule(pr.base).Approvals
	if required == 0 {
		return nil
	}
	decision := d.decision(a.rs, pr, repo)
	refusal := fmt.Errorf("%w: %w: #%d is %s under %s's rule of %d approvals", eventlog.ErrNotAllowed, ErrReviewRequired, pr.number, decision, pr.base, required)
	switch decision {
	case DecisionApproved:
		return nil
	case DecisionUnmodelled:
		refusal = fmt.Errorf("%w: %w: #%d", eventlog.ErrNotAllowed, ErrReviewUnmodelled, pr.number)
	}
	return d.held(ev, a, pr.base, BlockReviews, refusal)
}

// The values of reviewDecision, GraphQL's PullRequestReviewDecision, with ""
// for its null, and two that are never served: the decision turns on an App's
// verdict whose effect isn't known (Decide). With DecisionUnmodelled so does
// whether a review rule is met; with DecisionUnmodelledUnmet it isn't met
// either way.
const (
	DecisionApproved         = "APPROVED"
	DecisionChangesRequested = "CHANGES_REQUESTED"
	DecisionReviewRequired   = "REVIEW_REQUIRED"
	DecisionUnmodelled       = "UNMODELLED"
	DecisionUnmodelledUnmet  = "UNMODELLED_UNMET"
)

// decision is the pull request's reviewDecision from the index, by Decide,
// as the projection's reviews system computes it from its tables. The merge
// gate reads it here because a command can't read the projection; a test
// checks the two agree after every event.
func (d *Domain) decision(rs *repoState, pr *pull, repo string) string {
	var votes []Vote
	for _, id := range slices.Sorted(maps.Keys(pr.reviews)) {
		r := pr.reviews[id]
		if r.pending {
			continue
		}
		votes = append(votes, Vote{Reviewer: fold(r.author), State: r.state, Dismissed: r.dismissed, By: d.voter(r.author, repo)})
	}
	return Decide(rs.reviewRule(pr.base).Approvals, votes)
}

// voter is what a reviewer may do on the repository now, by any installation
// of a bot's App there: an event's own installation doesn't matter, as the
// verdict is the bot's.
func (d *Domain) voter(login, repo string) Voter {
	perm, _ := d.org.Permission(login, repo)
	contents := d.org.BotGrant(eventlog.Event{Actor: login}, repo, permContents)
	return VoterOf(login, d.org.IsBot(login), perm, contents)
}

// Vote is a submitted review as reviewDecision counts it: who wrote it (any
// key that tells reviewers apart) and what they may do now, its state and
// whether it is dismissed.
type Vote struct {
	Reviewer  string
	State     ReviewState
	Dismissed bool
	By        Voter
}

// Voter is what a reviewer may do on the repository, as far as it decides
// whether their verdict counts.
type Voter string

// The voters. A bot is judged by its installation's contents, never by its
// role, which administration raises too.
const (
	// VoterWriter is a person with write, or a bot with contents:write: its
	// verdict counts (for a bot inferred, with public observations).
	VoterWriter Voter = "writer"
	// VoterReader is a person without write: their verdict never counts.
	VoterReader Voter = "reader"
	// VoterReaderBot is a bot that can't push: its installation has no
	// contents:write, no longer covers the repository, or is gone.
	VoterReaderBot Voter = "reader bot"
	// VoterUnclearBot is a bot nothing is known of: one with
	// administration:write and no contents:write, and GitHub Actions', whose
	// job token's permissions aren't modelled.
	VoterUnclearBot Voter = "unclear bot"
)

// VoterOf is the voter with that role on the repository and, for a bot, its
// App's installation's contents permission there ("" for none).
func VoterOf(login string, bot bool, role orgdomain.Permission, contents string) Voter {
	write := role.AtLeast(orgdomain.Write)
	switch {
	case !bot && write:
		return VoterWriter
	case !bot:
		return VoterReader
	case orgdomain.LevelRank(contents) >= orgdomain.LevelRank("write"):
		return VoterWriter
	case write || orgdomain.IsActions(login):
		return VoterUnclearBot
	}
	return VoterReaderBot
}

// Counts says whether a voter's standing verdict counts on a base branch that
// requires that many approvals, and whether that is known
// (docs/app-writers.md#who-a-verdict-counts-for): the one rule for the
// projection, the merge gate and what the APIs accept from an App. Of a bot
// that can't push, only an approval where approvals are required is: it isn't
// from a reviewer with write (inferred).
func (v Voter) Counts(state ReviewState, required int) (counts, known bool) {
	switch v {
	case VoterWriter:
		return true, true
	case VoterReader:
		return false, true
	case VoterReaderBot:
		return false, state == Approved && required > 0
	case VoterUnclearBot:
	}
	return false, false
}

// Decide is reviewDecision (docs/domain-pull-requests.md "Review decision"),
// the one rule the domain's merge gate and the projection's reviews system
// both use. reviews are the submitted reviews, in ID
// order, which is submission order (a reviewer has one pending review and
// can't review beside it, ReviewSubmitted); required is the number of
// approvals the base branch's rule requires, 0 for no rule.
//
// Rule 1: each reviewer's latest approval or change request, dismissed or
// not, is their vote; a comment never replaces one, and a dismissed one is no
// vote (rule 3). A standing change request wins (rule 2); under a rule,
// enough approvals approve and fewer leave it REVIEW_REQUIRED (rules 4 and
// 5); without one it is "" (GraphQL's null) until someone gives a verdict,
// then the verdict (rule 4). It is worked out whatever the pull request's
// state, so it persists after close and merge (rule 8) and a rule change
// applies at once (rule 9). believed: a rule requiring no approvals behaves
// as no rule.
//
// Whose verdict counts is Voter.Counts. Where that isn't known, the decision
// is DecisionUnmodelled, or DecisionUnmodelledUnmet, if it depends on it. A
// change request always wins and approvals only add up, so it is enough to
// count none of those verdicts, only the approvals, and only the change
// requests.
func Decide(required int, reviews []Vote) string {
	latest := map[string]Vote{}
	for _, v := range reviews {
		if v.State == Approved || v.State == ChangesRequested {
			latest[v.Reviewer] = v
		}
	}
	var sure, unsure tally
	for _, v := range latest {
		counts, known := v.By.Counts(v.State, required)
		switch {
		case v.Dismissed:
		case !known:
			unsure.add(v.State)
		case counts:
			sure.add(v.State)
		}
	}
	// The most approvals and the fewest change requests, and the reverse.
	most := decide(required, sure.approvals+unsure.approvals, sure.changes)
	least := decide(required, sure.approvals, sure.changes || unsure.changes)
	none := decide(required, sure.approvals, sure.changes)
	switch {
	case most == none && least == none:
		return none
	case most == DecisionApproved:
		return DecisionUnmodelled
	}
	return DecisionUnmodelledUnmet
}

// tally is what some reviewers' votes add up to.
type tally struct {
	approvals int
	changes   bool
}

func (t *tally) add(state ReviewState) {
	if state == Approved {
		t.approvals++
	} else {
		t.changes = true
	}
}

// decide is Decide once the votes are counted.
func decide(required, approvals int, changes bool) string {
	switch {
	case changes:
		return DecisionChangesRequested
	case required > 0 && approvals >= required:
		return DecisionApproved
	case required > 0:
		return DecisionReviewRequired
	case approvals > 0:
		return DecisionApproved
	}
	return ""
}

// planMerge plans the commits a merge makes, for check and apply alike.
func (d *Domain) planMerge(rs *repoState, pr *pull, p PRMerged, ev eventlog.Event) ([]*gitmodel.Commit, error) {
	g := d.git(rs)
	base, ok := g.Tip(pr.base)
	if !ok {
		return nil, fmt.Errorf("%w: base branch %q in %s", eventlog.ErrReference, pr.base, rs.fullName)
	}
	head, _, ok := d.span(rs, pr)
	if !ok {
		return nil, fmt.Errorf("%w: head branch %q in %s", eventlog.ErrReference, pr.head, rs.fullName)
	}
	merger, ok := d.org.AccountID(ev.Actor)
	if !ok {
		return nil, fmt.Errorf("%w: %q has no account to merge as", eventlog.ErrNotAllowed, ev.Actor)
	}
	author, _ := d.org.AccountID(pr.author)
	owner, _, _ := orgdomain.SplitRepo(rs.fullName)
	if pr.cross() {
		owner = pr.headOwner
	}
	return PlanMerge(g, MergeInput{
		Method: p.Method, Base: base.SHA, Head: head, Number: pr.number, Title: pr.title, Body: pr.body,
		HeadLabel: owner + "/" + pr.head, Settings: d.settings(rs), CommitTitle: p.CommitTitle, CommitMessage: p.CommitMessage,
		Author: ActorIdentity(pr.author, author), Merger: ActorIdentity(ev.Actor, merger), At: ev.At,
	})
}

// settings are the repository's settings as set.
func (d *Domain) settings(rs *repoState) orgdomain.RepoSettings {
	info, _ := d.org.Repo(rs.fullName)
	return info.Settings
}

// MergeInput is everything a merge needs beyond the repository's commits. The
// domain builds it from its index and the projection from its tables, and both
// call PlanMerge, so a merge makes the same commits in each.
type MergeInput struct {
	Method     gitmodel.MergeMethod
	Base, Head string // tips
	Number     int
	Title      string
	// Body is the pull request's description, for a PR_BODY message.
	Body      string
	HeadLabel string // "owner/branch", the head repository's owner
	// Settings are the base repository's, whose commit title and message
	// choices a merge commit or a squash follows.
	Settings orgdomain.RepoSettings
	// CommitTitle and CommitMessage are PRMerged's.
	CommitTitle   string
	CommitMessage *string
	Author        gitmodel.Identity
	Merger        gitmodel.Identity
	At            time.Time
}

// PlanMerge plans merging a pull request: the commits it makes, oldest first,
// the last being base's new tip, with GitHub's conventions for what its merge
// button makes (observed 2026-12-02 in merge-ok):
//
//   - a merge commit is authored by the merger and committed by GitHub, titled
//     "Merge pull request #n from owner/branch" (believed: not captured with
//     the default title) with the pull request's title as its body;
//   - a squash is authored by the pull request's author and committed by
//     GitHub; one commit gives its own title and body with " (#n)" after the
//     title, several the pull request's title with " (#n)" and each commit's
//     message as a "* " item (believed: GitHub's documented default);
//   - a rebase keeps each commit's author and message, committed by the
//     merger.
//
// The commit title and message given with the merge replace the title and
// body. Everything is dated at the merge.
func PlanMerge(g *gitmodel.Store, in MergeInput) ([]*gitmodel.Commit, error) {
	spec := gitmodel.MergeSpec{
		Method: in.Method, Base: in.Base, Head: in.Head, Committer: GitHubIdentity(),
		Merger: gitmodel.Signature{Identity: in.Merger, When: in.At},
	}
	switch in.Method {
	case gitmodel.MergeCommit:
		spec.Author = in.Merger
	case gitmodel.Squash:
		spec.Author = in.Author
	case gitmodel.Rebase:
	}
	title, body, ok := MergeText(g, in)
	switch {
	case ok:
		spec.Message = joinMessage(title, body)
	case in.Method != gitmodel.Rebase:
		return nil, fmt.Errorf("%w: commit title and message settings %+v", eventlog.ErrInvalid, in.Settings)
	}
	commits, err := g.PlanMerge(spec)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", eventlog.ErrInvalid, err)
	}
	return commits, nil
}

// squashBody is a squash of several commits' body: each commit's message as
// a "* " item, oldest first.
func squashBody(g *gitmodel.Store, in MergeInput) string {
	var items []string
	for _, sha := range g.Between(in.Base, in.Head) {
		if c, ok := g.Commit(sha); ok {
			items = append(items, "* "+c.Message)
		}
	}
	return strings.Join(items, "\n\n")
}

// MergeText is the title and body of the commit a merge commit or a squash
// makes (PlanMerge's conventions): the title and body given with the merge,
// else what the repository's commit title and message settings choose
// (in.Settings; GitHub's "Configuring commit merging" and "Configuring
// commit squashing" docs, believed beyond the defaults):
//
//   - a merge commit's title MERGE_MESSAGE is "Merge pull request #n from
//     owner/branch", PR_TITLE the pull request's title and " (#n)"; its
//     message PR_TITLE the pull request's title, PR_BODY its description,
//     BLANK nothing;
//   - a squash's title COMMIT_OR_PR_TITLE is a single commit's own title,
//     else the pull request's, PR_TITLE always the pull request's, each with
//     " (#n)"; its message COMMIT_MESSAGES is a single commit's own body
//     under COMMIT_OR_PR_TITLE, else each commit's message as a "* " item,
//     PR_BODY the description, BLANK nothing.
//
// ok is false for a rebase, which keeps each commit's own, and for a
// setting MergeText doesn't know. GraphQL's viewerMergeHeadlineText and
// viewerMergeBodyText read it, so the field and the merge have one source.
func MergeText(g *gitmodel.Store, in MergeInput) (title, body string, ok bool) {
	switch in.Method {
	case gitmodel.MergeCommit:
		title, body, ok = mergeCommitText(in)
	case gitmodel.Squash:
		title, body, ok = squashText(g, in)
	case gitmodel.Rebase: // keeps each commit's own
	default:
	}
	if !ok {
		return "", "", false
	}
	if in.CommitTitle != "" {
		title = in.CommitTitle
	}
	if in.CommitMessage != nil {
		body = *in.CommitMessage
	}
	return title, body, true
}

// mergeCommitText is a merge commit's title and body under the repository's
// merge_commit_title and merge_commit_message.
func mergeCommitText(in MergeInput) (title, body string, ok bool) {
	st := in.Settings
	switch st.MergeCommitTitle {
	case orgdomain.CommitMergeMessage:
		title = "Merge pull request #" + strconv.Itoa(in.Number) + " from " + in.HeadLabel
	case orgdomain.CommitPRTitle:
		title = in.Title + fmt.Sprintf(" (#%d)", in.Number)
	default:
		return "", "", false
	}
	switch st.MergeCommitMessage {
	case orgdomain.CommitPRTitle:
		body = in.Title
	case orgdomain.CommitPRBody:
		body = in.Body
	case orgdomain.CommitBlank:
	default:
		return "", "", false
	}
	return title, body, true
}

// squashText is a squash's title and body under the repository's
// squash_merge_commit_title and squash_merge_commit_message.
func squashText(g *gitmodel.Store, in MergeInput) (title, body string, ok bool) {
	st := in.Settings
	commits := g.Between(in.Base, in.Head)
	single := ""
	if len(commits) == 1 {
		c, _ := g.Commit(commits[0])
		single = c.Message
	}
	first, rest, _ := strings.Cut(single, "\n")
	number := fmt.Sprintf(" (#%d)", in.Number)
	switch st.SquashMergeCommitTitle {
	case orgdomain.CommitOrPRTitle:
		title = in.Title + number
		if single != "" {
			title = first + number
		}
	case orgdomain.CommitPRTitle:
		title = in.Title + number
	default:
		return "", "", false
	}
	switch st.SquashMergeCommitMessage {
	case orgdomain.CommitMessagesOfSquash:
		body = squashBody(g, in)
		if single != "" && st.SquashMergeCommitTitle == orgdomain.CommitOrPRTitle {
			body = strings.TrimLeft(rest, "\n")
		}
	case orgdomain.CommitPRBody:
		body = in.Body
	case orgdomain.CommitBlank:
	default:
		return "", "", false
	}
	return title, withCoAuthors(body, SquashCoAuthors(g, in)), true
}

// withCoAuthors ends a squash's body with a Co-authored-by trailer for each
// co-author, after a "---------" line when there is a body: GitHub's
// default squash message (believed: its docs on squash merging and the
// squash commits it is reported to make; the separator, the order and
// whether a BLANK message keeps them aren't captured). A body given with
// the merge replaces all of it (MergeText).
func withCoAuthors(body string, coAuthors []gitmodel.Identity) string {
	if len(coAuthors) == 0 {
		return body
	}
	lines := make([]string, len(coAuthors))
	for i, c := range coAuthors {
		lines[i] = "Co-authored-by: " + c.Name + " <" + c.Email + ">"
	}
	trailers := strings.Join(lines, "\n")
	if body == "" {
		return trailers
	}
	return body + "\n\n---------\n\n" + trailers
}

// SquashCoAuthors are the authors of the commits a squash of in folds
// together other than the pull request's author, by email (case folded),
// in commit order without repeats: whom GitHub credits with
// Co-authored-by trailers (withCoAuthors).
func SquashCoAuthors(g *gitmodel.Store, in MergeInput) []gitmodel.Identity {
	var out []gitmodel.Identity
	seen := map[string]bool{strings.ToLower(in.Author.Email): true}
	for _, sha := range g.Between(in.Base, in.Head) {
		c, ok := g.Commit(sha)
		if !ok || seen[strings.ToLower(c.Author.Email)] {
			continue
		}
		seen[strings.ToLower(c.Author.Email)] = true
		out = append(out, c.Author.Identity)
	}
	return out
}

// joinMessage is a commit message of a title and a body.
func joinMessage(title, body string) string {
	if body == "" {
		return title
	}
	return title + "\n\n" + body
}

func (p PRMerged) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	pr := rs.prs[p.Number]
	commits, err := d.planMerge(rs, pr, p, ev)
	if err != nil {
		return // Check passed, so this does not happen
	}
	d.freeze(rs, pr) // the commits the pull request spans, before the merge moves the base
	g := d.git(rs)
	for _, c := range commits {
		g.Add(c)
	}
	g.SetBranch(pr.base, commits[len(commits)-1].SHA)
	pr.state = Merged
	d.moveHead(p.Repo, pr.base) // the base may be another pull request's head
}
