// Package workflowplan turns a workflow file that was read (workflowfile) and what is known
// of the run into the jobs that GitHub plans from it, as a run's request has them
// (docs/actions.md#planning-a-run-from-a-file). It has GitHub's expression language, and
// what a matrix makes.
//
// Everything in it is a pure function. What a file asks for that the twin doesn't know, or
// that no page settles, is refused by name: nothing is taken for null, or left out.
package workflowplan

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
)

// Plan is what a run of the workflow starts with.
type Plan struct {
	Title string // the `run-name`; empty if it has none, or only spaces
	Jobs  []Job  // in the file's order, those of a matrix in its own
	// Concurrency is the group that the run waits for its turn in, nil for none.
	Concurrency *Concurrency
}

// Concurrency is a file's `concurrency`, of a run or of a job, worked out.
type Concurrency struct {
	// Group is the name, told apart without its case in the repository.
	Group string `json:"group"`
	// CancelInProgress is that what holds the group is to end, and not only what waits in it.
	CancelInProgress bool `json:"cancel_in_progress,omitempty"`
	// Queue is "max" for one that waits behind those that wait already.
	Queue string `json:"queue,omitempty"`
}

// Job is a job of a run, as the run's request has it (prdomain.PlannedJob).
type Job struct {
	// Key is the job's name in the file (jobs.<job_id>), which Needs of
	// others name. The jobs of a matrix share one.
	Key string `json:"key"`
	// Name is what GitHub shows, and the job's check run's name.
	Name string `json:"name"`
	// MatrixName is the name of a matrix's jobs before the matrix is expanded,
	// with its ${{ matrix.x }} as the file has it: the same for each job of the
	// key. A matrix GitHub skips is never expanded, and is one job of this name.
	// Left out for a job of no matrix; a matrix that has to be skipped and lacks
	// it is refused then.
	MatrixName string `json:"matrix_name,omitempty"`
	// MatrixLabels are, beside it, the labels before the matrix is expanded, where they
	// name it: ${{ matrix.os }}. The same for each job of the key.
	MatrixLabels []string `json:"matrix_labels,omitempty"`
	// Matrix has the values of its matrix that are the job's, by their names (os, os.name).
	// Only a runner rule asks for them.
	Matrix map[string]string `json:"matrix,omitempty"`
	// Labels are its runs-on. Only a job GitHub skips may have none (observed); a
	// write that would queue one without is refused.
	Labels []string `json:"labels,omitempty"`
	// Needs are the keys of the jobs that have to be over first.
	Needs []string `json:"needs,omitempty"`
	When  When     `json:"when,omitempty"`
	// If is when it runs, where no word of When says it: an expression in GitHub's
	// language, of the status functions and of what the jobs it needs came to,
	// needs.<job_id>.result and needs.<job_id>.outputs. As in a file, one without a status
	// function is asked only if success() holds too.
	If string `json:"if,omitempty"`
	// ContinueOnError keeps the job's failure from failing the run.
	ContinueOnError bool `json:"continue_on_error,omitempty"`
	// FailFast is whether a matrix's other jobs are cancelled once this one fails, the
	// same for each job of the key. Left out it is true, GitHub's default.
	FailFast *bool `json:"fail_fast,omitempty"`
	// TimeoutMinutes is how long the job may run: 0 is GitHub's default.
	TimeoutMinutes int `json:"timeout_minutes,omitempty"`
	// MaxParallel is how many jobs of its matrix are let at once, the same for each job of
	// the key, 0 for all (`max-parallel`).
	MaxParallel int `json:"max_parallel,omitempty"`
	// Concurrency is the group it waits for its turn in, nil for none.
	Concurrency *Concurrency `json:"concurrency,omitempty"`
	// Permissions are what its token may do (`permissions:` of the job, else of the
	// workflow), by the App permissions' names, pull_requests, each at read or write. One
	// that isn't there is none, so {} is a token that may do nothing, and left out they are
	// the repository's defaults.
	Permissions map[string]string `json:"permissions,omitzero"`
	// Environment is what the job deploys to, nil for none.
	Environment *Environment `json:"environment,omitempty"`
}

// Environment is a job's `environment`, worked out.
type Environment struct {
	Name string `json:"name"`
	// URL is the file's, where it is no expression, and URLExpr one that is, as the file
	// has it: it may read what the job's steps say, which only its runner knows.
	URL     string `json:"url,omitempty"`
	URLExpr string `json:"url_expr,omitempty"`
	// NoDeployment is `deployment: false`: the job makes no deployment.
	NoDeployment bool `json:"no_deployment,omitempty"`
}

// Of plans a run of a workflow, or gives every reason it can't, never both. If an
// expression is wrong wherever it is reached, those are the only reasons given. GitHub's
// come first.
func Of(w workflowfile.Workflow, c Context) (Plan, []Refusal) {
	p := newPlanner(c)
	p.workflow(w)
	var out Plan
	if len(p.refusals) == 0 {
		out = p.plan(w)
	}
	if len(p.refusals) == 0 {
		return out, nil
	}
	slices.SortStableFunc(p.refusals, func(a, b Refusal) int { return rank(a) - rank(b) })
	return Plan{}, p.refusals
}

// Names are the names that the checks of a workflow's run would have, as far as they can be
// told: for a run that can't be planned, or be made. A job whose name isn't known is left
// out, as is one that is certain to be skipped, and one that calls a workflow, whose checks
// have the names of that one's jobs.
func Names(w workflowfile.Workflow, c Context) []string {
	p := newPlanner(c)
	p.workflow(w)
	if len(p.refusals) > 0 {
		return nil
	}
	p.names = true
	var out []string
	for i, j := range w.Jobs {
		j.RunsOn, j.ContinueOnError, j.Timeout = nil, workflowfile.Flag{}, workflowfile.Count{} // nothing of a name
		if j.Strategy != nil {
			strategy := *j.Strategy
			strategy.MaxParallel = workflowfile.Count{}
			j.Strategy = &strategy
		}
		j.Concurrency = nil
		w.Jobs = slices.Clone(w.Jobs)
		w.Jobs[i] = j
	}
	for _, j := range p.plan(w).Jobs {
		if j.When != WhenNever {
			out = append(out, j.Name)
		}
	}
	return out
}

func rank(r Refusal) int {
	if r.Reason.Whose() == workflowfile.GitHub {
		return 0
	}
	return 1
}

type planner struct {
	checker

	context Context
	github  Value // context's, as every expression reads it
	spent   *int
	names   bool            // only the jobs' names are asked for (Names)
	fates   map[string]fate // by job
	jobs    map[string][]Job
	// permissions are the workflow's, for a job without its own.
	permissions *workflowfile.Permissions
}

func newPlanner(c Context) *planner {
	return &planner{context: c, github: c.github(), spent: new(int), fates: map[string]fate{}, jobs: map[string][]Job{}}
}

func (p *planner) evaluator(needs Value) *evaluator {
	return &evaluator{spent: p.spent, contexts: map[string]Value{
		ctxGitHub: p.github, ctxInputs: p.context.Inputs, ctxVars: p.context.Vars, ctxNeeds: needs,
	}}
}

func (p *planner) plan(w workflowfile.Workflow) Plan {
	var out Plan
	title, _ := p.text("run-name", w.RunName, p.evaluator(Map()))
	if strings.TrimSpace(title) != "" {
		out.Title = title
	}
	if !p.names {
		out.Concurrency, _ = p.concurrency("concurrency", w.Concurrency, p.evaluator(Map()))
	}
	p.permissions = w.Permissions
	// Those that a job needs come first, as it asks what became of them.
	byID := map[string]workflowfile.Job{}
	for _, j := range w.Jobs {
		byID[j.ID] = j
	}
	var visit func(j workflowfile.Job)
	visit = func(j workflowfile.Job) {
		if _, done := p.fates[j.ID]; done {
			return
		}
		p.fates[j.ID] = fate{} // a job isn't among those it needs (workflowfile.Read)
		for _, need := range j.Needs {
			visit(byID[need])
		}
		p.jobs[j.ID] = p.job(j)
	}
	for _, j := range w.Jobs {
		visit(j)
	}
	for _, j := range w.Jobs {
		out.Jobs = append(out.Jobs, p.jobs[j.ID]...)
	}
	return out
}

// text works out a text of the file. ok is false if it was refused.
func (p *planner) text(at, text string, e *evaluator) (out string, ok bool) {
	v := e.text(text)
	out, ok = v.cast()
	if !ok {
		p.usable(at, v, workflowfile.KindText, "a text")
	}
	return out, ok
}

// concurrency works out a group, nil for none.
func (p *planner) concurrency(at string, c *workflowfile.Concurrency, e *evaluator) (*Concurrency, bool) {
	if c == nil {
		return nil, true
	}
	group, ok := p.text(at+".group", c.Group, e)
	cancel, okCancel := p.flag(at+".cancel-in-progress", c.CancelInProgress, e)
	out := &Concurrency{Group: group, CancelInProgress: cancel}
	switch {
	case !ok || !okCancel:
		return nil, false
	case strings.TrimSpace(group) == "":
		p.refuse(at+".group", Refusal{Reason: ValueUnusable, Detail: "it comes to an empty name"})
		return nil, false
	case c.Queue != queueMax:
		return out, true
	case cancel: // written out it is refused as it is read
		p.refuse(at+".cancel-in-progress", Refusal{Reason: ValueUnusable, Detail: "it comes to true, which GitHub doesn't allow with queue: max"})
		return nil, false
	}
	out.Queue = queueMax
	return out, true
}

const queueMax = "max"

// job plans a job: one for each of its matrix's combinations. One that is certain to be
// skipped is planned for what is shown of it.
func (p *planner) job(j workflowfile.Job) []Job {
	at := "jobs." + j.ID
	if *p.spent > maxSpent {
		p.refuse("jobs", Refusal{Reason: TooMuch, Detail: "the file has too many jobs, or its expressions make too much"})
		return nil
	}
	when, ok := p.condition(j.ID, j.If, j.Needs)
	switch {
	case ok:
	case !p.names:
		return nil
	default:
		when = Condition{When: WhenAlways}
	}
	never := when.When == WhenNever
	f := p.above(j.Needs)
	f.never = never
	p.fates[j.ID] = f
	base := Job{Key: j.ID, MatrixName: j.MatrixName(), Needs: j.Needs, When: when.When, If: when.If}
	if p.names && j.Call != nil || !p.names && !never && !p.plannable(at, j) {
		return nil
	}
	if !never { // a job that is skipped has no token
		base.Permissions = cmp.Or(j.Permissions, p.permissions).Levels()
	}
	e := p.evaluator(p.needed(j.Needs))
	e.contexts[ctxMatrix] = Map()
	e.contexts[ctxStrategy] = waits(ValueUnknown, "no page says what `strategy` is in a job without a matrix")
	if base.MatrixName == "" {
		if job, ok := p.one(at, j, base, e, nil); ok {
			return []Job{job}
		}
		return nil
	}
	if readsMatrix(j.RunsOn) {
		base.MatrixLabels = j.RunsOn.Labels
	}
	if never { // it is one job, and its matrix shows as the file has it
		base.Name = base.MatrixName
		if base.MatrixLabels != nil && j.RunsOn.Group == "" {
			base.Labels = base.MatrixLabels
			return []Job{base}
		}
		base.Labels, ok = p.labels(at+".runs-on", j.RunsOn, e)
		if !ok {
			return nil
		}
		return []Job{base}
	}
	return p.several(at, j, base, e)
}

// plannable refuses what a run's request has no words for.
func (p *planner) plannable(at string, j workflowfile.Job) bool {
	before := len(p.refusals)
	if j.Call != nil {
		p.refuse(at+".uses", Refusal{Reason: CallUnplanned, Detail: "the jobs of a workflow that a job calls aren't planned"})
	}
	return len(p.refusals) == before
}

func readsMatrix(r *workflowfile.RunsOn) bool {
	return r != nil && slices.ContainsFunc(append([]string{r.Group}, r.Labels...), textReadsMatrix)
}

func textReadsMatrix(text string) bool {
	parts, _ := pieces(text) // checked
	return slices.ContainsFunc(parts, func(part piece) bool {
		return part.expr != nil && part.expr.has(opName, ctxMatrix, ctxStrategy)
	})
}

// several is a job for each combination of a matrix.
func (p *planner) several(at string, j workflowfile.Job, base Job, e *evaluator) []Job {
	at += ".strategy"
	m, ok := p.matrix(at+".matrix", *j.Strategy.Matrix, e)
	if !ok {
		return nil
	}
	combinations, ok := p.expand(at+".matrix", m, e)
	if !ok {
		return nil
	}
	failFast, ok := p.flag(at+".fail-fast", j.Strategy.FailFast, e)
	if !ok {
		return nil
	}
	if !failFast {
		base.FailFast = &failFast
	}
	total := len(combinations)
	parallel, ok := p.count(at+".max-parallel", j.Strategy.MaxParallel, e)
	switch {
	case !ok:
		return nil
	case parallel == 0:
		parallel = total
	case parallel < total && base.When != WhenNever:
		base.MaxParallel = parallel
	}
	if j.Name != "" && strings.Contains(j.Name, "${{") && !textReadsMatrix(j.Name) {
		p.refuse("jobs."+j.ID+".name", Refusal{Reason: NameUnclear, Detail: "a matrix's name with an expression that reads neither `matrix` nor `strategy`: whether its values are added isn't known"})
		return nil
	}
	var out []Job
	for i, combination := range combinations {
		e.contexts[ctxMatrix] = Value{kind: workflowfile.KindMap, object: combination}
		e.contexts[ctxStrategy] = Map(
			Field{"fail-fast", Bool(failFast)}, Field{"job-index", Number(float64(i))},
			Field{"job-total", Number(float64(total))}, Field{"max-parallel", Number(float64(parallel))},
		)
		job, ok := p.one("jobs."+j.ID, j, base, e, leaves(e.contexts[ctxMatrix]))
		if !ok {
			return nil // the others would be refused for the same
		}
		if job.When != WhenNever { // which no runner gets
			job.Matrix = map[string]string{}
			named(job.Matrix, "", e.contexts[ctxMatrix])
		}
		out = append(out, job)
	}
	return out
}

// one is a job without a matrix, or of one combination, whose values are given.
func (p *planner) one(at string, j workflowfile.Job, job Job, e *evaluator, values []string) (Job, bool) {
	if !e.spend(maxSpent / 50_000) { // which is more jobs than a check suite can have
		p.refuse(at, Refusal{Reason: TooMuch, Detail: "the file has too many jobs"})
		return Job{}, false
	}
	named, ok := p.text(at+".name", j.Name, e)
	switch {
	case !ok:
	case strings.TrimSpace(named) == "":
		job.Name = defaultName(j.ID, values)
	case strings.Contains(j.Name, "${{"):
		job.Name = named
	default:
		job.Name = defaultName(j.Name, values)
	}
	labels, okLabels := p.labels(at+".runs-on", j.RunsOn, e)
	job.Labels = labels
	if job.When == WhenNever {
		return job, ok && okLabels
	}
	var okFlag, okTimeout bool
	job.ContinueOnError, okFlag = p.flag(at+".continue-on-error", j.ContinueOnError, e)
	job.TimeoutMinutes, okTimeout = p.count(at+".timeout-minutes", j.Timeout, e)
	group, okGroup := p.concurrency(at+".concurrency", j.Concurrency, e)
	job.Concurrency = group
	env, okEnv := p.environment(at+".environment", j.Environment, e)
	job.Environment = env
	return job, ok && okLabels && okFlag && okTimeout && okGroup && okEnv
}

// environment works out what a job deploys to, nil for none.
func (p *planner) environment(at string, env *workflowfile.Environment, e *evaluator) (*Environment, bool) {
	if env == nil {
		return nil, true
	}
	name, ok := p.text(at+".name", env.Name, e)
	deploys, okFlag := p.flag(at+".deployment", env.Deployment, e)
	switch {
	case !ok || !okFlag:
		return nil, false
	case strings.TrimSpace(name) == "":
		p.refuse(at+".name", Refusal{Reason: ValueUnusable, Detail: "it comes to an empty name"})
		return nil, false
	}
	out := &Environment{Name: name, URL: env.URL, NoDeployment: !deploys}
	if strings.Contains(env.URL, "${{") {
		out.URL, out.URLExpr = "", env.URL
	}
	return out, true
}

// maxName is how long the name that GitHub gives a matrix's job may be (believed, A40).
const maxName = 100

// defaultName is a job's name with the values of its matrix after it, if it has any.
func defaultName(name string, values []string) string {
	if len(values) == 0 {
		return name
	}
	name += " (" + strings.Join(values, ", ") + ")"
	if runes := []rune(name); len(runes) > maxName {
		const dots = "..."
		return string(runes[:maxName-len(dots)]) + dots
	}
	return name
}

// labels works out what a job runs on. A label alone may be an expression that gives
// several. A job that calls a workflow has none.
func (p *planner) labels(at string, r *workflowfile.RunsOn, e *evaluator) ([]string, bool) {
	if r == nil {
		return nil, true
	}
	if r.Group != "" {
		p.refuse(at+".group", Refusal{Reason: RunnerGroupUnplanned, Detail: "a run can't be told that a job runs on a group of runners"})
		return nil, false
	}
	var values []Value
	for _, label := range r.Labels {
		v := e.text(label)
		if v.kind == workflowfile.KindList && len(r.Labels) == 1 {
			values = v.list.items
			break
		}
		values = append(values, v)
	}
	if len(values) == 0 {
		p.refuse(at, Refusal{Reason: ValueUnusable, Detail: "it comes to no label"})
		return nil, false
	}
	labels := make([]string, len(values))
	for i, v := range values {
		text, ok := v.cast()
		if !ok {
			p.usable(at, v, workflowfile.KindText, "a text")
			return nil, false
		}
		if labels[i] = text; strings.TrimSpace(text) == "" {
			p.refuse(at, Refusal{Reason: ValueUnusable, Detail: "it comes to an empty label"})
			return nil, false
		}
	}
	return labels, true
}

func (p *planner) flag(at string, f workflowfile.Flag, e *evaluator) (out, ok bool) {
	if f.Expr == "" {
		return f.Value, true
	}
	v := e.text(f.Expr)
	return v.truth, p.usable(at, v, workflowfile.KindBool, "true or false")
}

func (p *planner) count(at string, c workflowfile.Count, e *evaluator) (int, bool) {
	if c.Expr == "" {
		return c.Value, true
	}
	v := e.text(c.Expr)
	if !p.usable(at, v, workflowfile.KindNumber, "a number") {
		return 0, false
	}
	if v.number < 1 || v.number > math.MaxInt32 || v.number != math.Trunc(v.number) {
		p.refuse(at, Refusal{Reason: ValueUnusable, Detail: numberText(v.number) + " isn't a whole number above 0"})
		return 0, false
	}
	return int(v.number), true
}
