// Package workflowfile reads a GitHub Actions workflow file as GitHub's service does, for
// what it starts and queues, or says by name why it doesn't
// (docs/actions.md#reading-a-workflow-file).
//
// It is a pure function of the text. It evaluates nothing: an expression, `${{ … }}`, is
// left in the text it is in, for whoever knows the event.
package workflowfile

import (
	"cmp"
	"slices"
	"strings"
)

// Workflow is a file that was read whole.
type Workflow struct {
	Name    string // empty if it has none (NameOf)
	RunName string // empty if it has none, or only spaces; may have expressions
	On      []Trigger
	Jobs    []Job // in the file's order

	Permissions *Permissions // nil if it doesn't say
	Concurrency *Concurrency

	// Kept names the attributes that only a runner reads, and that aren't looked into.
	Kept []string
}

// Trigger is an event that starts the workflow. What it says of itself is nil where the
// file doesn't.
type Trigger struct {
	Event string
	Types []string `json:",omitempty"` // of activity. nil: the event's default ones

	// Patterns of what the event is about. Of a filter and its Ignore, one at most is set.
	Branches       []string `json:",omitempty"`
	BranchesIgnore []string `json:",omitempty"`
	Tags           []string `json:",omitempty"`
	TagsIgnore     []string `json:",omitempty"`
	Paths          []string `json:",omitempty"`
	PathsIgnore    []string `json:",omitempty"`

	Schedules []Schedule `json:",omitempty"` // of `schedule`
	Workflows []string   `json:",omitempty"` // of `workflow_run`: patterns of names
	Names     []string   `json:",omitempty"` // of `image_version`: patterns
	Versions  []string   `json:",omitempty"` // the same
	Inputs    []Input    `json:",omitempty"` // of `workflow_dispatch` and `workflow_call`
	Secrets   []Secret   `json:",omitempty"` // of `workflow_call`
	Outputs   []Output   `json:",omitempty"` // the same
}

// Schedule is a time the workflow starts at.
type Schedule struct {
	Cron     string // five fields, checked
	Timezone string `json:",omitempty"` // an IANA name, not checked; empty for UTC
}

// Input is something the workflow is started or called with.
type Input struct {
	Name        string
	Type        string   // `string` if it doesn't say
	Description string   `json:",omitempty"`
	Required    bool     `json:",omitempty"`
	Default     *Value   `json:",omitempty"` // nil if it has none
	Options     []string `json:",omitempty"` // of a `choice`
}

// Secret is one that a called workflow takes.
type Secret struct {
	Name        string
	Description string `json:",omitempty"`
	Required    bool   `json:",omitempty"`
}

// Output is what a called workflow gives, from an expression.
type Output struct {
	Name        string
	Description string `json:",omitempty"`
	Value       string
}

// Flag is true or false, or an expression for it.
type Flag struct {
	Value bool   // if Expr is empty
	Expr  string `json:",omitempty"`
}

// Count is a whole number above 0, or an expression for it. Both are empty if the file
// doesn't say.
type Count struct {
	Value int    `json:",omitempty"`
	Expr  string `json:",omitempty"`
}

// Permissions are what the jobs' token may do. Those that aren't among Scopes are none.
type Permissions struct {
	All    string  `json:",omitempty"` // `read` or `write`, of `read-all` and `write-all`
	Scopes []Scope `json:",omitempty"`
}

// Levels are the permissions by the names that an App's have, `pull_requests`, each at
// `read` or `write`, and nil if the file has none: one that is none isn't there. `read-all`
// and `write-all` are of every permission there is, `vulnerability-alerts` at read (the page
// says so), and `read-all` not of those that can't be read (believed).
func (p *Permissions) Levels() map[string]string {
	if p == nil {
		return nil
	}
	out := map[string]string{}
	set := func(name, access string) { out[strings.ReplaceAll(name, "-", "_")] = access }
	for _, s := range p.Scopes {
		if s.Access != "none" {
			set(s.Name, s.Access)
		}
	}
	if p.All == "" {
		return out
	}
	for name, access := range scopes() {
		switch {
		case slices.Contains(access, p.All):
			set(name, p.All)
		case p.All == "write":
			set(name, "read")
		}
	}
	return out
}

// Scope is one permission.
type Scope struct{ Name, Access string }

// Concurrency is the group that a run or a job waits for its turn in.
type Concurrency struct {
	Group            string // may have expressions
	CancelInProgress Flag
	Queue            string // `single` if it doesn't say, or `max`
}

// Job is a job of the file, before its matrix is expanded.
type Job struct {
	ID    string
	Name  string   `json:",omitempty"` // as written, with its expressions; empty if it has none
	Needs []string `json:",omitempty"` // IDs of other jobs of the file
	If    string   `json:",omitempty"` // an expression, in `${{ }}` or not; empty if it has none

	// A job runs on a runner, or calls a workflow: one of the two is set.
	RunsOn *RunsOn `json:",omitempty"`
	Call   *Call   `json:",omitempty"`

	Strategy        *Strategy `json:",omitempty"`
	ContinueOnError Flag
	Timeout         Count
	Permissions     *Permissions `json:",omitempty"`
	Concurrency     *Concurrency `json:",omitempty"`
	Environment     *Environment `json:",omitempty"`

	// Kept is as Workflow's. Of the steps, their attributes' names are checked.
	Kept []string
}

// MatrixName is the name of a matrix's jobs before the matrix is expanded, which GitHub
// gives a matrix it skips (prdomain.PlannedJob.MatrixName): `test (${{ matrix.os }})`, or
// the job's ID if it has no name. It is empty for a job without a matrix.
func (j Job) MatrixName() string {
	if j.Strategy == nil || j.Strategy.Matrix == nil {
		return ""
	}
	return cmp.Or(j.Name, j.ID)
}

// RunsOn is what a job asks of its runner. A label that is an expression may stand for
// several.
type RunsOn struct {
	Group  string   `json:",omitempty"`
	Labels []string `json:",omitempty"`
}

// Call is a workflow that a job calls.
type Call struct {
	Uses           string
	With           []Field `json:",omitempty"`
	Secrets        []Field `json:",omitempty"`
	InheritSecrets bool    `json:",omitempty"`
}

// Environment is what a job deploys to.
type Environment struct {
	Name string // may have expressions
	URL  string `json:",omitempty"`
	// Deployment is whether the job makes a deployment: true if it doesn't say.
	Deployment Flag
}

// Strategy is how a job is made several.
type Strategy struct {
	Matrix      *Matrix `json:",omitempty"`
	FailFast    Flag    // true if it doesn't say
	MaxParallel Count
}

// Matrix is what a job is made several by. Its combinations are its variables', less
// Exclude, and with Include after that.
type Matrix struct {
	Expr      string // the whole matrix, if it is an expression
	Variables []Variable

	Include     []Combination `json:",omitempty"`
	IncludeExpr string        `json:",omitempty"`
	Exclude     []Combination `json:",omitempty"`
	ExcludeExpr string        `json:",omitempty"`
}

// Variable is a variable of a matrix, and the values it takes: Expr, if they are an
// expression.
type Variable struct {
	Name   string
	Values []Value `json:",omitempty"`
	Expr   string  `json:",omitempty"`
}

// Combination is one of a matrix's.
type Combination []Field

// Read reads a workflow file. It gives the workflow, or every reason it can't be read,
// never both. GitHub's own refusals come first, so the first one says whose the answer
// is. After that, those of the format are before those of what the workflow says, each in
// the file's order.
func Read(text []byte) (Workflow, []Refusal) {
	w, _, refusals := read(text)
	return w, refusals
}

// NameOf is the name GitHub lists a workflow with: its file's, or the file's path for one
// that has none (documented) or that GitHub refuses (believed). If it has a name and only
// the twin refuses the file, which of the two GitHub shows isn't known: the name is empty,
// and refusals say why.
func NameOf(path string, text []byte) (name string, refusals []Refusal) {
	w, root, refusals := read(text)
	_, named := root.get("name")
	switch {
	case len(refusals) == 0:
		return cmp.Or(w.Name, path), nil
	case refusals[0].Reason.Whose() == GitHub, root.kind == KindMap && !named:
		return path, nil
	}
	return "", refusals
}

func read(text []byte) (Workflow, value, []Refusal) {
	r := &reader{}
	root, ok := r.parse(text)
	var w Workflow
	if ok {
		w = r.workflow(root)
	}
	if len(r.refusals) == 0 {
		return w, root, nil
	}
	slices.SortStableFunc(r.refusals, func(a, b Refusal) int { return rank(a) - rank(b) })
	return Workflow{}, root, r.refusals
}

func rank(r Refusal) int {
	if r.Reason.Whose() == GitHub {
		return 0
	}
	return 1
}
