package prproj

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Runs that somebody asks for (card 338, docs/actions.md#dispatches). "workflow_dispatch and
// repository_dispatch events always create workflow runs", so a job's own token starts them too.

// checkWorkflowDispatched refuses a dispatch where GitHub makes no run, and where the twin can't make
// the one that GitHub does.
func checkWorkflowDispatched(db projection.DB, ev eventlog.Event, p prdomain.WorkflowDispatched) error {
	a, err := actionsWriter(db, ev, p.Repo)
	if err != nil {
		return err
	}
	starts := orgproj.StartsRuns(db, a.ID)
	if err := checkDispatchAsked(db, a, p, starts); err != nil {
		return err
	}
	t, f, err := dispatched(db, a, ev, p)
	if err != nil || !starts {
		return err
	}
	// Whether the run can be made is asked of what will make it.
	is, err := (&starting{db: db, ev: ev}).plan(t, f)
	switch {
	case err != nil:
		panic(err) // as DB's own do
	case is.missing == nil:
		return nil
	case is.missing.Whose == workflowfile.GitHub:
		return prdomain.RefusedDispatch(eventlog.ErrInvalid, prdomain.MsgFileRefused, strings.Join(is.missing.Why, "; "))
	}
	return prdomain.UnmodelledDispatch("%s: %s", p.Path, strings.Join(is.missing.Why, "; "))
}

// checkDispatchAsked checks the workflow and the request, before its file is looked at.
func checkDispatchAsked(db projection.DB, a orgproj.RepoAccess, p prdomain.WorkflowDispatched, starts bool) error {
	// "This event will only trigger a workflow run if the workflow file exists on the default
	// branch", and "Once a workflow has run at least once, you can dispatch it against any
	// branch or tag via the GitHub API".
	if !hasWorkflowFile(db, a, p.Path) && !db.Has(`SELECT 1 FROM workflows WHERE repo_id = ? AND path = ? AND last_run_number > 0`, a.ID, p.Path) {
		return fmt.Errorf("%w: workflow %q in %s, whose default branch hasn't the file, and which never ran", eventlog.ErrReference, p.Path, p.Repo)
	}
	switch {
	case a.Fork && !starts && !db.Has(`SELECT 1 FROM run_switches WHERE id = ?`, a.ID):
		return prdomain.UnmodelledDispatch("%s is a fork whose workflows nobody has turned on (open question A33)", p.Repo)
	case !starts && p.ReturnRunDetails:
		return prdomain.UnmodelledDispatch("the answer names the run, and the harness said that it tells of the runs of %s itself", p.Repo)
	case workflowOff(db, a.ID, p.Path):
		return fmt.Errorf("%w: %w: %w: %s", eventlog.ErrNotAllowed, prdomain.ErrWorkflowDisabled, prdomain.ErrDispatchRefused, prdomain.MsgDispatchOff)
	}
	return p.Valid()
}

// hasWorkflowFile says the repository's default branch has a workflow file at a path.
func hasWorkflowFile(db projection.DB, a orgproj.RepoAccess, path string) bool {
	return workflowPath.MatchString(path) && db.Has(`SELECT 1 FROM git_branches b JOIN git_files f ON f.repo_id = b.repo_id AND f.sha = b.tip_sha
		WHERE b.repo_id = ? AND b.name = ? AND f.path = ? AND f.mode IN (?, ?)`, a.ID, a.DefaultBranch, path, string(gitmodel.ModeFile), string(gitmodel.ModeExec))
}

// dispatched is a workflow_dispatch as something one workflow runs for, with its file, or
// why GitHub makes no run of it.
func dispatched(db projection.DB, a orgproj.RepoAccess, ev eventlog.Event, p prdomain.WorkflowDispatched) (t trigger, f workflowAt, err error) {
	store, err := loadStore(db.Context(), db, a.ID)
	if err != nil {
		panic(err) // as DB's own do
	}
	name, kind := refMove{name: p.Ref}.short()
	c, ok := commitAt(store, store.RefMap()[p.Ref])
	if !ok || kind == "" {
		return t, f, prdomain.RefusedDispatch(eventlog.ErrReference, prdomain.MsgNoRef, p.Ref)
	}
	files := workflowsAt(db, a.ID, c.SHA)
	f, inputs, err := fileDispatched(files, p)
	if err != nil {
		return t, f, err
	}
	t = trigger{
		repo: a, event: workflowfile.EventDispatch, actor: ev.Actor, sha: c.SHA, branch: name, files: files, from: c.SHA, ref: p.Ref, path: p.Path,
		title:  cmp.Or(f.workflow.Name, p.Path), // remembered (A72)
		inputs: &inputs.Context,
	}
	sent := workflowplan.Null()
	if inputs.Texts != nil {
		sent = workflowplan.Texts(inputs.Texts)
	}
	t.known = func() map[string]workflowplan.Value {
		return withEvent(db, a, t.event, ev.Actor, refKnown(db, a, c.SHA, name, kind), "",
			field("inputs", sent), field("ref", workflowplan.Text(p.Ref)), field("workflow", workflowplan.Text(p.Path)))
	}
	return t, f, nil
}

// fileDispatched is the file that a dispatch runs, of a commit's, with what was sent for the
// inputs it declares, or why GitHub makes no run of it.
func fileDispatched(files []workflowAt, p prdomain.WorkflowDispatched) (f workflowAt, inputs workflowplan.Dispatched, err error) {
	i := slices.IndexFunc(files, func(f workflowAt) bool { return f.path == p.Path })
	if i < 0 {
		return f, inputs, prdomain.RefusedDispatch(eventlog.ErrInvalid, prdomain.MsgNoTrigger)
	}
	f = files[i]
	if len(f.unread) > 0 && f.unread[0].Reason.Whose() == workflowfile.GitHub {
		return f, inputs, prdomain.RefusedDispatch(eventlog.ErrInvalid, prdomain.MsgFileRefused, strings.Join(texts(f.unread), "; "))
	}
	on := slices.IndexFunc(f.on, func(on workflowfile.Trigger) bool { return on.Event == workflowfile.EventDispatch })
	switch {
	case on < 0 && f.known:
		return f, inputs, prdomain.RefusedDispatch(eventlog.ErrInvalid, prdomain.MsgNoTrigger)
	case len(f.unread) > 0:
		return f, inputs, prdomain.UnmodelledDispatch("%s: %s", p.Path, strings.Join(texts(f.unread), "; "))
	}
	inputs, err = workflowplan.Dispatch(f.on[on].Inputs, p.Inputs)
	switch {
	case errors.Is(err, workflowplan.ErrInputRefused):
		return f, inputs, prdomain.RefusedDispatch(eventlog.ErrInvalid, "%s", strings.TrimPrefix(err.Error(), workflowplan.ErrInputRefused.Error()+": "))
	case err != nil:
		return f, inputs, prdomain.UnmodelledDispatch("%v", err)
	}
	return f, inputs, nil
}

func checkRepositoryDispatched(db projection.DB, ev eventlog.Event, p prdomain.RepositoryDispatched) error {
	by, err := orgproj.WriterOf(db, ev)
	if err != nil {
		return err //nolint:wrapcheck // the refusal
	}
	need := orgdomain.Write
	if by.Bot {
		need = orgdomain.Read
	}
	a, err := repoAccess(db, ev, p.Repo, need)
	if err != nil {
		return err
	}
	if by.Bot && orgdomain.LevelRank(a.Grant(db, "contents")) < orgdomain.LevelRank("write") {
		return fmt.Errorf("%w: %q needs contents at write on %s", eventlog.ErrNotAllowed, ev.Actor, a.FullName)
	}
	return p.Valid()
}

// dispatches are what a dispatch starts: a repository_dispatch, the files of the "Last commit on
// default branch".
func (h happened) dispatches() ([]trigger, error) {
	switch p := h.ev.Payload.(type) {
	case prdomain.WorkflowDispatched:
		a, err := orgproj.InRepo(h.db, h.ev, p.Repo)
		if err != nil {
			return nil, err //nolint:wrapcheck // it was checked
		}
		if t, _, err := dispatched(h.db, a, h.ev, p); err == nil && orgproj.StartsRuns(h.db, a.ID) { // where the harness tells of the runs, it does
			return []trigger{t}, nil
		}
	case prdomain.RepositoryDispatched:
		return h.allOf(p.Repo, func(a orgproj.RepoAccess) []otherActivity {
			sent := workflowplan.Null()
			if p.ClientPayload != nil {
				sent, _ = workflowplan.FromJSON(string(p.ClientPayload)) // not known where it can't be told
			}
			return []otherActivity{{event: workflowfile.EventRepoDispatch, activity: p.Type, title: p.Type, payload: []workflowplan.Field{
				field("branch", workflowplan.Text(a.DefaultBranch)), field("client_payload", sent),
			}}}
		}), nil
	}
	return nil, nil
}
