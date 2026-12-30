package story

import (
	"encoding/json"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// DeploymentRef is a deployment being told (card 370):
// d := w.Repo("acme/api").Deploy("main", "staging").By("alice").Create(), then
// d.Status(prdomain.DeploymentSuccess). Who makes it is any actor with the
// right (a user with write, or an App's bot with deployments write).
type DeploymentRef struct {
	repo    *RepoRef
	actor   string
	created prdomain.DeploymentCreated
	id      int64
}

// Deploy starts a deployment of a ref, a branch, a tag or a SHA, to an
// environment, with the task "deploy", nothing required of the commit's
// checks and no merge of the default branch: Requiring and AutoMerge ask for
// GitHub's defaults. The repository's actor makes it unless By says otherwise.
func (r *RepoRef) Deploy(ref, environment string) *DeploymentRef {
	off := false
	return &DeploymentRef{repo: r, actor: r.actor, created: prdomain.DeploymentCreated{
		Repo: r.name, Ref: ref, Task: prdomain.DefaultDeploymentTask, Environment: environment, RequiredContexts: []string{}, AutoMerge: &off,
	}}
}

// ID is the deployment's database ID, 0 until it is created.
func (d *DeploymentRef) ID() int64 { return d.id }

// By sets who makes it, and who posts its statuses from then on.
func (d *DeploymentRef) By(actor string) *DeploymentRef {
	d.actor = actor
	return d
}

// Task sets the deployment's task.
func (d *DeploymentRef) Task(task string) *DeploymentRef {
	d.created.Task = task
	return d
}

// Description sets the deployment's description.
func (d *DeploymentRef) Description(text string) *DeploymentRef {
	d.created.Description = &text
	return d
}

// Payload sets the deployment's payload, a JSON object or string.
func (d *DeploymentRef) Payload(raw string) *DeploymentRef {
	d.created.Payload = json.RawMessage(raw)
	return d
}

// Transient says the environment is the deployment's own, and will go.
func (d *DeploymentRef) Transient() *DeploymentRef {
	d.created.TransientEnvironment = true
	return d
}

// Production says whether end users use the environment, which is otherwise
// true of "production" alone.
func (d *DeploymentRef) Production(on bool) *DeploymentRef {
	d.created.ProductionEnvironment = &on
	return d
}

// Requiring has the deployment verify the commit's contexts: those named, or
// with none named all of them, as GitHub does by default.
func (d *DeploymentRef) Requiring(contexts ...string) *DeploymentRef {
	d.created.RequiredContexts = contexts
	return d
}

// AutoMerge asks for GitHub's default, a merge of the default branch into a
// ref that is behind it, which the twin refuses.
func (d *DeploymentRef) AutoMerge() *DeploymentRef {
	d.created.AutoMerge = nil
	return d
}

// Create makes the deployment, of the commit its ref names now.
func (d *DeploymentRef) Create() *DeploymentRef {
	d.repo.w.settle()
	if !d.repo.w.ok() {
		return d
	}
	if d.id != 0 {
		d.repo.w.failf("Deploy.Create: the deployment of %q is created already", d.created.Ref)
		return d
	}
	p := d.created
	p.SHA = p.Ref // a SHA, or a ref that the domain will refuse
	d.repo.w.ask(func(db projection.DB) error {
		if sha, found := refSHA(db, d.repo.name, p.Ref); found {
			p.SHA = sha
		}
		return nil
	})
	d.id = d.repo.w.emitEvent(d.actor, p).Seq
	return d
}

// Status posts a status of the state on the deployment.
func (d *DeploymentRef) Status(state prdomain.DeploymentStatusState) *DeploymentRef {
	return d.StatusWith(prdomain.DeploymentStatusCreated{State: state})
}

// StatusWith posts a status that says more than its state.
func (d *DeploymentRef) StatusWith(p prdomain.DeploymentStatusCreated) *DeploymentRef {
	d.repo.w.settle()
	if !d.repo.w.ok() {
		return d
	}
	if d.id == 0 {
		d.repo.w.failf("Deploy.Status: the deployment of %q isn't created yet", d.created.Ref)
		return d
	}
	p.Repo, p.Deployment = d.repo.name, d.id
	d.repo.w.emit(d.actor, p)
	return d
}

// Delete deletes the deployment.
func (d *DeploymentRef) Delete() *RepoRef {
	d.repo.w.settle()
	if d.repo.w.ok() {
		d.repo.w.emit(d.actor, prdomain.DeploymentDeleted{Repo: d.repo.name, Deployment: d.id})
	}
	return d.repo
}
