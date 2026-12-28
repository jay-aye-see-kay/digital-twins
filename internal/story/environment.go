package story

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// EnvironmentRef is an environment being told (card 371):
// w.Repo("acme/api").Environment("production").By("owen").Reviewers("alice").Configure().
// An administrator of the repository tells it.
type EnvironmentRef struct {
	repo  *RepoRef
	actor string
	set   prdomain.EnvironmentConfigured
}

// Environment starts telling an environment of the name. The repository's
// actor tells it unless By says otherwise.
func (r *RepoRef) Environment(name string) *EnvironmentRef {
	return &EnvironmentRef{repo: r, actor: r.actor, set: prdomain.EnvironmentConfigured{Repo: r.name, Name: name}}
}

// By sets who tells it.
func (e *EnvironmentRef) By(actor string) *EnvironmentRef {
	e.actor = actor
	return e
}

// WaitTimer sets how many minutes its jobs wait.
func (e *EnvironmentRef) WaitTimer(minutes int) *EnvironmentRef {
	e.set.WaitTimer = minutes
	return e
}

// Reviewers sets the users who may approve its jobs.
func (e *EnvironmentRef) Reviewers(logins ...string) *EnvironmentRef {
	for _, login := range logins {
		e.set.Reviewers = append(e.set.Reviewers, prdomain.EnvironmentReviewer{User: login})
	}
	return e
}

// TeamReviewers adds teams, by slug, to who may approve its jobs.
func (e *EnvironmentRef) TeamReviewers(slugs ...string) *EnvironmentRef {
	for _, slug := range slugs {
		e.set.Reviewers = append(e.set.Reviewers, prdomain.EnvironmentReviewer{Team: slug})
	}
	return e
}

// PreventSelfReview keeps who started a job from approving it.
func (e *EnvironmentRef) PreventSelfReview() *EnvironmentRef {
	e.set.PreventSelfReview = true
	return e
}

// Policy sets which refs may deploy to it.
func (e *EnvironmentRef) Policy(p prdomain.BranchPolicy) *EnvironmentRef {
	e.set.BranchPolicy = p
	return e
}

// Configure makes the environment, or says anew all that protects it.
func (e *EnvironmentRef) Configure() *EnvironmentRef {
	e.repo.w.settle()
	e.repo.w.emit(e.actor, e.set)
	return e
}

// Pattern adds a name pattern, of branches or of tags, and is its ID.
func (e *EnvironmentRef) Pattern(name string, target prdomain.PolicyTarget) int64 {
	e.repo.w.settle()
	return e.repo.w.emitEvent(e.actor, prdomain.DeploymentBranchPolicyCreated{Repo: e.repo.name, Environment: e.set.Name, Name: name, Target: target}).Seq
}

// RenamePattern gives a name pattern another pattern.
func (e *EnvironmentRef) RenamePattern(id int64, name string) *EnvironmentRef {
	e.repo.w.settle()
	e.repo.w.emit(e.actor, prdomain.DeploymentBranchPolicyUpdated{Repo: e.repo.name, Environment: e.set.Name, Policy: id, Name: name})
	return e
}

// DeletePattern removes a name pattern.
func (e *EnvironmentRef) DeletePattern(id int64) *EnvironmentRef {
	e.repo.w.settle()
	e.repo.w.emit(e.actor, prdomain.DeploymentBranchPolicyDeleted{Repo: e.repo.name, Environment: e.set.Name, Policy: id})
	return e
}

// Delete deletes the environment.
func (e *EnvironmentRef) Delete() *RepoRef {
	e.repo.w.settle()
	e.repo.w.emit(e.actor, prdomain.EnvironmentDeleted{Repo: e.repo.name, Name: e.set.Name})
	return e.repo
}
