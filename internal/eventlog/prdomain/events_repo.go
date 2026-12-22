package prdomain

import (
	"encoding/base64"
	"errors"
	"fmt"
	"iter"
	"time"
	"unicode/utf8"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// Event types for what a repository holds that pull requests use: labels,
// milestones, review rules and the commits pushed to its branches.
const (
	TypeLabelCreated     eventlog.Type = "label_created"
	TypeLabelChanged     eventlog.Type = "label_changed"
	TypeLabelDeleted     eventlog.Type = "label_deleted"
	TypeMilestoneCreated eventlog.Type = "milestone_created"
	TypeMilestoneChanged eventlog.Type = "milestone_changed"
	TypeMilestoneDeleted eventlog.Type = "milestone_deleted"
	TypeReviewRuleSet    eventlog.Type = "review_rule_set"
	TypeCommitsPushed    eventlog.Type = "commits_pushed"
)

func repoPayloads() []eventlog.Payload {
	return []eventlog.Payload{
		LabelCreated{}, LabelChanged{}, LabelDeleted{}, MilestoneCreated{}, MilestoneChanged{}, MilestoneDeleted{}, ReviewRuleSet{},
		CommitsPushed{},
	}
}

// maxLabelName is GitHub's limit on a label's name (believed: 50 characters,
// from its docs).
const maxLabelName = 50

// LabelCreated is someone with triage defining a label. A new repository
// already has GitHub's default labels (DefaultLabels), so a label of one of
// their names exists unless it was deleted.
type LabelCreated struct {
	Repo        string `json:"repo"`
	Name        string `json:"name"`
	Color       string `json:"color,omitempty"` // six hex digits; DefaultLabelColor if empty
	Description string `json:"description,omitempty"`
}

// EventType implements eventlog.Payload.
func (LabelCreated) EventType() eventlog.Type { return TypeLabelCreated }

// ColorOrDefault is the label's colour, lower case.
func (p LabelCreated) ColorOrDefault() string {
	if p.Color == "" {
		return DefaultLabelColor
	}
	return fold(p.Color)
}

func (p LabelCreated) check(d *Domain, ev eventlog.Event) error {
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Triage)
	if err != nil {
		return err
	}
	if err := validLabelName(p.Name); err != nil {
		return err
	}
	if p.Color != "" && !colorPattern.MatchString(p.Color) {
		return fmt.Errorf("%w: label colour %q is not six hex digits", eventlog.ErrInvalid, p.Color)
	}
	if err := validLabelDescription(p.Description); err != nil {
		return err
	}
	if a.rs.labels[fold(p.Name)] != nil {
		return fmt.Errorf("%w: label %q in %s", eventlog.ErrExists, p.Name, p.Repo)
	}
	return nil
}

func (p LabelCreated) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).labels[fold(p.Name)] = &label{name: p.Name}
}

func validLabelDescription(d string) error {
	if len([]rune(d)) > MaxLabelDescription {
		return fmt.Errorf("%w: label description of %d characters (the limit is %d)", eventlog.ErrInvalid, len([]rune(d)), MaxLabelDescription)
	}
	return nil
}

func validLabelName(name string) error {
	if name == "" || len([]rune(name)) > maxLabelName {
		return fmt.Errorf("%w: label name %q must be 1 to %d characters", eventlog.ErrInvalid, name, maxLabelName)
	}
	return nil
}

// LabelChanged is someone with triage renaming, recolouring or redescribing a
// label. Only set fields change; every pull request that carries the label
// shows the change.
type LabelChanged struct {
	Repo        string  `json:"repo"`
	Label       string  `json:"label"` // its current name
	Name        *string `json:"name,omitempty"`
	Color       *string `json:"color,omitempty"`
	Description *string `json:"description,omitempty"`
}

// EventType implements eventlog.Payload.
func (LabelChanged) EventType() eventlog.Type { return TypeLabelChanged }

func (p LabelChanged) check(d *Domain, ev eventlog.Event) error {
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Triage)
	if err != nil {
		return err
	}
	if a.rs.labels[fold(p.Label)] == nil {
		return fmt.Errorf("%w: label %q in %s", eventlog.ErrReference, p.Label, p.Repo)
	}
	if p.Name == nil && p.Color == nil && p.Description == nil {
		return fmt.Errorf("%w: changes nothing", eventlog.ErrInvalid)
	}
	if p.Name != nil {
		if err := validLabelName(*p.Name); err != nil {
			return err
		}
		if fold(*p.Name) != fold(p.Label) && a.rs.labels[fold(*p.Name)] != nil {
			return fmt.Errorf("%w: label %q in %s", eventlog.ErrExists, *p.Name, p.Repo)
		}
	}
	if p.Color != nil && !colorPattern.MatchString(*p.Color) {
		return fmt.Errorf("%w: label colour %q is not six hex digits", eventlog.ErrInvalid, *p.Color)
	}
	if p.Description != nil {
		return validLabelDescription(*p.Description)
	}
	return nil
}

func (p LabelChanged) apply(d *Domain, _ eventlog.Event) {
	rs := d.state(p.Repo)
	l := rs.labels[fold(p.Label)]
	if p.Name == nil {
		return
	}
	delete(rs.labels, fold(p.Label))
	l.name = *p.Name
	rs.labels[fold(*p.Name)] = l
	for _, is := range rs.issues { // a renamed label stays on the issues and pull requests that carry it
		if is.labels[fold(p.Label)] {
			delete(is.labels, fold(p.Label))
			is.labels[fold(*p.Name)] = true
		}
	}
}

// LabelDeleted is someone with triage deleting a label: every pull request
// that carried it loses it, and its name is free again. Deleting one of the
// default labels is the same.
type LabelDeleted struct {
	Repo  string `json:"repo"`
	Label string `json:"label"` // its current name
}

// EventType implements eventlog.Payload.
func (LabelDeleted) EventType() eventlog.Type { return TypeLabelDeleted }

func (p LabelDeleted) check(d *Domain, ev eventlog.Event) error {
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Triage)
	if err != nil {
		return err
	}
	if a.rs.labels[fold(p.Label)] == nil {
		return fmt.Errorf("%w: label %q in %s", eventlog.ErrReference, p.Label, p.Repo)
	}
	return nil
}

func (p LabelDeleted) apply(d *Domain, _ eventlog.Event) {
	rs := d.state(p.Repo)
	delete(rs.labels, fold(p.Label))
	for _, is := range rs.issues {
		delete(is.labels, fold(p.Label))
	}
}

// MilestoneCreated is someone with triage defining a milestone. Its number is
// the repository's next milestone number.
type MilestoneCreated struct {
	Repo        string     `json:"repo"`
	Title       string     `json:"title"`
	Description string     `json:"description,omitempty"`
	DueOn       *time.Time `json:"due_on,omitempty"`
}

// EventType implements eventlog.Payload.
func (MilestoneCreated) EventType() eventlog.Type { return TypeMilestoneCreated }

func (p MilestoneCreated) check(d *Domain, ev eventlog.Event) error {
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Triage)
	if err != nil {
		return err
	}
	if p.Title == "" {
		return fmt.Errorf("%w: milestone with no title", eventlog.ErrInvalid)
	}
	if a.rs.milestoneTitled(p.Title) != 0 {
		return fmt.Errorf("%w: milestone %q in %s", eventlog.ErrExists, p.Title, p.Repo)
	}
	return requireWholeSecond(p.DueOn, "milestone due date")
}

// apply takes the repository's next milestone number, which only rises:
// deleting a milestone doesn't free its number (captured: issues-rest's
// second version's milestones are 3 and 4, after the first version deleted 2).
func (p MilestoneCreated) apply(d *Domain, _ eventlog.Event) {
	rs := d.state(p.Repo)
	rs.nextMilestone++
	rs.milestones[rs.nextMilestone] = &milestone{title: p.Title, state: MilestoneOpen}
}

// MilestoneChanged is someone with triage editing or closing a milestone.
type MilestoneChanged struct {
	Repo        string          `json:"repo"`
	Number      int             `json:"number"`
	Title       *string         `json:"title,omitempty"`
	Description *string         `json:"description,omitempty"`
	DueOn       *time.Time      `json:"due_on,omitempty"`
	State       *MilestoneState `json:"state,omitempty"`
}

// EventType implements eventlog.Payload.
func (MilestoneChanged) EventType() eventlog.Type { return TypeMilestoneChanged }

func (p MilestoneChanged) check(d *Domain, ev eventlog.Event) error {
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Triage)
	if err != nil {
		return err
	}
	m := a.rs.milestones[p.Number]
	if m == nil {
		return fmt.Errorf("%w: milestone %d in %s", eventlog.ErrReference, p.Number, p.Repo)
	}
	if p.Title == nil && p.Description == nil && p.DueOn == nil && p.State == nil {
		return fmt.Errorf("%w: changes nothing", eventlog.ErrInvalid)
	}
	if p.Title != nil && *p.Title == "" {
		return fmt.Errorf("%w: milestone with no title", eventlog.ErrInvalid)
	}
	if p.Title != nil {
		if other := a.rs.milestoneTitled(*p.Title); other != 0 && other != p.Number {
			return fmt.Errorf("%w: milestone %q in %s", eventlog.ErrExists, *p.Title, p.Repo)
		}
	}
	if p.State != nil && *p.State != MilestoneOpen && *p.State != MilestoneClosed {
		return fmt.Errorf("%w: milestone state %q (want open or closed)", eventlog.ErrInvalid, *p.State)
	}
	return requireWholeSecond(p.DueOn, "milestone due date")
}

func (p MilestoneChanged) apply(d *Domain, _ eventlog.Event) {
	m := d.state(p.Repo).milestones[p.Number]
	if p.State != nil {
		m.state = *p.State
	}
	if p.Title != nil {
		m.title = *p.Title
	}
}

// MilestoneDeleted is someone with triage deleting a milestone: every issue
// and pull request in it is taken out of it, and its number is not used
// again. GitHub's own 422 for a milestone filter naming it afterwards is the
// API's (captured: the issues capture, after pr-bumps deleted #1).
type MilestoneDeleted struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// EventType implements eventlog.Payload.
func (MilestoneDeleted) EventType() eventlog.Type { return TypeMilestoneDeleted }

func (p MilestoneDeleted) check(d *Domain, ev eventlog.Event) error {
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Triage)
	if err != nil {
		return err
	}
	if a.rs.milestones[p.Number] == nil {
		return fmt.Errorf("%w: milestone %d in %s", eventlog.ErrReference, p.Number, p.Repo)
	}
	return nil
}

func (p MilestoneDeleted) apply(d *Domain, _ eventlog.Event) {
	rs := d.state(p.Repo)
	delete(rs.milestones, p.Number)
	for _, is := range rs.issues {
		if is.milestone == p.Number {
			is.milestone = 0
		}
	}
}

// ReviewRuleSet is a repository admin setting what a branch requires of
// reviews. The twin models the count only, and whether a push dismisses
// approvals (docs/domain-pull-requests.md "Review decision"); the
// projection's reviews system reads it. A count of 0 keeps the rule for
// dismissing stale approvals but requires no review (believed).
type ReviewRuleSet struct {
	Repo              string `json:"repo"`
	Branch            string `json:"branch"`
	RequiredApprovals int    `json:"required_approving_review_count"`
	DismissStale      bool   `json:"dismiss_stale_reviews,omitempty"`
}

// EventType implements eventlog.Payload.
func (ReviewRuleSet) EventType() eventlog.Type { return TypeReviewRuleSet }

// maxRequiredApprovals is GitHub's cap on required approving reviews.
const maxRequiredApprovals = 6

func (p ReviewRuleSet) check(d *Domain, ev eventlog.Event) error {
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Admin)
	if err != nil {
		return err
	}
	if err := validBranch(p.Branch); err != nil {
		return err
	}
	if p.RequiredApprovals < 0 || p.RequiredApprovals > maxRequiredApprovals {
		return fmt.Errorf("%w: required approving reviews %d (want 0 to %d)", eventlog.ErrInvalid, p.RequiredApprovals, maxRequiredApprovals)
	}
	if _, ok := d.git(a.rs).Tip(p.Branch); !ok {
		return fmt.Errorf("%w: branch %q in %s", eventlog.ErrReference, p.Branch, p.Repo)
	}
	return nil
}

func (p ReviewRuleSet) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).rules[p.Branch] = ReviewRule{RequiredApprovals: p.RequiredApprovals, DismissStale: p.DismissStale}
}

// Person is the name, email and date of a commit's author or committer. A
// field left out is the default: the pushing actor's login and noreply
// address, and the event's time (for a committer, the author's).
type Person struct {
	Name  string `json:"name,omitempty"`
	Email string `json:"email,omitempty"`
	// Date keeps its zone, which is part of the commit's hash.
	Date *time.Time `json:"date,omitempty"`
}

// File is one file a commit writes or deletes. Content is text (UTF-8, which
// JSON carries exactly); any other bytes, such as an image, go in
// ContentBase64 instead, so a seed round-trips byte for byte.
type File struct {
	Path          string `json:"path"`
	Content       string `json:"content,omitempty"`
	ContentBase64 string `json:"content_base64,omitempty"`
	Delete        bool   `json:"delete,omitempty"`
	// Mode is git's mode for the file: "100755" (executable), "120000" (a
	// symlink, whose content is its target) or "160000" (a submodule, whose
	// content is the SHA of the commit it pins). Left out, a file keeps its
	// mode, and a new file is a regular one ("100644").
	Mode string `json:"mode,omitempty"`
}

// Bytes is the file's content.
func (f File) Bytes() string {
	if f.ContentBase64 == "" {
		return f.Content
	}
	b, err := base64.StdEncoding.DecodeString(f.ContentBase64)
	if err != nil {
		return "" // check refuses it, so this does not happen
	}
	return string(b)
}

func (f File) check(commit int) error {
	switch {
	case f.Content != "" && f.ContentBase64 != "":
		return fmt.Errorf("%w: commit %d: %s has both content and content_base64", eventlog.ErrInvalid, commit, f.Path)
	case !utf8.ValidString(f.Content):
		// encoding/json would replace the bytes, changing the commit's SHA.
		return fmt.Errorf("%w: commit %d: %s: content isn't UTF-8; give other bytes as content_base64", eventlog.ErrInvalid, commit, f.Path)
	}
	if _, err := base64.StdEncoding.DecodeString(f.ContentBase64); err != nil {
		return fmt.Errorf("%w: commit %d: %s: content_base64: %w", eventlog.ErrInvalid, commit, f.Path, err)
	}
	if m, ok := gitmodel.ParseMode(f.Mode); f.Mode != "" && (!ok || m == gitmodel.ModeTree || string(m) != f.Mode) {
		return fmt.Errorf("%w: commit %d: %s: mode %q isn't a file's (100644, 100755, 120000 or 160000)", eventlog.ErrInvalid, commit, f.Path, f.Mode)
	}
	return nil
}

// PushedCommit is one commit of a push: what git would record, with the
// files it changes (relative to the commit before it) carried as content,
// because changed files, patches and the positions of review comments are
// derived from it (docs/domain-pull-requests.md "Pull request").
type PushedCommit struct {
	Message string `json:"message"`
	// Author and Committer default to the pushing actor (their login and
	// noreply address) at the event's time; a committer left out is the author.
	Author    *Person `json:"author,omitempty"`
	Committer *Person `json:"committer,omitempty"`
	Files     []File  `json:"files,omitempty"`
}

// CommitsPushed is someone with write pushing commits to a branch, or a
// maintainer of a pull request's base pushing to its head branch in a fork
// that allows it (MaintainerCanModify; believed, from GitHub's docs). A push to
// an existing branch fast-forwards it. A new branch starts at the tip of From.
// A forced push resets an existing branch onto the tip of From (the twin's
// way of saying "rebased onto"). In a repository with no branches, the first
// push starts history with a parentless commit. Nothing can push to a new
// repository before GitHub finishes creating it (orgdomain.SetupTime).
//
// The dates are the commits' own, not the clock's: a commit pushed today can be
// years old. The projection sets the repository's pushed_at to the event's
// time, and recomputes the changed files, commits and outdated threads of
// every open pull request with this branch as its head, in this repository
// or, for a fork, in its network (whose base repositories fetch the head).
type CommitsPushed struct {
	Repo    string         `json:"repo"`
	Branch  string         `json:"branch"`
	From    string         `json:"from,omitempty"`
	Force   bool           `json:"force,omitempty"`
	Commits []PushedCommit `json:"commits"`
	// SHA and Objects are the verbatim form, a git push's (events_push.go):
	// the branch moves to SHA, made from the objects the client sent.
	SHA     string         `json:"sha,omitempty"`
	Objects []PushedObject `json:"objects,omitempty"`
}

// EventType implements eventlog.Payload.
func (CommitsPushed) EventType() eventlog.Type { return TypeCommitsPushed }

// Specs turns the pushed commits into what the git model plans, with the
// pushing actor's identity (its login and ID) for whatever the event leaves
// out. It is how both the domain and the projection read the payload.
func (p CommitsPushed) Specs(actor gitmodel.Identity, at time.Time) []gitmodel.CommitSpec {
	// A person left out is the fallback (the actor, or for a committer the
	// author); a person with a field left out takes that field from it.
	person := func(per *Person, fallback gitmodel.Signature) gitmodel.Signature {
		if per == nil {
			return fallback
		}
		out := fallback
		if per.Name != "" {
			out.Name = per.Name
		}
		if per.Email != "" {
			out.Email = per.Email
		}
		if per.Date != nil {
			out.When = *per.Date
		}
		return out
	}
	out := make([]gitmodel.CommitSpec, len(p.Commits))
	for i, c := range p.Commits {
		author := person(c.Author, gitmodel.Signature{Identity: actor, When: at})
		spec := gitmodel.CommitSpec{Message: c.Message, Author: author, Committer: person(c.Committer, author)}
		for _, f := range c.Files {
			spec.Changes = append(spec.Changes, gitmodel.Change{Path: f.Path, Content: f.Bytes(), Delete: f.Delete, Mode: gitmodel.Mode(f.Mode)})
		}
		out[i] = spec
	}
	return out
}

func (p CommitsPushed) check(d *Domain, ev eventlog.Event) error {
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Write)
	if errors.Is(err, eventlog.ErrNotAllowed) && d.maintainerMayPush(ev.Actor, p.Repo, p.Branch) {
		a, err = d.repoAccess(ev, p.Repo, orgdomain.Read)
	}
	if err != nil {
		return err
	}
	if err := validBranch(p.Branch); err != nil {
		return err
	}
	if p.SHA != "" {
		if err := p.checkPushed(d, a); err != nil {
			return err
		}
		return checkPushTime(ev, a, d.git(a.rs).Empty(), p.Repo, p.Branch)
	}
	if p.From != "" {
		if err := validBranch(p.From); err != nil {
			return err
		}
	}
	if len(p.Commits) == 0 {
		return fmt.Errorf("%w: a push of no commits", eventlog.ErrInvalid)
	}
	id, ok := d.org.AccountID(ev.Actor)
	if !ok {
		return fmt.Errorf("%w: %q has no account to push as", eventlog.ErrNotAllowed, ev.Actor)
	}
	if err := checkCommits(p.Commits); err != nil {
		return err
	}
	if _, err := d.git(a.rs).PlanPush(p.Branch, p.From, p.Force, p.Specs(ActorIdentity(ev.Actor, id), ev.At)); err != nil {
		return planError(err)
	}
	return checkPushTime(ev, a, d.git(a.rs).Empty(), p.Repo, p.Branch)
}

// checkPushTime is what any push to a repository must meet: not before GitHub
// set it up, and an empty one's first push to its default branch.
func checkPushTime(ev eventlog.Event, a access, empty bool, repo, branch string) error {
	if ev.At.Before(a.info.SetUpAt) {
		// GitHub answers the creation only once it has set the repository up
		// (captured 2026-12-02, new-repos: the response's Date is after its
		// pushed_at), so no push can come before; and one would be dated
		// before an auto_init repository's initial commit.
		return fmt.Errorf("%w: a push to %s at %s, before GitHub finishes creating it at %s (orgdomain.SetupTime)",
			eventlog.ErrInvalid, repo, ev.At.UTC().Format(time.RFC3339), a.info.SetUpAt.UTC().Format(time.RFC3339))
	}
	if a.info.Origin == nil && empty && branch != a.info.DefaultBranch {
		return fmt.Errorf("%w: the first push to empty %s must be to its default branch %q", eventlog.ErrInvalid, repo, a.info.DefaultBranch)
	}
	return nil
}

// checkCommits checks what a push's commits carry: a message, valid files and
// dates in whole seconds.
func checkCommits(commits []PushedCommit) error {
	for i, c := range commits {
		if c.Message == "" {
			return fmt.Errorf("%w: commit %d has no message", eventlog.ErrInvalid, i+1)
		}
		for _, f := range c.Files {
			if err := f.check(i + 1); err != nil {
				return err
			}
		}
		for _, per := range []*Person{c.Author, c.Committer} {
			if per != nil && per.Date != nil {
				if err := wholeSeconds(*per.Date, "commit date"); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (p CommitsPushed) apply(d *Domain, ev eventlog.Event) {
	if p.SHA != "" {
		p.applyPushed(d)
		return
	}
	rs := d.state(p.Repo)
	id, _ := d.org.AccountID(ev.Actor)
	store := d.git(rs)
	commits, err := store.PlanPush(p.Branch, p.From, p.Force, p.Specs(ActorIdentity(ev.Actor, id), ev.At))
	if err != nil {
		return // Check passed, so this does not happen
	}
	for _, c := range commits {
		store.Add(c)
	}
	store.SetBranch(p.Branch, commits[len(commits)-1].SHA)
	d.moveHead(p.Repo, p.Branch)
}

// moveHead is what a move of a repository's branch (a push to it, or a merge
// into it) does to the open pull requests whose head it is: a fork's head is
// fetched into the base again, and the approvals the move makes stale are
// dismissed, as the projection's reviews system dismisses them, so a
// review_dismissed of one is refused.
func (d *Domain) moveHead(repo, branch string) {
	for base, pr := range d.headPulls(repo, branch) {
		if pr.cross() {
			d.fetchHead(base, pr)
		}
		if !base.rules[pr.base].DismissStale {
			continue
		}
		for _, r := range pr.reviews {
			if r.state == Approved {
				r.dismissed = true
			}
		}
	}
}

// headPulls are the open pull requests whose head is a branch of a
// repository, with their base repositories: its own, and those whose head is
// in it as a fork. The order doesn't matter to what a caller does with them.
func (d *Domain) headPulls(repo, branch string) iter.Seq2[*repoState, *pull] {
	return func(yield func(*repoState, *pull) bool) {
		for rs, pr := range d.branchPulls(repo, branch) {
			if pr.state == Open && !yield(rs, pr) {
				return
			}
		}
	}
}

// branchPulls are headPulls in every state: the pull requests, open, closed
// or merged, whose head is a branch of a repository.
func (d *Domain) branchPulls(repo, branch string) iter.Seq2[*repoState, *pull] {
	info, _ := d.org.Repo(repo)
	return func(yield func(*repoState, *pull) bool) {
		for _, rs := range d.repos {
			if d.current(rs.fullName) != rs {
				continue // a deleted repository's entry
			}
			for _, pr := range rs.prs {
				if pr.head != branch {
					continue
				}
				own := !pr.cross() && rs.repoID == info.ID
				if (own || (pr.cross() && pr.headRepoID == info.ID)) && !yield(rs, pr) {
					return
				}
			}
		}
	}
}

// maintainerMayPush reports whether actor may push to a branch of a fork as a
// maintainer: an open pull request has it as its head, allows maintainers to
// modify it, and actor has write on its base (believed, from GitHub's docs on
// allowing changes to a pull request branch created from a fork).
func (d *Domain) maintainerMayPush(actor, fork, branch string) bool {
	for base, pr := range d.headPulls(fork, branch) {
		if perm, _ := d.org.Permission(actor, base.fullName); pr.cross() && pr.maintainerCanModify && perm.AtLeast(orgdomain.Write) {
			return true
		}
	}
	return false
}

// planError sorts a git model error into the log's classes.
func planError(err error) error {
	return fmt.Errorf("%w: %w", eventlog.ErrInvalid, err)
}
