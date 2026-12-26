package orgdomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// RepoGenerated is a user making a new repository from a template
// repository they can read (REST's repos/create-using-template, card 112),
// in an account they can create repositories in: unlike a fork, its
// owner may be the template's own. It is a new repository, not a fork: no
// parent, its own network, GitHub's default settings, and no copy of the
// template's issues or settings (believed: GitHub's docs, "Creating a
// repository from a template").
//
// Its history is new: each branch it takes (the template's default
// branch, or every branch with IncludeAllBranches) is one root commit with
// the branch tip's files, "Initial commit", authored by the caller and
// committed by GitHub when it was made (believed: GitHub's docs say the
// new repository starts with "the same directory structure, branches, and
// files" and "an entirely new commit history"; the message and the
// identities are believed from what GitHub's web commits do, as
// RootCommit's). The pull request domain makes them (OnGenerated).
//
// It is made at once, with no SetupTime: the create is answered with the
// repository, not polled (believed; not recorded).
type RepoGenerated struct {
	Template           string     `json:"template"`
	Owner              string     `json:"owner"`
	Name               string     `json:"name"`
	Description        string     `json:"description,omitempty"`
	Visibility         Visibility `json:"visibility"`
	IncludeAllBranches bool       `json:"include_all_branches,omitempty"`
	// NoWorkflowRuns is RepoCreated's.
	NoWorkflowRuns bool `json:"no_workflow_runs,omitempty"`
}

// EventType implements eventlog.Payload.
func (RepoGenerated) EventType() eventlog.Type { return TypeRepoGenerated }

func (p RepoGenerated) check(d *Domain, ev eventlog.Event) error {
	if err := validRepoName(p.Name); err != nil {
		return err
	}
	if !p.Visibility.valid() {
		return fmt.Errorf("%w: visibility %q (want public or private)", eventlog.ErrInvalid, p.Visibility)
	}
	if err := d.requireUserActor(ev); err != nil {
		return err
	}
	t, err := d.repo(p.Template)
	if err != nil {
		return err
	}
	if !d.CanReadOf(ev, p.Template) {
		// Indistinguishable from a repository that doesn't exist.
		return fmt.Errorf("%w: repository %q", eventlog.ErrReference, p.Template)
	}
	if !t.isTemplate {
		return fmt.Errorf("%w: %s is not a template repository", eventlog.ErrInvalid, t.fullName())
	}
	return d.checkCanCreateIn(p.Owner, p.Name, p.Visibility, ev)
}

func (p RepoGenerated) apply(d *Domain, ev eventlog.Event) {
	t := d.repos[fold(p.Template)]
	r := d.addRepo(p.Owner, p.Name, p.Visibility, ev.Seq)
	r.defaultBranch = t.defaultBranch
	r.runsUnless(p.NoWorkflowRuns)
	if r.ownerIsOrg && !d.orgs[fold(p.Owner)].isOwner(ev.Actor) {
		r.collaborators[fold(ev.Actor)] = CreatorGrant
	}
	for _, f := range d.generated {
		f(p, ev)
	}
}

// OnGenerated registers f to run when a repository made from a template is
// applied, after it exists: how the pull request domain makes its history
// from the template's branches at that moment. It is for domains built on
// this one (prdomain.New), not for observers of the log.
func (d *Domain) OnGenerated(f func(RepoGenerated, eventlog.Event)) {
	d.generated = append(d.generated, f)
}
