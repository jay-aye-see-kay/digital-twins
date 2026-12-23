package story

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// App refers to the repository with an App's bot, "<slug>[bot]", acting for
// its later steps: w.Repo("acme/api").App("acme-ci").CheckRun(sha, "build").
// The App must be installed with the permissions its steps need. It returns
// a new reference; r keeps its own actor.
func (r *RepoRef) App(slug string) *RepoRef {
	return &RepoRef{w: r.w, name: r.name, actor: slug + orgdomain.BotSuffix}
}

// CheckRunRef is a check run an App makes on a commit (card 140), told as
// its lifecycle: w.Repo("acme/api").App("acme-ci").CheckRun(sha, "build").
// Starts().Completes("failure", output). Nothing happens until the first
// lifecycle step (Queues, Starts or Completes), which creates the run with
// that status; the later ones update it. Who makes it is the repository
// reference's actor, an App's bot.
type CheckRunRef struct {
	repo    *RepoRef
	actor   string
	created prdomain.CheckRunCreated
	id      int64
}

// CheckRun starts telling a check run of the name on a commit.
func (r *RepoRef) CheckRun(sha, name string) *CheckRunRef {
	return &CheckRunRef{repo: r, actor: r.actor, created: prdomain.CheckRunCreated{Repo: r.name, HeadSHA: sha, Name: name}}
}

// ID is the run's database ID, 0 until it is created.
func (c *CheckRunRef) ID() int64 { return c.id }

// beforeCreate reports whether the run is still to be created, failing the
// story (naming the misused step) if not.
func (c *CheckRunRef) beforeCreate(what string) bool {
	if c.id == 0 {
		return true
	}
	c.repo.w.failf("CheckRun.%s must come before the run is created", what)
	return false
}

// DetailsURL sets the link the run is created with.
func (c *CheckRunRef) DetailsURL(u string) *CheckRunRef {
	if c.beforeCreate("DetailsURL") {
		c.created.DetailsURL = &u
	}
	return c
}

// ExternalID sets the integrator's reference the run is created with.
func (c *CheckRunRef) ExternalID(id string) *CheckRunRef {
	if c.beforeCreate("ExternalID") {
		c.created.ExternalID = &id
	}
	return c
}

// create emits the run's creation with a status, conclusion and output.
func (c *CheckRunRef) create(status prdomain.CheckStatus, conclusion prdomain.CheckConclusion, out *prdomain.CheckOutput) {
	c.repo.w.settle()
	p := c.created
	p.Status, p.Conclusion, p.Output = status, conclusion, out
	ev := c.repo.w.emitEvent(c.actor, p)
	c.id = ev.Seq
}

// update emits an update of the run.
func (c *CheckRunRef) update(p prdomain.CheckRunUpdated) {
	c.repo.w.settle()
	if !c.repo.w.ok() {
		return
	}
	if c.id == 0 {
		c.repo.w.failf("CheckRun update: the run %q isn't created yet", c.created.Name)
		return
	}
	p.Repo, p.Run = c.repo.name, c.id
	c.repo.w.emit(c.actor, p)
}

// Queues creates the run queued.
func (c *CheckRunRef) Queues() *CheckRunRef {
	if c.beforeCreate("Queues") {
		c.create(prdomain.CheckQueued, "", nil)
	}
	return c
}

// Starts creates the run in progress, or moves a queued one to in progress.
func (c *CheckRunRef) Starts() *CheckRunRef {
	if c.id == 0 {
		c.create(prdomain.CheckInProgress, "", nil)
		return c
	}
	c.update(prdomain.CheckRunUpdated{Status: prdomain.CheckInProgress})
	return c
}

// Completes creates the run completed, or completes it, with a conclusion
// and, unless nil, an output (whose annotations are appended).
func (c *CheckRunRef) Completes(conclusion prdomain.CheckConclusion, output *prdomain.CheckOutput) *CheckRunRef {
	if c.id == 0 {
		c.create(prdomain.CheckCompleted, conclusion, output)
		return c
	}
	c.update(prdomain.CheckRunUpdated{Status: prdomain.CheckCompleted, Conclusion: conclusion, Output: output})
	return c
}

// Reports updates the run's output only, appending its annotations: how an
// App adds more than 50.
func (c *CheckRunRef) Reports(output prdomain.CheckOutput) *CheckRunRef {
	c.update(prdomain.CheckRunUpdated{Output: &output})
	return c
}

// Offers gives the run a button, in place of any it had: RequestAction presses
// it by its identifier.
func (c *CheckRunRef) Offers(label, description, identifier string) *CheckRunRef {
	c.update(prdomain.CheckRunUpdated{Actions: []prdomain.CheckAction{{Label: label, Description: description, Identifier: identifier}}})
	return c
}

// Output is a check run output with a title and summary, for Completes and
// Reports; add annotations to its Annotations.
func Output(title, summary string) *prdomain.CheckOutput {
	return &prdomain.CheckOutput{Title: &title, Summary: &summary}
}

// Annotation is an annotation on lines of a file, for an output's
// Annotations.
func Annotation(path string, start, end int, level prdomain.AnnotationLevel, message string) prdomain.CheckAnnotation {
	return prdomain.CheckAnnotation{Path: path, StartLine: start, EndLine: end, Level: level, Message: message}
}

// CheckSuiteRef is a check suite an App made explicitly (card 141):
// w.Repo("acme/api").App("acme-ci").CheckSuite(sha).
type CheckSuiteRef struct{ id int64 }

// CheckSuite has the repository reference's actor, an App's bot, create its
// suite for a commit, queued and with no runs.
func (r *RepoRef) CheckSuite(sha string) *CheckSuiteRef {
	r.w.settle()
	ev := r.w.emitEvent(r.actor, prdomain.CheckSuiteCreated{Repo: r.name, HeadSHA: sha})
	if ev.Seq == 0 {
		return &CheckSuiteRef{}
	}
	return &CheckSuiteRef{id: ids.Child(ev.Seq, 1)}
}

// ID is the suite's database ID, 0 if it wasn't created.
func (s *CheckSuiteRef) ID() int64 { return s.id }

// RerequestSuite has the repository reference's actor (the suite's App, or a
// user with write) rerequest a check suite by ID.
func (r *RepoRef) RerequestSuite(id int64) *RepoRef {
	r.w.settle()
	r.w.emit(r.actor, prdomain.CheckSuiteRerequested{Repo: r.name, Suite: id})
	return r
}

// RerequestRun has the repository reference's actor (the run's App, or a
// user with write) rerequest a check run by ID: its suite reads queued again.
func (r *RepoRef) RerequestRun(id int64) *RepoRef {
	r.w.settle()
	r.w.emit(r.actor, prdomain.CheckRunRerequested{Repo: r.name, Run: id})
	return r
}

// RequestAction has the repository reference's actor, a user with write, press
// the button of a completed check run that has the identifier.
func (r *RepoRef) RequestAction(run int64, identifier string) *RepoRef {
	r.w.settle()
	r.w.emit(r.actor, prdomain.CheckRunActionRequested{Repo: r.name, Run: run, Identifier: identifier})
	return r
}

// AutoTriggerChecks has the repository reference's actor, an admin, set
// whether a push makes a check suite for the App with the ID (App.ID).
func (r *RepoRef) AutoTriggerChecks(appID int64, on bool) *RepoRef {
	r.w.settle()
	r.w.emit(r.actor, prdomain.CheckSuitePreferencesSet{Repo: r.name, AutoTriggerChecks: []prdomain.AutoTrigger{{AppID: appID, Setting: on}}})
	return r
}
