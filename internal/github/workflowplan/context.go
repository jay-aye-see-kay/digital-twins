package workflowplan

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
)

// Context is what the twin knows of the run that a file is planned for. What is left out
// isn't known: an expression whose outcome depends on it is refused by name.
type Context struct {
	// GitHub is the properties of `github`, by the names of the page on contexts. `event`
	// is the payload of the webhook that triggered the run.
	GitHub map[string]Value
	// Inputs is `inputs`: Map() for a run that wasn't dispatched or called, which has none.
	Inputs Value
	// Vars is `vars`: the configuration variables of the repository and its organisation,
	// as Vars gives them.
	Vars Value
}

// Vars is the `vars` context of the variables given, by name and value: one that isn't
// set is an empty text (documented: "If a configuration variable has not been set, the
// return value of a context referencing the variable will be an empty string").
func Vars(variables ...Field) Value {
	return MapOr(Text(""), variables...)
}

// The contexts, as the page names them.
const (
	ctxGitHub   = "github"
	ctxInputs   = "inputs"
	ctxMatrix   = "matrix"
	ctxNeeds    = "needs"
	ctxStrategy = "strategy"
	ctxVars     = "vars"
	ctxEnv      = "env"
	ctxJob      = "job"
	ctxJobs     = "jobs"
	ctxRunner   = "runner"
	ctxSecrets  = "secrets"
	ctxSteps    = "steps"
)

func contextNames() []string {
	return []string{
		ctxGitHub, ctxEnv, ctxVars, ctxJob, ctxJobs, ctxSteps, ctxRunner, ctxSecrets, ctxStrategy, ctxMatrix, ctxNeeds, ctxInputs,
	}
}

// properties are those of `github` on the page, but for the ones below.
func properties() []string {
	return []string{
		"actor", "actor_id", "api_url", "base_ref", "event", "event_name", "graphql_url", "head_ref", "ref", "ref_name",
		"ref_protected", "ref_type", "repository", "repository_id", "repository_owner", "repository_owner_id", "repositoryUrl",
		"retention_days", "run_id", "run_number", "run_attempt", "secret_source", "server_url", "sha", "triggering_actor",
		"workflow", "workflow_ref", "workflow_sha",
	}
}

// runners are the properties of `github` that are about a step, or a file on the runner.
func runners() []string {
	return []string{
		"action", "action_path", "action_ref", "action_repository", "action_status", "artifacts", "artifacts_list", "env",
		"event_path", "path", "workspace",
	}
}

// inSteps are those that are "only available within the execution steps of a job.
// Otherwise, the value of this property will be null".
func inSteps() []string { return []string{"job", "token"} }

// GitHubProperties are the properties of `github` that GitHub works out, and those that are
// a step's: the rest are of a file on the runner.
func GitHubProperties() []string { return append(properties(), inSteps()...) }

// github is the `github` context. A property that isn't on the page isn't there, and so is
// null.
func (c Context) github() Value {
	fields := make([]Field, 0, len(properties())+len(runners())+len(inSteps()))
	for _, name := range properties() {
		fields = append(fields, Field{name, c.GitHub[name]})
	}
	for _, name := range runners() {
		fields = append(fields, Field{name, Value{kind: kindLater, later: &later{why: []Refusal{
			{Reason: RunnerOnly, Detail: "only a runner knows `github." + name + "`"},
		}}}})
	}
	for _, name := range inSteps() {
		fields = append(fields, Field{name, Null()})
	}
	return Map(fields...)
}

// place is an attribute that takes expressions, with what the page on contexts allows in
// it.
type place struct {
	key       string // as the page has it
	contexts  []string
	functions []string // of those that aren't allowed everywhere
}

func places() []place {
	run := []string{ctxGitHub, ctxInputs, ctxVars}
	asked := append(slices.Clone(run), ctxNeeds) // before the matrix
	job := append(slices.Clone(asked), ctxStrategy, ctxMatrix)
	return []place{
		{key: "run-name", contexts: run},
		{key: "concurrency", contexts: run},
		{key: "jobs.<job_id>.concurrency", contexts: job},
		{key: "jobs.<job_id>.continue-on-error", contexts: job},
		{key: "jobs.<job_id>.environment", contexts: job},
		{key: "jobs.<job_id>.environment.url", contexts: append(slices.Clone(job), ctxJob, ctxRunner, ctxEnv, ctxSteps)},
		{key: placeIf, contexts: asked, functions: []string{fnAlways, fnCancelled, fnSuccess, fnFailure}},
		{key: "jobs.<job_id>.name", contexts: job},
		{key: "jobs.<job_id>.runs-on", contexts: job},
		{key: "jobs.<job_id>.secrets.<secret_id>", contexts: append(slices.Clone(job), ctxSecrets)},
		{key: "jobs.<job_id>.strategy", contexts: asked},
		{key: "jobs.<job_id>.timeout-minutes", contexts: job},
		{key: "jobs.<job_id>.with.<input_id>", contexts: job},
		{key: "on.workflow_call.inputs.<inputs_id>.default", contexts: run},
		{key: "on.workflow_call.outputs.<output_id>.value", contexts: append(slices.Clone(run), ctxJobs)},
	}
}

const placeIf = "jobs.<job_id>.if"

// check refuses what an expression can't have where it is, whether it would be reached or
// not.
func (p place) check(n *node) []Refusal {
	var out []Refusal
	n.walk(func(n *node) {
		switch n.op {
		case opName:
			switch {
			case !slices.Contains(contextNames(), n.text):
				out = append(out, Refusal{Reason: NameUnknown, Detail: fmt.Sprintf("`%s` is no context", n.text)})
			case !slices.Contains(p.contexts, n.text):
				out = append(out, Refusal{Reason: ContextUnavailable, Detail: fmt.Sprintf("the context `%s` isn't available in `%s`", n.text, p.key)})
			}
		case opCall:
			f := n.call
			switch {
			case f.name == "":
				out = append(out, Refusal{Reason: NameUnknown, Detail: fmt.Sprintf("`%s` is no function", n.text)})
			case f.where != "" && !slices.Contains(p.functions, f.name):
				out = append(out, Refusal{Reason: FunctionUnavailable, Detail: fmt.Sprintf("the function `%s` isn't available in `%s`", f.name, p.key)})
			case len(n.args) < f.min, f.max >= 0 && len(n.args) > f.max:
				out = append(out, Refusal{Reason: ArgumentsWrong, Detail: fmt.Sprintf("`%s` with %d arguments", f.name, len(n.args))})
			}
		case opLiteral, opIndex, opStar, opNot, opCompare, opAnd, opOr:
		}
	})
	return out
}

// checker goes over every expression of a file that isn't a runner's.
type checker struct{ refusals []Refusal }

func (c *checker) refuse(at string, refusals ...Refusal) {
	for _, r := range refusals {
		r.At = at
		if !slices.Contains(c.refusals, r) {
			c.refusals = append(c.refusals, r)
		}
	}
}

// text checks a text at a place of the page.
func (c *checker) text(key, at, text string) {
	if !strings.Contains(text, "${{") {
		return
	}
	parts, why := pieces(text)
	if why != nil {
		c.refuse(at, *why)
		return
	}
	c.nodes(key, at, parts)
}

func (c *checker) nodes(key, at string, parts []piece) {
	all := places()
	i := slices.IndexFunc(all, func(p place) bool { return p.key == key })
	for _, part := range parts {
		if part.expr != nil {
			c.refuse(at, all[i].check(part.expr)...)
		}
	}
}

// value checks a value whose shape is its author's.
func (c *checker) value(key, at string, v workflowfile.Value) {
	c.text(key, at, v.Text)
	for i, item := range v.Items {
		c.value(key, fmt.Sprintf("%s[%d]", at, i), item)
	}
	c.fields(key, at, v.Fields)
}

func (c *checker) fields(key, at string, fields []workflowfile.Field) {
	for _, f := range fields {
		if strings.Contains(f.Name, "${{") {
			c.refuse(at, Refusal{Reason: ValueUnusable, Detail: "an expression as the name of an attribute"})
		}
		c.value(key, at+"."+f.Name, f.Value)
	}
}

func (c *checker) concurrency(key, at string, group *workflowfile.Concurrency) {
	if group != nil {
		c.text(key, at+".group", group.Group)
		c.text(key, at+".cancel-in-progress", group.CancelInProgress.Expr)
	}
}

func (c *checker) workflow(w workflowfile.Workflow) {
	c.text("run-name", "run-name", w.RunName)
	c.concurrency("concurrency", "concurrency", w.Concurrency)
	for _, t := range w.On {
		if t.Event != "workflow_call" {
			continue
		}
		for _, in := range t.Inputs {
			if in.Default != nil {
				c.value("on.workflow_call.inputs.<inputs_id>.default", "on.workflow_call.inputs."+in.Name+".default", *in.Default)
			}
		}
		for _, out := range t.Outputs {
			c.text("on.workflow_call.outputs.<output_id>.value", "on.workflow_call.outputs."+out.Name+".value", out.Value)
		}
	}
	for _, j := range w.Jobs {
		c.job(j)
	}
}

func (c *checker) job(j workflowfile.Job) {
	const of = "jobs.<job_id>."
	at := "jobs." + j.ID + "."
	c.text(of+"name", at+"name", j.Name)
	if j.If != "" {
		if n, why := condition(j.If); why != nil {
			c.refuse(at+"if", *why)
		} else {
			c.nodes(placeIf, at+"if", []piece{{expr: n}})
		}
	}
	c.text(of+"continue-on-error", at+"continue-on-error", j.ContinueOnError.Expr)
	c.text(of+"timeout-minutes", at+"timeout-minutes", j.Timeout.Expr)
	c.concurrency(of+"concurrency", at+"concurrency", j.Concurrency)
	if j.RunsOn != nil {
		c.text(of+"runs-on", at+"runs-on.group", j.RunsOn.Group)
		for _, label := range j.RunsOn.Labels {
			c.text(of+"runs-on", at+"runs-on", label)
		}
	}
	if j.Environment != nil {
		c.text(of+"environment", at+"environment", j.Environment.Name)
		c.text(of+"environment", at+"environment.deployment", j.Environment.Deployment.Expr)
		c.text(of+"environment.url", at+"environment.url", j.Environment.URL)
	}
	if j.Call != nil {
		c.fields(of+"with.<input_id>", at+"with", j.Call.With)
		c.fields(of+"secrets.<secret_id>", at+"secrets", j.Call.Secrets)
	}
	if j.Strategy != nil {
		c.strategy(of+"strategy", at+"strategy", *j.Strategy)
	}
}

func (c *checker) strategy(key, at string, s workflowfile.Strategy) {
	c.text(key, at+".fail-fast", s.FailFast.Expr)
	c.text(key, at+".max-parallel", s.MaxParallel.Expr)
	m := s.Matrix
	if m == nil {
		return
	}
	at += ".matrix"
	c.text(key, at, m.Expr)
	for _, v := range m.Variables {
		c.text(key, at+"."+v.Name, v.Expr)
		for i, item := range v.Values {
			c.value(key, fmt.Sprintf("%s.%s[%d]", at, v.Name, i), item)
		}
	}
	c.text(key, at+".include", m.IncludeExpr)
	c.text(key, at+".exclude", m.ExcludeExpr)
	for i, entry := range m.Include {
		c.fields(key, fmt.Sprintf("%s.include[%d]", at, i), entry)
	}
	for i, entry := range m.Exclude {
		c.fields(key, fmt.Sprintf("%s.exclude[%d]", at, i), entry)
	}
}
