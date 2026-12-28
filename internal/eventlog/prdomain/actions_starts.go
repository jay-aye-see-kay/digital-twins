package prdomain

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// Workflow runs that the twin starts by itself (card 324,
// docs/actions.md#what-a-workflow-file-starts): what an event did to the refs, the pull
// requests and the merge queues is compared before it and after, each trigger finds the
// workflow files of its commit, and each file that listens and that can be planned is a run,
// requested right after the event by whoever caused it. One the twin can't make is kept with
// the reason (NotStarted). Nothing here refuses an event.

// maxRunsStarted is how many runs one event starts at most: "500 workflow runs / 10
// seconds. When the limit is reached, the workflow runs that were supposed to be triggered
// … will be blocked". Of runs that several events start in ten seconds nothing is counted, as
// a harness's clock may stand still.
const maxRunsStarted = 500

// NotStarted is a workflow run that GitHub makes, or may make, and the twin couldn't. The
// lists of runs that would have it are refused by name, until somebody tells it
// (WorkflowRunRequested) or deletes its repository.
type NotStarted struct {
	// Seq and At are of the event that triggered it, and Actor who caused that.
	Seq   int64
	At    time.Time
	Actor string
	Repo  string
	Path  string
	// Event is the trigger, with its Activity, "" for one that has none.
	Event, Activity string
	SHA, Branch     string
	// Whose says who refuses the file, or the run: GitHub too, or the twin alone.
	Whose workflowfile.Party
	// Why are the reasons, by name.
	Why []string
	// Checks are the names its jobs' checks would have, as far as the file tells.
	Checks []string
	// None is that no list is refused for it, and it is here to be seen: GitHub makes no such
	// run either, or it is all that a schedule named while the clock jumped.
	None bool
	// place is the sequence the run would have been requested at, which says whether another
	// of its workflow on the commit is newer.
	place int64
}

// runKey is what tells a run that the twin started from any other of its workflow.
type runKey struct{ path, event, sha, branch string }

func (p WorkflowRunRequested) key() runKey { return runKey{p.Path, p.Event, p.SHA, p.Branch} }

// trigger is something that happened and that workflows may be for.
type trigger struct {
	rs    *repoState
	event string
	// activity is its type, "" for a push.
	activity string
	actor    string
	// sha and branch are the run's, and message the commit's that may skip it, "" for none.
	sha, branch, message string
	// from is the commit whose files say what runs.
	from *gitmodel.Commit
	// admits asks a file's filters.
	admits func(workflowfile.Trigger) (bool, error)
	title  string
	// known is the `github` context, but for what a workflow and its run add.
	known func() map[string]workflowplan.Value
	ref   string
	// path is the only workflow it is for, "" for any, and dispatch what that one was sent as
	// its inputs, nil for a run that has none.
	path     string
	dispatch *workflowplan.Value
	// byRun is the run whose workflow_run it is.
	byRun int64
	// unknown is why the twin can't say whether GitHub starts a run, or can't make it.
	unknown string
}

// runsBefore is what startRuns compares with, as it was before an event.
type runsBefore struct {
	refs  map[*repoState]map[string]string
	pulls map[*pull]pullBefore
	// losing are the pull requests that had the label or the milestone that is deleted.
	losing []pullIn
	// issue is the issue the event names, and of its check run and that one's suite whether
	// they were over, and whether a runner had a job of it.
	issue                        issueBefore
	runOver, suiteOver, runBegan bool
	// release is the release the event names, as it was.
	release *release
}

// issueBefore is an issue as it was, with the issue, which may be gone.
type issueBefore struct {
	of          *issue
	title, body string
	milestone   int
	locked      bool
	typeID      int64
	planning    PlanningStatus
}

type pullIn struct {
	rs *repoState
	pr *pull
}

type pullBefore struct {
	rs                         *repoState
	open, auto, queued, locked bool
	head, base, title, body    string
	group                      string // its merge group's commit
	milestone                  int
	asked                      map[string]bool // to review
	teams                      int             // asked to
}

// beforeRuns remembers what an event may change that starts runs.
func (d *Domain) beforeRuns(ev eventlog.Event) runsBefore {
	was := runsBefore{refs: map[*repoState]map[string]string{}, pulls: map[*pull]pullBefore{}, release: d.releaseBefore(ev.Payload)}
	moves := MovesQueues(ev.Payload)
	var named *pull
	if p, ok := ev.Payload.(IssueEvent); ok {
		repo, number := p.Issue()
		if rs := d.current(repo); rs != nil {
			named = rs.prs[number]
			if is := rs.issues[number]; is != nil {
				was.issue = issueBefore{is, is.title, is.body, is.milestone, is.locked, is.typeID, planningOf(is)}
			}
		}
	}
	if p, ok := ev.Payload.(CheckRunUpdated); ok {
		if rs := d.current(p.Repo); rs != nil && rs.checks().runs[p.Run] != nil {
			run := rs.checks().runs[p.Run]
			was.runOver, was.suiteOver, was.runBegan = run.status == CheckCompleted, rs.checks().suiteOver(run.suite), rs.checks().began(run.suite)
		}
	}
	if !moves && named == nil && !losesFacet(ev.Payload) {
		return was
	}
	for _, rs := range d.repos {
		if d.current(rs.fullName) != rs {
			continue
		}
		if moves {
			was.refs[rs] = d.git(rs).RefMap()
		}
		for _, pr := range rs.prs {
			if pr != named && (!moves || pr.state != Open) {
				continue
			}
			was.pulls[pr] = d.pullNow(rs, pr)
		}
	}
	if moves {
		if repo, ok := repoMoved(ev.Payload); ok && was.refs[d.state(repo)] == nil {
			was.refs[d.state(repo)] = d.git(d.state(repo)).RefMap()
		}
	}
	was.losing = d.losingFacet(ev.Payload)
	return was
}

func (d *Domain) pullNow(rs *repoState, pr *pull) pullBefore {
	b := pullBefore{
		rs: rs, open: pr.state == Open, auto: pr.auto != nil, queued: pr.queued != nil, locked: pr.locked,
		base: pr.base, title: pr.title, body: pr.body, milestone: pr.milestone, head: d.headSHA(rs, pr),
		asked: maps.Clone(pr.requested), teams: len(pr.requestedTeams),
	}
	if pr.queued != nil && pr.queued.Group != nil {
		b.group = pr.queued.Group.Commit
	}
	return b
}

// repoMoved is the repository whose refs an event may be the first to make.
func repoMoved(p eventlog.Payload) (string, bool) {
	switch p := p.(type) {
	case BranchMove:
		repo, _ := p.MovedBranch()
		return repo, true
	case RefCreated:
		return p.Repo, true
	}
	return "", false
}

// startRuns works out which runs an event starts, once all it did is done. They are
// requested next, one after the other (Follow).
func (d *Domain) startRuns(ev eventlog.Event, was runsBefore) {
	if p, ok := ev.Payload.(WorkflowRunRequested); ok && d.isStarting(ev) {
		d.starting = d.starting[d.startingAt(ev)+1:]
		cs := d.state(p.Repo).checks()
		cs.started[p.key()] = ids.Child(ev.Seq, 2)
		if s := cs.suite[ids.Child(ev.Seq, 1)]; s != nil {
			s.hand = d.handed(ev)
		}
	} else {
		d.starting, d.handing = nil, nil
	}
	if p, ok := ev.Payload.(WorkflowRunsDue); ok {
		d.release(ev, p)
	}
	triggers := slices.Concat(d.pushTriggers(ev, was), d.pullTriggers(ev, was), d.groupTriggers(was), d.dispatchTriggers(ev), d.scheduleTriggers(ev), d.otherTriggers(ev, was))
	for _, t := range triggers {
		d.start(ev, t)
	}
}

// isStarting says the event is a run that the twin starts itself now: the next, unless one
// before it was refused (Follow), whose number the title of this one then has.
func (d *Domain) isStarting(ev eventlog.Event) bool { return d.startingAt(ev) >= 0 }

func (d *Domain) startingAt(ev eventlog.Event) int {
	if ev.Type() != TypeWorkflowRunRequested {
		return -1
	}
	return slices.IndexFunc(d.starting, func(s eventlog.Draft) bool {
		return s.Actor == ev.Actor && reflect.DeepEqual(s.Payload, ev.Payload)
	})
}

// start starts a run of each workflow that listens for a trigger, in the order of their
// paths (twin).
func (d *Domain) start(ev eventlog.Event, t trigger) {
	if t.from == nil || (t.event == workflowfile.EventPush || t.event == workflowfile.EventPull) && workflowfile.Skips(t.message) {
		return
	}
	for _, at := range d.workflowsOf(t.from) {
		if t.path != "" && at.path != t.path || !at.listensFor(t) {
			continue
		}
		if wf := t.rs.checks().workflow(at.path); wf != nil && wf.disabled {
			continue // "A disabled workflow does not respond to its triggers."
		}
		if d.holds(t) {
			d.hold(ev, t, at)
			continue
		}
		d.startFile(ev, t, at)
	}
}

// readFile is a workflow file as it was read: whole, or why not, and then what it is for, if
// that can be told.
type readFile struct {
	workflow workflowfile.Workflow
	unread   []workflowfile.Refusal
	on       []workflowfile.Trigger
	known    bool // on is
}

// workflowAt is a workflow file of a commit.
type workflowAt struct {
	path string
	*readFile
}

// maxCommitsRead is how many commits' workflow files are remembered.
const maxCommitsRead = 1000

// workflowsOf are the workflow files of a commit, by path. A file is read once, whichever
// commits have it: every event asks for those of the default branch.
func (d *Domain) workflowsOf(c *gitmodel.Commit) []workflowAt {
	if out, ok := d.workflowsAt[c.SHA]; ok {
		return out
	}
	paths := workflowPaths(c)
	out := make([]workflowAt, len(paths))
	for i, path := range paths {
		text := c.Files[path]
		f := d.filesRead[text]
		if f == nil {
			f = &readFile{}
			f.workflow, f.unread = workflowfile.Read([]byte(text))
			f.on, f.known = f.workflow.On, true
			if len(f.unread) > 0 {
				f.on, f.known = workflowfile.TriggersOf([]byte(text))
			}
			d.filesRead[text] = f
		}
		out[i] = workflowAt{path, f}
	}
	if len(d.workflowsAt) == maxCommitsRead {
		clear(d.workflowsAt)
		clear(d.filesRead)
	}
	d.workflowsAt[c.SHA] = out
	return out
}

// listensFor says quickly that a file may be for a trigger's event.
func (f *readFile) listensFor(t trigger) bool {
	return !f.known || len(f.unread) > 0 || slices.ContainsFunc(f.on, func(on workflowfile.Trigger) bool { return on.Event == t.event })
}

// workflowPaths are the workflow files of a commit, as the projection's workflow_files
// system finds them.
func workflowPaths(c *gitmodel.Commit) []string {
	var out []string
	for path := range c.Files {
		if mode := c.ModeOf(path); strings.HasPrefix(path, ".github/") && workflowPath.MatchString(path) && (mode == gitmodel.ModeFile || mode == gitmodel.ModeExec) {
			out = append(out, path)
		}
	}
	slices.Sort(out)
	return out
}

// startFile starts a workflow's run if it listens for the trigger, or notes why it can't.
func (d *Domain) startFile(ev eventlog.Event, t trigger, at workflowAt) {
	seq, path, w := ev.Seq+int64(len(d.starting))+1, at.path, at.workflow
	name := cmp.Or(w.Name, path)
	known := func() workflowplan.Context {
		return workflowplan.Context{GitHub: t.context(path, name, ids.Child(seq, 2), d.nextNumber(t.rs, path)), Inputs: t.inputs(), Vars: d.vars(t.rs)}
	}
	none := func(whose workflowfile.Party, why ...string) {
		n := t.missing(ev, path, whose, why...)
		n.place = seq
		if len(at.unread) == 0 && countsForChecks(t.event) {
			n.Checks = workflowplan.Names(w, known())
		}
		t.rs.miss(n)
	}
	if len(at.unread) > 0 {
		if whose := at.unread[0].Reason.Whose(); t.mayListen(at.readFile, whose) {
			none(whose, texts(at.unread)...)
		}
		return
	}
	switch listens, err := t.listens(w.On); {
	case err != nil:
		none(workflowfile.Twin, err.Error())
		return
	case !listens:
		return
	case t.unknown != "":
		none(workflowfile.Twin, t.unknown)
		return
	case len(d.starting) == maxRunsStarted:
		d.blocked(ev, t, path)
		return
	}
	context := known()
	plan, unplanned := workflowplan.Of(w, context)
	if len(unplanned) > 0 {
		none(unplanned[0].Reason.Whose(), texts(unplanned)...)
		return
	}
	run, err := asSaved(WorkflowRunRequested{
		Repo: t.rs.fullName, Path: path, Name: name, Event: t.event, SHA: t.sha, Branch: t.branch,
		Title: cmp.Or(plan.Title, t.title, name), Concurrency: groupOf(plan.Concurrency), ByRun: t.byRun, Jobs: planOf(plan),
	})
	if err == nil {
		err = run.checkRun(d, eventlog.Event{Seq: seq, At: ev.At, Actor: t.actor, Payload: run})
	}
	if err != nil {
		none(workflowfile.Twin, "run-refused: "+err.Error())
		return
	}
	draft := eventlog.Draft{Actor: t.actor, Payload: run}
	d.starting = append(d.starting, draft)
	d.handing = append(d.handing, handing{draft, &runHand{context: context, file: t.from.Files[path], from: t.from.SHA}})
}

// inputs is the run's `inputs`, which "is only available in … a workflow triggered by the
// workflow_dispatch event".
func (t trigger) inputs() workflowplan.Value {
	if t.dispatch == nil {
		return workflowplan.Map()
	}
	return *t.dispatch
}

// missing is a run of a workflow that isn't started for the trigger.
func (t trigger) missing(ev eventlog.Event, path string, whose workflowfile.Party, why ...string) NotStarted {
	return NotStarted{
		Seq: ev.Seq, At: ev.At, Actor: t.actor, Repo: t.rs.fullName, Path: path, Event: t.event, Activity: t.activity, SHA: t.sha, Branch: t.branch,
		Whose: whose, Why: why,
	}
}

// nextNumber is the run number that a workflow's next run gets, after those about to start.
func (d *Domain) nextNumber(rs *repoState, path string) int {
	number := 1
	if wf := rs.checks().workflow(path); wf != nil {
		number += wf.maxRun
	}
	for _, s := range d.starting {
		if p, ok := s.Payload.(WorkflowRunRequested); ok && p.Repo == rs.fullName && p.Path == path {
			number++
		}
	}
	return number
}

// asSaved is a run's request as a saved log has it, so that the two are the same.
func asSaved(p WorkflowRunRequested) (WorkflowRunRequested, error) {
	var out WorkflowRunRequested
	line, err := json.Marshal(p)
	if err == nil {
		err = json.Unmarshal(line, &out)
	}
	if err != nil {
		return out, fmt.Errorf("%w: %w", eventlog.ErrInvalid, err)
	}
	return out, nil
}

// planOf is a file's plan as a run's request has it.
func planOf(p workflowplan.Plan) Plan {
	out := make(Plan, len(p.Jobs))
	for i, j := range p.Jobs {
		out[i] = PlannedJob{
			Key: j.Key, Name: j.Name, MatrixName: j.MatrixName, MatrixLabels: j.MatrixLabels, Matrix: j.Matrix, Labels: j.Labels, Needs: j.Needs, When: JobWhen(j.When), If: j.If,
			ContinueOnError: j.ContinueOnError, FailFast: j.FailFast, TimeoutMinutes: j.TimeoutMinutes, Permissions: j.Permissions,
			MaxParallel: j.MaxParallel, Concurrency: groupOf(j.Concurrency),
		}
		if e := j.Environment; e != nil {
			out[i].Environment = &JobEnvironment{Name: e.Name, URL: e.URL, URLExpr: e.URLExpr, NoDeployment: e.NoDeployment}
		}
	}
	return out
}

func groupOf(c *workflowplan.Concurrency) *Concurrency {
	if c == nil {
		return nil
	}
	return &Concurrency{Group: c.Group, CancelInProgress: c.CancelInProgress, Queue: c.Queue}
}

func texts[R fmt.Stringer](refusals []R) []string {
	out := make([]string, len(refusals))
	for i, r := range refusals {
		out[i] = r.String()
	}
	return out
}

// listens says that one of a file's triggers is for this one.
func (t trigger) listens(on []workflowfile.Trigger) (bool, error) {
	for _, o := range on {
		if o.Event == t.event && o.HasType(t.activity) {
			return t.admits(o)
		}
	}
	return false, nil
}

// mayListen says that a file which can't be read whole may be for the trigger. What GitHub
// shows of one that it refuses isn't known, nor on which events (A30), so any push counts;
// for the rest it is what its `on` says, if that can be read.
func (t trigger) mayListen(f *readFile, whose workflowfile.Party) bool {
	if whose == workflowfile.GitHub && t.event == workflowfile.EventPush {
		return true
	}
	if !f.known {
		return t.event == workflowfile.EventPush || (workflowfile.Trigger{Event: t.event}).HasType(t.activity) &&
			(t.event == workflowfile.EventPull || t.event == workflowfile.EventMergeGroup)
	}
	listens, err := t.listens(f.on)
	return listens || err != nil
}

// blocked notes a run over GitHub's limit, once an event.
func (*Domain) blocked(ev eventlog.Event, t trigger, path string) {
	if n := len(t.rs.notStarted); n > 0 && t.rs.notStarted[n-1].Seq == ev.Seq && t.rs.notStarted[n-1].None {
		return
	}
	n := t.missing(ev, path, workflowfile.GitHub, fmt.Sprintf("runs-too-many: GitHub starts %d runs in 10 seconds at most, and this one and those after it are blocked", maxRunsStarted))
	n.None = true
	t.rs.miss(n)
}

// ErrRunStarted is a run told that the twin has started already.
var ErrRunStarted = errors.New("the twin started this workflow run itself")

// checkNotStarted refuses a run that is told again, right for a harness written before the
// twin started any: it would be there twice.
func (p WorkflowRunRequested) checkNotStarted(d *Domain, rs *repoState) error {
	run, ok := rs.checks().started[p.key()]
	if !ok || !d.org.StartsRuns(p.Repo) {
		return nil
	}
	return fmt.Errorf("%w: %w: run %d of %s, for %s. Report on its jobs, or say with a %s that you tell of the repository's runs", eventlog.ErrExists, ErrRunStarted, run, p.Path, p.Event, orgdomain.TypeWorkflowRunsSet)
}

// told forgets the run that couldn't be started and that somebody tells of.
func (rs *repoState) told(p WorkflowRunRequested) {
	i := slices.IndexFunc(rs.notStarted, func(n NotStarted) bool {
		return !n.None && runKey{n.Path, n.Event, n.SHA, n.Branch} == p.key()
	})
	if i >= 0 {
		rs.notStarted = slices.Delete(rs.notStarted, i, i+1)
	}
}

// NotStarted are the runs of a repository that GitHub makes, or may make, and the twin
// didn't, oldest first. The lists of runs and the control plane ask it.
func (d *Domain) NotStarted(repo string) []NotStarted {
	rs := d.current(repo)
	if rs == nil {
		return nil
	}
	return slices.Clone(rs.notStarted)
}

// AllNotStarted are those of every repository, by the event that triggered them.
func (d *Domain) AllNotStarted() []NotStarted {
	out := make([]NotStarted, 0, len(d.repos))
	for _, name := range slices.Sorted(maps.Keys(d.repos)) {
		out = append(out, d.NotStarted(name)...)
	}
	slices.SortStableFunc(out, func(a, b NotStarted) int { return cmp.Compare(a.Seq, b.Seq) })
	return out
}

// StartedRun is the last run that the twin started itself of a workflow at a commit, for an
// event, by its ID. The story builder asks it.
func (d *Domain) StartedRun(repo, path, event, sha string) (run int64, ok bool) {
	rs := d.current(repo)
	if rs == nil {
		return 0, false
	}
	for k, id := range rs.checks().started {
		if k.path == path && k.event == event && k.sha == sha && id > run {
			run, ok = id, true
		}
	}
	return run, ok
}

// vars is the `vars` context of a repository's runs: its configuration variables and its
// organisation's that it may read, as they are when the run is started
// (docs/actions-config.md#the-vars-context).
func (d *Domain) vars(rs *repoState) workflowplan.Value {
	have := d.org.ActionsVariables(rs.fullName)
	fields := make([]workflowplan.Field, len(have))
	for i, v := range have {
		fields[i] = workflowplan.Field{Name: v.Name, Value: workflowplan.Text(v.Value)}
	}
	return workflowplan.Vars(fields...)
}
