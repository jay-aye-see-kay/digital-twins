package story

import (
	"encoding/base64"
	"time"
	"unicode/utf8"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// RepoRef is an existing repository, for the pull request work in it: pushing
// commits, defining labels, milestones and review rules, and opening or
// finding pull requests. Get one from World.Repo. Its actor is who acts for
// its steps (By); a push or a label is by someone with the right permission,
// so there is no default.
type RepoRef struct {
	w     *World
	name  string
	actor string
}

// Repo refers to an existing repository by "owner/name", to work on its pull
// requests: w.Repo("acme/api").PR(42).By("alice").Review(...). Nothing is
// checked until a step is taken, and then by its check, so a misspelt repository fails the story
// with the check's own error.
func (w *World) Repo(fullName string) *RepoRef { return &RepoRef{w: w, name: fullName} }

// FullName is "owner/name".
func (r *RepoRef) FullName() string { return r.name }

// By sets who acts for the repository's later steps.
func (r *RepoRef) By(actor string) *RepoRef {
	r.actor = actor
	return r
}

// At sets the time of the next event.
func (r *RepoRef) At(t time.Time) *RepoRef {
	r.w.settle()
	r.w.setCursor(t)
	return r
}

// Label defines a label (someone with triage). A colour of "" is GitHub's
// grey. A new repository already has GitHub's default labels
// (prdomain.DefaultLabels).
func (r *RepoRef) Label(name, color, description string) *RepoRef {
	r.w.settle()
	r.w.emit(r.actor, prdomain.LabelCreated{Repo: r.name, Name: name, Color: color, Description: description})
	return r
}

// RenameLabel changes a label's name.
func (r *RepoRef) RenameLabel(label, name string) *RepoRef {
	r.w.settle()
	r.w.emit(r.actor, prdomain.LabelChanged{Repo: r.name, Label: label, Name: &name})
	return r
}

// DeleteLabel deletes a label, which every pull request carrying it loses.
func (r *RepoRef) DeleteLabel(label string) *RepoRef {
	r.w.settle()
	r.w.emit(r.actor, prdomain.LabelDeleted{Repo: r.name, Label: label})
	return r
}

// Delete deletes the repository (a repository admin), with everything in it.
func (r *RepoRef) Delete() {
	r.w.settle()
	r.w.emit(r.actor, orgdomain.RepoDeleted{Repo: r.name})
}

// Milestone defines a milestone and returns it. Its number is the
// repository's next.
func (r *RepoRef) Milestone(title string) *Milestone {
	r.w.settle()
	number := 1
	for _, ev := range r.w.line.Events() {
		if p, ok := ev.Payload.(prdomain.MilestoneCreated); ok && sameRepo(p.Repo, r.name) {
			number++
		}
	}
	r.w.emit(r.actor, prdomain.MilestoneCreated{Repo: r.name, Title: title})
	return &Milestone{repo: r, number: number}
}

// Milestone is a milestone of a repository.
type Milestone struct {
	repo   *RepoRef
	number int
}

// Number is the milestone's number in its repository.
func (m *Milestone) Number() int { return m.number }

// Close closes the milestone.
func (m *Milestone) Close() *Milestone {
	m.repo.w.settle()
	closed := prdomain.MilestoneClosed
	m.repo.w.emit(m.repo.actor, prdomain.MilestoneChanged{Repo: m.repo.name, Number: m.number, State: &closed})
	return m
}

// Delete deletes the milestone, which every issue and pull request in it
// leaves. Its number isn't used again.
func (m *Milestone) Delete() {
	m.repo.DeleteMilestone(m.number)
}

// DeleteMilestone deletes the milestone of that number.
func (r *RepoRef) DeleteMilestone(number int) *RepoRef {
	r.w.settle()
	r.w.emit(r.actor, prdomain.MilestoneDeleted{Repo: r.name, Number: number})
	return r
}

// RequireReviews sets what a branch requires of reviews (a repository
// admin): the number of approvals, and whether a push dismisses them. None
// and not dismissing asks for nothing, not for a pull request without
// approvals (Protect says that). What else the branch's rule asks stays, and a
// rule left asking for nothing is deleted. The branch may be any pattern.
func (r *RepoRef) RequireReviews(branch string, approvals int, dismissStale bool) *RepoRef {
	return r.changeRule(branch, func(rule *prdomain.ProtectionRule) {
		if approvals == 0 && !dismissStale {
			rule.Reviews = nil
			return
		}
		var reviews prdomain.ReviewRule // its own, as an event has the one before
		if rule.Reviews != nil {
			reviews = *rule.Reviews
		}
		reviews.Approvals, reviews.DismissStale = approvals, dismissStale
		rule.Reviews = &reviews
	})
}

// RequireChecks sets the status checks a branch requires (a repository
// admin, card 144): each a status context or check run name, optionally an
// App's, and whether the branch must be up to date (strict). None and not
// strict asks for no checks. What else the rule asks stays, as for
// RequireReviews.
func (r *RepoRef) RequireChecks(branch string, strict bool, checks ...prdomain.RequiredCheck) *RepoRef {
	return r.changeRule(branch, func(rule *prdomain.ProtectionRule) {
		rule.Checks = nil
		if len(checks) > 0 || strict {
			rule.Checks = &prdomain.ChecksRule{Strict: strict, Required: checks}
		}
	})
}

// Protect sets the whole rule for a pattern, a branch's name or a wildcard (a
// repository admin, card 166): it is made, or edited if there is one.
func (r *RepoRef) Protect(pattern string, rule prdomain.ProtectionRule) *RepoRef {
	if _, there, ok := r.rule(pattern); ok {
		r.setRule(pattern, there, rule)
	}
	return r
}

// Unprotect deletes the rule for a pattern.
func (r *RepoRef) Unprotect(pattern string) *RepoRef {
	r.w.settle()
	r.w.emit(r.actor, prdomain.BranchProtectionRuleDeleted{Repo: r.name, Pattern: pattern})
	return r
}

// changeRule makes the one event that changes the rule for a pattern: created,
// edited with everything it asks as it stands after, or deleted when that is
// nothing.
func (r *RepoRef) changeRule(pattern string, change func(*prdomain.ProtectionRule)) *RepoRef {
	rule, there, ok := r.rule(pattern)
	if !ok {
		return r
	}
	change(&rule)
	if rule == (prdomain.ProtectionRule{}) {
		return r.Unprotect(pattern)
	}
	r.setRule(pattern, there, rule)
	return r
}

func (r *RepoRef) setRule(pattern string, there bool, rule prdomain.ProtectionRule) {
	if there {
		r.w.emit(r.actor, prdomain.BranchProtectionRuleEdited{Repo: r.name, Pattern: pattern, Rule: rule})
		return
	}
	r.w.emit(r.actor, prdomain.BranchProtectionRuleCreated{Repo: r.name, Pattern: pattern, Rule: rule})
}

// rule is the rule for a pattern as the story last told it, and whether there is one; ok is
// false once the story has failed.
func (r *RepoRef) rule(pattern string) (rule prdomain.ProtectionRule, there, ok bool) {
	r.w.settle()
	for _, ev := range r.w.line.Events() {
		switch p := ev.Payload.(type) {
		case prdomain.BranchProtectionRuleCreated:
			if sameRepo(p.Repo, r.name) && p.Pattern == pattern {
				rule, there = p.Rule, true
			}
		case prdomain.BranchProtectionRuleEdited:
			if sameRepo(p.Repo, r.name) && p.Pattern == pattern {
				rule, there = p.Rule, p.NewPattern == ""
			}
			if sameRepo(p.Repo, r.name) && p.NewPattern == pattern {
				rule, there = p.Rule, true
			}
		case prdomain.BranchProtectionRuleDeleted:
			if sameRepo(p.Repo, r.name) && p.Pattern == pattern {
				rule, there = prdomain.ProtectionRule{}, false
			}
		}
	}
	return rule.Kept(), there, r.w.ok()
}

func sameRepo(a, b string) bool { return orgdomain.Fold(a) == orgdomain.Fold(b) }

// Branch is a branch of a repository, to push commits to.
type Branch struct {
	repo  *RepoRef
	name  string
	from  string
	force bool
	actor string
}

// Branch refers to a branch. A new branch starts at the tip of From; one that
// exists is fast-forwarded by Push.
func (r *RepoRef) Branch(name string) *Branch { return &Branch{repo: r, name: name, actor: r.actor} }

// From says which branch a new branch starts from, or a forced push resets
// onto.
func (b *Branch) From(branch string) *Branch {
	b.from = branch
	return b
}

// Force makes the next push a forced one: the branch is reset onto the tip of
// From and the commits pushed replace what it held.
func (b *Branch) Force() *Branch {
	b.force = true
	return b
}

// By sets who pushes.
func (b *Branch) By(actor string) *Branch {
	b.actor = actor
	return b
}

// At sets the time of the push.
func (b *Branch) At(t time.Time) *Branch {
	b.repo.w.settle()
	b.repo.w.setCursor(t)
	return b
}

// Push pushes commits to the branch, as one event. After it the branch exists,
// so From and Force are spent.
func (b *Branch) Push(commits ...*CommitSpec) *Branch {
	b.repo.w.settle()
	p := prdomain.CommitsPushed{Repo: b.repo.name, Branch: b.name, From: b.from, Force: b.force}
	for _, c := range commits {
		p.Commits = append(p.Commits, c.c)
	}
	b.repo.w.emit(b.actor, p)
	b.from, b.force = "", false
	return b
}

// CommitSpec describes one commit of a push.
type CommitSpec struct{ c prdomain.PushedCommit }

// Commit starts a commit with a message. Add its changes with File and
// Delete. It is authored and committed by the pushing actor at the time of the
// push unless it says otherwise.
func Commit(message string) *CommitSpec {
	return &CommitSpec{c: prdomain.PushedCommit{Message: message}}
}

// File writes a file in the commit.
func (c *CommitSpec) File(path, content string) *CommitSpec {
	c.c.Files = append(c.c.Files, prdomain.File{Path: path, Content: content})
	return c
}

// Binary writes a file of any bytes (an image, say) in the commit, carried
// base64-encoded when it isn't UTF-8 text.
func (c *CommitSpec) Binary(path string, content []byte) *CommitSpec {
	f := prdomain.File{Path: path, Content: string(content)}
	if !utf8.Valid(content) {
		f = prdomain.File{Path: path, ContentBase64: base64.StdEncoding.EncodeToString(content)}
	}
	c.c.Files = append(c.c.Files, f)
	return c
}

// Executable writes a file with git's executable mode (100755).
func (c *CommitSpec) Executable(path, content string) *CommitSpec {
	c.c.Files = append(c.c.Files, prdomain.File{Path: path, Content: content, Mode: string(gitmodel.ModeExec)})
	return c
}

// Symlink writes a symbolic link to target (git's mode 120000).
func (c *CommitSpec) Symlink(path, target string) *CommitSpec {
	c.c.Files = append(c.c.Files, prdomain.File{Path: path, Content: target, Mode: string(gitmodel.ModeSymlink)})
	return c
}

// Submodule pins a submodule at path to a commit (git's mode 160000).
func (c *CommitSpec) Submodule(path, sha string) *CommitSpec {
	c.c.Files = append(c.c.Files, prdomain.File{Path: path, Content: sha, Mode: string(gitmodel.ModeGitlink)})
	return c
}

// Delete removes a file in the commit.
func (c *CommitSpec) Delete(path string) *CommitSpec {
	c.c.Files = append(c.c.Files, prdomain.File{Path: path, Delete: true})
	return c
}

// Pushed is the commit as the event carries it, for a test that appends
// commits_pushed itself.
func (c *CommitSpec) Pushed() prdomain.PushedCommit { return c.c }

func (c *CommitSpec) author() *prdomain.Person {
	if c.c.Author == nil {
		c.c.Author = &prdomain.Person{}
	}
	return c.c.Author
}

func (c *CommitSpec) committer() *prdomain.Person {
	if c.c.Committer == nil {
		c.c.Committer = &prdomain.Person{}
	}
	return c.c.Committer
}

// AuthoredBy sets the author's name and email, for someone who isn't the
// pushing actor or an email that maps to no account.
func (c *CommitSpec) AuthoredBy(name, email string) *CommitSpec {
	a := c.author()
	a.Name, a.Email = name, email
	return c
}

// AuthoredAt sets the author date, which is the commit's own and may be
// years before the push.
func (c *CommitSpec) AuthoredAt(t time.Time) *CommitSpec {
	c.author().Date = &t
	return c
}

// CommittedBy sets the committer's name and email.
func (c *CommitSpec) CommittedBy(name, email string) *CommitSpec {
	a := c.committer()
	a.Name, a.Email = name, email
	return c
}

// CommittedAt sets the committer date.
func (c *CommitSpec) CommittedAt(t time.Time) *CommitSpec {
	c.committer().Date = &t
	return c
}

// OpenPR opens a pull request in the repository, by author, from a branch
// into another. Describe it straight away (Head, Base, Body, AsDraft); it
// is opened at the next step, and the author acts for its later steps.
func (r *RepoRef) OpenPR(author, title string) *PR {
	pr := &PR{w: r.w, repo: r.name, actor: author, opened: prdomain.PROpened{Repo: r.name, Title: title, Base: "main"}}
	r.w.stage(pr)
	return pr
}

// PR refers to an existing pull request by number. It has no default actor:
// say who acts with By.
func (r *RepoRef) PR(number int) *PR {
	r.w.settle()
	return &PR{w: r.w, repo: r.name, number: number, actor: r.actor, created: true}
}

// PR is a pull request in the story. Until the next step an opened one is only
// being described; after that it exists and steps are events.
type PR struct {
	w       *World
	repo    string
	number  int
	actor   string
	opened  prdomain.PROpened
	created bool
}

func (p *PR) create() {
	p.number = p.w.nextNumber(p.repo)
	p.w.emit(p.actor, p.opened)
	p.created = true
}

// nextNumber is the number the repository's next issue or pull request
// takes: they share one counter.
func (w *World) nextNumber(repo string) (n int) {
	w.ask(func(db projection.DB) error {
		db.Get(`SELECT coalesce(max(number), 0) + 1 FROM (SELECT number FROM issues WHERE repo_id = (SELECT id FROM repos WHERE full_name_key = ?1)
			UNION ALL SELECT number FROM gone_issues WHERE repo_id = (SELECT id FROM repos WHERE full_name_key = ?1))`, []any{orgdomain.Fold(repo)}, &n)
		return nil
	})
	return n
}

// Number is the pull request's number in its repository. For one just opened
// it is the repository's next, and reading it opens the pull request.
func (p *PR) Number() int {
	p.w.settle()
	return p.number
}

// Repo is the pull request's repository, "owner/name".
func (p *PR) Repo() string { return p.repo }

// Head sets the branch the pull request is opened from. It must come before
// anything else happens after the opening.
func (p *PR) Head(branch string) *PR {
	if p.w.staged(p, "PR.Head") {
		p.opened.Head = branch
	}
	return p
}

// HeadIn puts the head branch in a fork ("owner/name") of the repository's
// network: a pull request from a fork. Like Head, it must come before
// anything else happens after the opening.
func (p *PR) HeadIn(fork string) *PR {
	if p.w.staged(p, "PR.HeadIn") {
		p.opened.HeadRepo = fork
	}
	return p
}

// MaintainerCanModify lets the base's maintainers push to the head branch
// in its fork.
func (p *PR) MaintainerCanModify() *PR {
	if p.w.staged(p, "PR.MaintainerCanModify") {
		p.opened.MaintainerCanModify = true
	}
	return p
}

// Base sets the branch the pull request is opened into (main by default).
func (p *PR) Base(branch string) *PR {
	if p.w.staged(p, "PR.Base") {
		p.opened.Base = branch
	}
	return p
}

// Body sets the description the pull request is opened with.
func (p *PR) Body(body string) *PR {
	if p.w.staged(p, "PR.Body") {
		p.opened.Body = body
	}
	return p
}

// AsDraft opens the pull request as a draft. To convert an open one, use
// ConvertToDraft.
func (p *PR) AsDraft() *PR {
	if p.w.staged(p, "PR.AsDraft") {
		p.opened.Draft = true
	}
	return p
}

// By says who acts for the pull request's events from now on. For one that is
// still being described it sets who opens it; for one that exists it returns
// a handle acting as someone else and leaves this one as it was, so
// pr.By("bob").Comment(...) doesn't change who a review handle taken earlier
// acts as.
func (p *PR) By(actor string) *PR {
	if p.w.pending == creation(p) {
		p.actor = actor
		return p
	}
	cp := *p
	cp.actor = actor
	return &cp
}

// At sets the time of the next event, the opening if it is still waiting.
func (p *PR) At(t time.Time) *PR {
	p.w.setCursor(t)
	return p
}

// Edit changes the title, body or base branch; each pointer that is set
// changes.
func (p *PR) Edit(title, body, base *string) *PR {
	p.w.settle()
	p.w.emit(p.actor, prdomain.PREdited{Repo: p.repo, Number: p.number, Title: title, Body: body, Base: base})
	return p
}

// Close closes the pull request without merging it.
func (p *PR) Close() *PR {
	p.w.settle()
	p.w.emit(p.actor, prdomain.PRClosed{Repo: p.repo, Number: p.number})
	return p
}

// Reopen reopens a closed pull request.
func (p *PR) Reopen() *PR {
	p.w.settle()
	p.w.emit(p.actor, prdomain.PRReopened{Repo: p.repo, Number: p.number})
	return p
}

// Merge merges the pull request by the method: gitmodel.MergeCommit,
// Squash or Rebase.
func (p *PR) Merge(method gitmodel.MergeMethod) *PR {
	return p.MergeAs(prdomain.PRMerged{Method: method})
}

// MergeAs merges the pull request as the event says (its method, and the
// commit title, message or expected head SHA a merge may give); its
// repository and number are the pull request's.
func (p *PR) MergeAs(m prdomain.PRMerged) *PR {
	p.w.settle()
	m.Repo, m.Number = p.repo, p.number
	p.w.emit(p.actor, m)
	return p
}

// EnableAutoMerge asks for the merge by the method once the base's rule allows it.
// The story gets the merge itself when an event later in it does.
func (p *PR) EnableAutoMerge(method gitmodel.MergeMethod) *PR {
	return p.EnableAutoMergeAs(prdomain.AutoMergeEnabled{Method: method})
}

// EnableAutoMergeAs is EnableAutoMerge with the commit's title and message too, as
// the event says them.
func (p *PR) EnableAutoMergeAs(m prdomain.AutoMergeEnabled) *PR {
	p.w.settle()
	m.Repo, m.Number = p.repo, p.number
	p.w.emit(p.actor, m)
	return p
}

// DisableAutoMerge withdraws it.
func (p *PR) DisableAutoMerge() *PR {
	p.w.settle()
	p.w.emit(p.actor, prdomain.AutoMergeDisabled{Repo: p.repo, Number: p.number})
	return p
}

// Ready marks a draft ready for review.
func (p *PR) Ready() *PR {
	p.w.settle()
	p.w.emit(p.actor, prdomain.PRReadyForReview{Repo: p.repo, Number: p.number})
	return p
}

// ConvertToDraft converts the pull request back to a draft.
func (p *PR) ConvertToDraft() *PR {
	p.w.settle()
	p.w.emit(p.actor, prdomain.PRConvertedToDraft{Repo: p.repo, Number: p.number})
	return p
}

// Label adds a label that exists.
func (p *PR) Label(name string) *PR {
	p.w.settle()
	p.w.emit(p.actor, prdomain.IssueLabeled{Repo: p.repo, Number: p.number, Label: name})
	return p
}

// Unlabel removes a label.
func (p *PR) Unlabel(name string) *PR {
	p.w.settle()
	p.w.emit(p.actor, prdomain.IssueUnlabeled{Repo: p.repo, Number: p.number, Label: name})
	return p
}

// Milestone puts the pull request in a milestone, by number.
func (p *PR) Milestone(number int) *PR {
	p.w.settle()
	p.w.emit(p.actor, prdomain.IssueMilestoned{Repo: p.repo, Number: p.number, Milestone: number})
	return p
}

// Demilestone takes the pull request out of its milestone.
func (p *PR) Demilestone() *PR {
	p.w.settle()
	p.w.emit(p.actor, prdomain.IssueDemilestoned{Repo: p.repo, Number: p.number})
	return p
}

// Assign assigns a user.
func (p *PR) Assign(user string) *PR {
	p.w.settle()
	p.w.emit(p.actor, prdomain.IssueAssigned{Repo: p.repo, Number: p.number, User: user})
	return p
}

// Unassign removes an assignee.
func (p *PR) Unassign(user string) *PR {
	p.w.settle()
	p.w.emit(p.actor, prdomain.IssueUnassigned{Repo: p.repo, Number: p.number, User: user})
	return p
}

// RequestReview asks a user to review.
func (p *PR) RequestReview(user string) *PR {
	p.w.settle()
	p.w.emit(p.actor, prdomain.PRReviewRequested{Repo: p.repo, Number: p.number, Reviewer: user})
	return p
}

// WithdrawReviewRequest removes a review request.
func (p *PR) WithdrawReviewRequest(user string) *PR {
	p.w.settle()
	p.w.emit(p.actor, prdomain.PRReviewRequestRemoved{Repo: p.repo, Number: p.number, Reviewer: user})
	return p
}

// Lock locks the conversation, with a reason or "".
func (p *PR) Lock(reason prdomain.LockReason) *PR {
	p.w.settle()
	p.w.emit(p.actor, prdomain.IssueLocked{Repo: p.repo, Number: p.number, Reason: reason})
	return p
}

// Unlock unlocks the conversation.
func (p *PR) Unlock() *PR {
	p.w.settle()
	p.w.emit(p.actor, prdomain.IssueUnlocked{Repo: p.repo, Number: p.number})
	return p
}

// DeleteHeadBranch deletes the pull request's head branch.
func (p *PR) DeleteHeadBranch() *PR {
	p.w.settle()
	p.w.emit(p.actor, prdomain.HeadRefDeleted{Repo: p.repo, Number: p.number})
	return p
}

// IssueComment is a comment in an issue's or a pull request's conversation.
type IssueComment struct {
	w      *World
	repo   string
	number int
	actor  string
	id     int64
}

// ID is the comment's database ID: the sequence of the event that made it.
func (c *IssueComment) ID() int64 { return c.id }

// Comment posts a comment in the conversation.
func (p *PR) Comment(body string) *IssueComment {
	p.w.settle() // a staged pull request gets its number here
	return comment(p.w, p.actor, p.repo, p.number, body)
}

func comment(w *World, actor, repo string, number int, body string) *IssueComment {
	w.settle()
	ev := w.emitEvent(actor, prdomain.IssueCommentPosted{Repo: repo, Number: number, Body: body})
	return &IssueComment{w: w, repo: repo, number: number, actor: actor, id: ev.Seq}
}

// By returns the comment as seen by someone else, who then acts on it.
func (c *IssueComment) By(actor string) *IssueComment {
	cp := *c
	cp.actor = actor
	return &cp
}

// Edit changes the comment's body, as the comment handle's actor.
func (c *IssueComment) Edit(body string) *IssueComment {
	c.w.settle()
	c.w.emit(c.actor, prdomain.IssueCommentEdited{Repo: c.repo, Number: c.number, Comment: c.id, Body: body})
	return c
}

// Delete removes the comment.
func (c *IssueComment) Delete() {
	c.w.settle()
	c.w.emit(c.actor, prdomain.IssueCommentDeleted{Repo: c.repo, Number: c.number, Comment: c.id})
}

// Pin pins the comment to its issue or pull request (card 094).
func (c *IssueComment) Pin() *IssueComment {
	c.w.settle()
	c.w.emit(c.actor, prdomain.IssueCommentPinned{Repo: c.repo, Number: c.number, Comment: c.id})
	return c
}

// Unpin unpins the comment.
func (c *IssueComment) Unpin() *IssueComment {
	c.w.settle()
	c.w.emit(c.actor, prdomain.IssueCommentUnpinned{Repo: c.repo, Number: c.number, Comment: c.id})
	return c
}

// Minimize hides the comment behind a classifier.
func (c *IssueComment) Minimize(why prdomain.Classifier) *IssueComment {
	c.w.settle()
	c.w.emit(c.actor, prdomain.CommentMinimized{Repo: c.repo, Number: c.number, Comment: c.id, Classifier: why})
	return c
}

// Unminimize shows the comment again.
func (c *IssueComment) Unminimize() *IssueComment {
	c.w.settle()
	c.w.emit(c.actor, prdomain.CommentUnminimized{Repo: c.repo, Number: c.number, Comment: c.id})
	return c
}

// React adds a reaction to the comment.
func (c *IssueComment) React(content prdomain.Content) *IssueComment {
	react(c.w, c.actor, c.repo, c.number, prdomain.OnIssueComment, c.id, content)
	return c
}

// Inline is a comment of a review on a new thread at a line of a file (on the
// new side of the diff; use Left for the old).
func Inline(path string, line int, body string) prdomain.InlineComment {
	return prdomain.InlineComment{Path: path, Line: line, Body: body}
}

// InlineRange is Inline for a range of lines.
func InlineRange(path string, startLine, line int, body string) prdomain.InlineComment {
	return prdomain.InlineComment{Path: path, StartLine: startLine, Line: line, Body: body}
}

// InlineLeft is Inline on the old side of the diff.
func InlineLeft(path string, line int, body string) prdomain.InlineComment {
	return prdomain.InlineComment{Path: path, Line: line, Side: prdomain.Left, Body: body}
}

// FileComment is a comment of a review on a new thread about a whole file.
func FileComment(path, body string) prdomain.InlineComment {
	return prdomain.InlineComment{Path: path, SubjectType: prdomain.OnFile, Body: body}
}

// Review is a review: submitted, or pending until Submit.
type Review struct {
	pr       *PR
	id       int64
	comments int
}

// ID is the review's database ID: the sequence of the event that made it.
func (r *Review) ID() int64 { return r.id }

// Comment is the database ID of the i'th comment (from 0) of the review. The
// first comment of a new thread is also the thread's ID.
func (r *Review) Comment(i int) int64 { return ids.Child(r.id, i+1) }

// Review submits a review with a verdict, a body and inline comments.
func (p *PR) Review(state prdomain.ReviewState, body string, comments ...prdomain.InlineComment) *Review {
	p.w.settle()
	ev := p.w.emitEvent(p.actor, prdomain.ReviewSubmitted{Repo: p.repo, Number: p.number, State: state, Body: body, Comments: comments})
	return &Review{pr: p, id: ev.Seq, comments: len(comments)}
}

// StartReview starts a pending review, with an optional body and inline
// comments, that only its author sees until Submit.
func (p *PR) StartReview(body string, comments ...prdomain.InlineComment) *Review {
	p.w.settle()
	ev := p.w.emitEvent(p.actor, prdomain.ReviewStarted{Repo: p.repo, Number: p.number, Body: body, Comments: comments})
	return &Review{pr: p, id: ev.Seq, comments: len(comments)}
}

// Submit submits a pending review with a verdict; a body, if not empty,
// replaces the one it was started with.
func (r *Review) Submit(state prdomain.ReviewState, body string) *Review {
	r.pr.w.settle()
	r.pr.w.emit(r.pr.actor, prdomain.ReviewSubmitted{Repo: r.pr.repo, Number: r.pr.number, Review: r.id, State: state, Body: body})
	return r
}

// Add adds one comment to a pending review after it started (its author;
// card 122b): a new thread, or a reply (prdomain.InlineComment's ReplyTo) in
// a published thread. It returns the comment's database ID, which a new
// thread's is too.
func (r *Review) Add(c prdomain.InlineComment) int64 {
	r.pr.w.settle()
	ev := r.pr.w.emitEvent(r.pr.actor, prdomain.ReviewCommentDrafted{Repo: r.pr.repo, Number: r.pr.number, Review: r.id, Comment: c})
	return ids.Child(ev.Seq, 1)
}

// Delete deletes a pending review (its author).
func (r *Review) Delete() {
	r.pr.w.settle()
	r.pr.w.emit(r.pr.actor, prdomain.ReviewDeleted{Repo: r.pr.repo, Number: r.pr.number, Review: r.id})
}

// Approve submits an approving review.
func (p *PR) Approve(body string, comments ...prdomain.InlineComment) *Review {
	return p.Review(prdomain.Approved, body, comments...)
}

// RequestChanges submits a review that requests changes.
func (p *PR) RequestChanges(body string, comments ...prdomain.InlineComment) *Review {
	return p.Review(prdomain.ChangesRequested, body, comments...)
}

// ReviewComment submits a comment-only review.
func (p *PR) ReviewComment(body string, comments ...prdomain.InlineComment) *Review {
	return p.Review(prdomain.Commented, body, comments...)
}

// Reply answers in a thread, which GitHub makes a one-comment COMMENTED
// review. thread is the ID of any comment in it.
func (p *PR) Reply(thread int64, body string) *Review {
	return p.Review(prdomain.Commented, "", prdomain.InlineComment{ReplyTo: thread, Body: body})
}

// By returns the review as seen by someone else, who then acts on it (a
// dismissal is by someone with write, not by the reviewer).
func (r *Review) By(actor string) *Review {
	cp := *r
	cp.pr = r.pr.By(actor)
	return &cp
}

// Dismiss dismisses the review, with a message (someone with write).
func (r *Review) Dismiss(message string) *Review {
	r.pr.w.settle()
	r.pr.w.emit(r.pr.actor, prdomain.ReviewDismissed{Repo: r.pr.repo, Number: r.pr.number, Review: r.id, Message: message})
	return r
}

// Edit changes the review's body (its author).
func (r *Review) Edit(body string) *Review {
	r.pr.w.settle()
	r.pr.w.emit(r.pr.actor, prdomain.ReviewEdited{Repo: r.pr.repo, Number: r.pr.number, Review: r.id, Body: body})
	return r
}

// React adds a reaction to the review.
func (r *Review) React(content prdomain.Content) *Review {
	r.pr.react(prdomain.OnReview, r.id, content)
	return r
}

// Resolve resolves a thread (by its ID, its first comment's).
func (p *PR) Resolve(thread int64) *PR {
	p.w.settle()
	p.w.emit(p.actor, prdomain.ReviewThreadResolved{Repo: p.repo, Number: p.number, Thread: thread})
	return p
}

// Unresolve reopens a resolved thread.
func (p *PR) Unresolve(thread int64) *PR {
	p.w.settle()
	p.w.emit(p.actor, prdomain.ReviewThreadUnresolved{Repo: p.repo, Number: p.number, Thread: thread})
	return p
}

// EditReviewComment changes a review comment's body.
func (p *PR) EditReviewComment(comment int64, body string) *PR {
	p.w.settle()
	p.w.emit(p.actor, prdomain.ReviewCommentEdited{Repo: p.repo, Number: p.number, Comment: comment, Body: body})
	return p
}

// DeleteReviewComment removes a review comment.
func (p *PR) DeleteReviewComment(comment int64) *PR {
	p.w.settle()
	p.w.emit(p.actor, prdomain.ReviewCommentDeleted{Repo: p.repo, Number: p.number, Comment: comment})
	return p
}

// ViewFile marks a changed file viewed by the actor, at what it is at the
// head now (GraphQL's markFileAsViewed).
func (p *PR) ViewFile(path string) *PR {
	p.w.settle()
	p.w.emit(p.actor, prdomain.PRFileViewed{Repo: p.repo, Number: p.number, Path: path})
	return p
}

// UnviewFile takes back the actor's viewed mark on a changed file.
func (p *PR) UnviewFile(path string) *PR {
	p.w.settle()
	p.w.emit(p.actor, prdomain.PRFileUnviewed{Repo: p.repo, Number: p.number, Path: path})
	return p
}

// React adds a reaction to the pull request itself.
func (p *PR) React(content prdomain.Content) *PR {
	p.react(prdomain.OnIssue, 0, content)
	return p
}

// ReactToReviewComment adds a reaction to a review comment.
func (p *PR) ReactToReviewComment(comment int64, content prdomain.Content) *PR {
	p.react(prdomain.OnReviewComment, comment, content)
	return p
}

// Unreact takes the actor's reaction back from a subject (id is 0 for the
// pull request).
func (p *PR) Unreact(subject prdomain.Subject, id int64, content prdomain.Content) *PR {
	p.w.settle()
	p.w.emit(p.actor, prdomain.ReactionRemoved{Repo: p.repo, Number: p.number, Subject: subject, ID: id, Content: content})
	return p
}

func (p *PR) react(subject prdomain.Subject, id int64, content prdomain.Content) {
	p.w.settle()
	react(p.w, p.actor, p.repo, p.number, subject, id, content)
}

func react(w *World, actor, repo string, number int, subject prdomain.Subject, id int64, content prdomain.Content) {
	w.settle()
	w.emit(actor, prdomain.ReactionAdded{Repo: repo, Number: number, Subject: subject, ID: id, Content: content})
}
