package prdomain

import (
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// Branches renamed and merged (card 110, docs/domain-git.md#branches):
// REST's repos/rename-branch and repos/merge, and GraphQL's mergeBranch.
// A merge moves its base as a push does (BranchMove); a rename moves no
// commit. A rename moves what names the branch with it (card 135, from
// GitHub's docs "Renaming a branch", all believed): the default branch, the
// exact-name protection rule, the base of each open pull request (retarget.go) and
// the head of each open pull request from it; a closed or merged pull
// request keeps the old name.

// The branch event types.
const (
	TypeBranchRenamed  eventlog.Type = "branch_renamed"
	TypeBranchesMerged eventlog.Type = "branches_merged"
)

func branchPayloads() []eventlog.Payload {
	return []eventlog.Payload{BranchRenamed{}, BranchesMerged{}}
}

// Branch refusals, each wrapped beside the eventlog sentinel that classifies
// it, so an operation that words them apart can tell which.
var (
	// ErrBaseMissing is a merge into a branch that isn't there.
	ErrBaseMissing = errors.New("base does not exist")
	// ErrHeadMissing is a merge of a branch or commit that isn't there.
	ErrHeadMissing = errors.New("head does not exist")
	// ErrNothingToMerge is a merge whose head is already in the base's
	// history: GitHub answers 204 and makes nothing (captured git-rest 333).
	ErrNothingToMerge = errors.New("nothing to merge")
	// ErrBranchConflict is a merge whose three-way merge conflicts.
	ErrBranchConflict = errors.New("merge conflict")
	// ErrDefaultBranchNeedsAdmin is a rename of the default branch by someone
	// with write but not admin: GitHub's docs say it needs admin, and no
	// capture shows its answer.
	ErrDefaultBranchNeedsAdmin = errors.New("renaming the default branch needs admin")
	// ErrProtectedBranchNeedsAdmin is the same for a branch with a
	// protection rule, as the same docs say.
	ErrProtectedBranchNeedsAdmin = errors.New("renaming a protected branch needs admin")
)

// BranchRenamed is someone with write renaming a branch (GitHub's
// rename-branch). Its commit stays; the old name answers with a redirect to
// the new one (captured git-rest 657).
type BranchRenamed struct {
	Repo    string `json:"repo"`
	Branch  string `json:"branch"`
	NewName string `json:"new_name"`
}

// BranchesMerged is someone with write (an App with contents:write) merging a
// branch or a commit into a branch (GitHub's merges endpoint): a merge commit with parents the base's
// tip and the head, authored by the merger and committed by GitHub, whose
// message is CommitMessage or "Merge <head> into <base>" (captured git-rest
// 337 and 660). GitHub makes a merge commit even when the base could fast
// forward (captured 337).
type BranchesMerged struct {
	Repo          string `json:"repo"`
	Base          string `json:"base"`
	Head          string `json:"head"`
	CommitMessage string `json:"commit_message,omitempty"`
}

// EventType implements eventlog.Payload.
func (BranchRenamed) EventType() eventlog.Type { return TypeBranchRenamed }

// EventType implements eventlog.Payload.
func (BranchesMerged) EventType() eventlog.Type { return TypeBranchesMerged }

// MovedBranch implements BranchMove: the base, at the merge commit.
func (p BranchesMerged) MovedBranch() (repo, branch string) { return p.Repo, p.Base }

func (p BranchRenamed) check(d *Domain, ev eventlog.Event) error {
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Write)
	if err != nil {
		return err
	}
	store := d.git(a.rs)
	tip, ok := store.Tip(p.Branch)
	if !ok {
		return fmt.Errorf("%w: branch %q in %s", eventlog.ErrReference, p.Branch, p.Repo)
	}
	if err := validBranch(p.NewName); err != nil {
		return err
	}
	if _, ok := store.Tip(p.NewName); ok {
		return fmt.Errorf("%w: branch %q in %s", eventlog.ErrExists, p.NewName, p.Repo)
	}
	if p.Branch == a.info.DefaultBranch && !a.perm.AtLeast(orgdomain.Admin) {
		return fmt.Errorf("%w: %w: %q has %s on %s", eventlog.ErrNotAllowed, ErrDefaultBranchNeedsAdmin, ev.Actor, a.perm, p.Repo)
	}
	if err := d.queueHoldsDeletion(a, p.Branch, "renaming"); err != nil {
		return err
	}
	if d.awaitsAutoMerge(a.rs, p.Branch) {
		if err := d.noAutoMergeInto(a.rs, p.NewName); err != nil {
			return err
		}
	}
	if a.rs.protected(p.Branch) && !a.perm.AtLeast(orgdomain.Admin) {
		return fmt.Errorf("%w: %w: %q has %s on %s", eventlog.ErrNotAllowed, ErrProtectedBranchNeedsAdmin, ev.Actor, a.perm, p.Repo)
	}
	// It moves no commit, but what a lock, which is protection's alone, does to
	// it isn't documented.
	for _, l := range d.layers(a.rs, p.Branch) {
		if !l.Rule.Lock {
			continue
		}
		if err := (Merging{By: d.ruleActor(ev, a)}).held(l, BlockLock, unmodelledRule("renaming a locked branch")); err != nil {
			return err
		}
	}
	if other, ok := store.RefConflict(gitmodel.HeadsPrefix + p.NewName); ok && other != gitmodel.HeadsPrefix+p.Branch {
		return fmt.Errorf("%w: %w: %s beside %s", eventlog.ErrInvalid, ErrRefConflict, p.NewName, other)
	}
	// A rule can be for a branch that isn't there. Renaming onto a name with
	// its own would inherit or replace it, which the twin doesn't model. A
	// wildcard that matches the new name just applies to it.
	if a.rs.ruleFor(p.NewName) != nil {
		return fmt.Errorf("%w: %w: renaming onto branch name %q with an existing protection rule", eventlog.ErrInvalid, ErrRefUnmodelled, p.NewName)
	}
	if rule := a.rs.ruleFor(p.Branch); rule != nil { // its queue goes along
		if err := d.checkRuleQueue(a.rs, p.NewName, rule.set.MergeQueue, nil); err != nil {
			return err
		}
	}
	// Someone who isn't an admin renames only a branch without a rule, so none
	// moves with it: the new name's is a wildcard.
	if err := d.renameUnderRuleset(ev, a, p); err != nil {
		return err
	}
	return d.checkCreation(ev, a, store, p.NewName, tip.SHA)
}

// renameUnderRuleset refuses by name the renaming of a branch that a ruleset
// holds, or onto a name that one does, by anyone who doesn't always get past it
// (R9). A condition that names a branch stays as it was written.
func (d *Domain) renameUnderRuleset(ev eventlog.Event, a access, p BranchRenamed) error {
	actor := d.ruleActor(ev, a)
	for _, name := range []string{p.Branch, p.NewName} {
		for _, l := range d.layers(a.rs, name) {
			if l.Ruleset != nil && WhoPasses(actor, l, BlockUpdate, false) != Skipped {
				return unmodelledRuleset("renaming %q to %q, where the ruleset %q matches %q (R9)", p.Branch, p.NewName, l.Source.Name, name)
			}
		}
	}
	return nil
}

// apply moves the branch and what names it. The commit stays, so a pull
// request retargeted spans what it did and needs no base change's check
// (checkRetarget): only its base's name changes.
func (p BranchRenamed) apply(d *Domain, _ eventlog.Event) {
	rs := d.state(p.Repo)
	g := d.git(rs)
	tip, _ := g.Tip(p.Branch)
	g.DeleteBranch(p.Branch)
	g.SetBranch(p.NewName, tip.SHA)
	rs.movers[p.NewName] = rs.movers[p.Branch]
	delete(rs.movers, p.Branch)
	d.org.BranchRenamed(p.Repo, p.Branch, p.NewName)
	if rule := rs.ruleFor(p.Branch); rule != nil {
		rule.pattern = p.NewName // the one that names it: no branch is called a wildcard
	}
	rs.retarget(p.Branch, p.NewName)
	var heads []*pull
	for _, pr := range d.headPulls(p.Repo, p.Branch) {
		heads = append(heads, pr)
	}
	for _, pr := range heads {
		pr.head = p.NewName
	}
}

func (p BranchesMerged) check(d *Domain, ev eventlog.Event) error {
	a, err := d.pushAccess(ev, p.Repo)
	if err != nil {
		return err
	}
	c, err := d.planBranchMerge(a.rs, p, ev)
	if err != nil {
		return err
	}
	return d.checkMove(ev, a, d.git(a.rs), p.Base, c.SHA, c)
}

func (p BranchesMerged) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	c, err := d.planBranchMerge(rs, p, ev)
	if err != nil {
		return // Check passed, so this does not happen
	}
	g := d.git(rs)
	g.Add(c)
	g.SetBranch(p.Base, c.SHA)
	d.moveHead(ev, p.Repo, p.Base)
}

// planBranchMerge is the merge commit a merge makes, for check and apply.
func (d *Domain) planBranchMerge(rs *repoState, p BranchesMerged, ev eventlog.Event) (*gitmodel.Commit, error) {
	merger, ok := d.org.AccountID(ev.Actor)
	if !ok {
		return nil, fmt.Errorf("%w: %q has no account to merge as", eventlog.ErrNotAllowed, ev.Actor)
	}
	return PlanBranchMerge(d.git(rs), p, ActorIdentity(ev.Actor, merger), ev)
}

// PlanBranchMerge is the merge commit merging p.Head into p.Base makes, or
// the refusal: a base or head that isn't there (ErrReference), a head
// already in the base (ErrNothingToMerge) or a conflict
// (ErrBranchConflict). The domain and the projection both call it, so the
// merge makes the same commit in each. believed: the base is checked before
// the head.
func PlanBranchMerge(g *gitmodel.Store, p BranchesMerged, merger gitmodel.Identity, ev eventlog.Event) (*gitmodel.Commit, error) {
	base, ok := g.Tip(p.Base)
	if !ok {
		return nil, fmt.Errorf("%w: %w: %q in %s", eventlog.ErrReference, ErrBaseMissing, p.Base, p.Repo)
	}
	head, ok := resolveCommit(g, p.Head)
	if !ok {
		return nil, fmt.Errorf("%w: %w: %q in %s", eventlog.ErrReference, ErrHeadMissing, p.Head, p.Repo)
	}
	if head == base.SHA || g.IsAncestor(head, base.SHA) {
		return nil, fmt.Errorf("%w: %w: %s is in %s", eventlog.ErrInvalid, ErrNothingToMerge, p.Head, p.Base)
	}
	msg := p.CommitMessage
	if msg == "" {
		msg = "Merge " + p.Head + " into " + p.Base
	}
	commits, err := g.PlanMerge(gitmodel.MergeSpec{
		Method: gitmodel.MergeCommit, Base: base.SHA, Head: head, Message: msg,
		Author: merger, Committer: GitHubIdentity(), Merger: gitmodel.Signature{Identity: merger, When: ev.At},
	})
	if errors.Is(err, gitmodel.ErrConflict) {
		return nil, fmt.Errorf("%w: %w: %s into %s: %w", eventlog.ErrNotAllowed, ErrBranchConflict, p.Head, p.Base, err)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", eventlog.ErrInvalid, err)
	}
	return commits[0], nil
}

// resolveCommit is the commit a merge's head names: a branch, or a commit's
// full SHA. believed: a tag or an abbreviated SHA (git's rev-parse) is not
// taken.
func resolveCommit(g *gitmodel.Store, name string) (string, bool) {
	if tip, ok := g.Tip(name); ok {
		return tip.SHA, true
	}
	if c, ok := g.Commit(name); ok {
		return c.SHA, true
	}
	return "", false
}
