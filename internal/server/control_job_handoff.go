package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
)

// A job as a runner is handed it (card 365, docs/actions.md#handing-a-job-to-a-runner):
// what GitHub gives a runner inside its own protocol, beside the token.

type jobHandOffJSON struct {
	Job    int64  `json:"job"`
	Key    string `json:"key"`
	Name   string `json:"name"`
	Status string `json:"status"`
	// Stopping is that its runner was asked to stop it.
	Stopping        bool     `json:"stopping"`
	Repository      string   `json:"repository"`
	Labels          []string `json:"labels"`
	TimeoutMinutes  int      `json:"timeout_minutes"`
	ContinueOnError bool     `json:"continue_on_error"`
	Run             struct {
		ID      int64 `json:"id"`
		Number  int   `json:"number"`
		Attempt int   `json:"attempt"`
	} `json:"run"`
	Workflow struct {
		Path string `json:"path"`
		// SHA is the commit that the file was read from, and Text the file.
		SHA  string `json:"sha"`
		Text string `json:"text"`
	} `json:"workflow"`
	// Contexts are `github`, `inputs`, `vars`, `secrets`, `needs`, `matrix` and `strategy`, as far as the twin
	// knows them, and Unknown the places in them of what it doesn't (workflowplan.Told).
	Contexts json.RawMessage `json:"contexts"`
	Unknown  []string        `json:"unknown"`
}

func (c *ownControl) jobHandOff(w http.ResponseWriter, r *http.Request) {
	job, err := strconv.ParseInt(r.URL.Query().Get("job"), 10, 64)
	if err != nil || job <= 0 || len(r.URL.Query()) != 1 {
		control.Fail(w, fmt.Errorf("%w: want a job by its ID, as in ?job=292", control.ErrBadRequest))
		return
	}
	h, err := c.twin.JobHandOff(r.Context(), job)
	if err != nil {
		control.Fail(w, err)
		return
	}
	out := jobHandOffJSON{
		Job: h.Job, Key: h.Planned.Key, Name: h.Planned.Name, Status: string(h.Status), Stopping: h.Stopping, Repository: h.Repo,
		Labels: append([]string{}, h.Planned.Labels...), TimeoutMinutes: h.Planned.TimeoutMinutes, ContinueOnError: h.Planned.ContinueOnError,
	}
	if out.TimeoutMinutes == 0 {
		out.TimeoutMinutes = int(prdomain.DefaultJobTimeout.Minutes())
	}
	out.Run.ID, out.Run.Number, out.Run.Attempt = h.Run, h.Number, h.Attempt
	out.Workflow.Path, out.Workflow.SHA, out.Workflow.Text = h.Path, h.From, h.File
	text, unknown := jobContexts(h).Told()
	out.Contexts, out.Unknown = json.RawMessage(text), append([]string{}, unknown...)
	control.WriteJSON(w, http.StatusOK, out)
}

// jobContexts are the contexts of a job that GitHub works out, and a runner doesn't.
func jobContexts(h prdomain.JobHandOff) workflowplan.Value {
	field := func(name string, v workflowplan.Value) workflowplan.Field {
		return workflowplan.Field{Name: name, Value: v}
	}
	github := make([]workflowplan.Field, 0, len(h.GitHub))
	for _, name := range workflowplan.GitHubProperties() {
		github = append(github, field(name, h.GitHub[name]))
	}
	needs := make([]workflowplan.Field, 0, len(h.Needs))
	for _, n := range h.Needs {
		outputs := workflowplan.Value{} // nobody told them
		if n.Outputs != nil {
			fields := make([]workflowplan.Field, 0, len(n.Outputs))
			for _, name := range sortedKeys(n.Outputs) {
				fields = append(fields, field(name, workflowplan.Text(n.Outputs[name])))
			}
			outputs = workflowplan.Map(fields...)
		}
		needs = append(needs, field(n.Job, workflowplan.Map(field("result", workflowplan.Text(n.Result)), field("outputs", outputs))))
	}
	failFast := h.Planned.FailFast == nil || *h.Planned.FailFast
	maxParallel := h.Total // as the planner has it where the file doesn't say
	if h.Planned.MaxParallel > 0 {
		maxParallel = h.Planned.MaxParallel
	}
	strategy := workflowplan.Value{} // no page says what it is in a job without a matrix
	if len(h.Planned.Matrix) > 0 {
		strategy = workflowplan.Map(
			field("fail-fast", workflowplan.Bool(failFast)), field("job-index", workflowplan.Number(float64(h.Index))),
			field("job-total", workflowplan.Number(float64(h.Total))), field("max-parallel", workflowplan.Number(float64(maxParallel))),
		)
	}
	secrets := make([]workflowplan.Field, 0, len(h.Secrets))
	for _, s := range h.Secrets {
		value := workflowplan.Text(s.Value)
		if s.Sealed {
			value = workflowplan.Value{} // nobody can read it: a runner refuses it by name
		}
		secrets = append(secrets, field(s.Name, value))
	}
	return workflowplan.Map(
		field("github", workflowplan.Map(github...)),
		field("inputs", h.Inputs),
		field("vars", h.Vars),
		field("secrets", workflowplan.Map(secrets...)),
		field("needs", workflowplan.Map(needs...)),
		field("matrix", matrixOf(h.Planned.Matrix)),
		field("strategy", strategy),
	)
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// matrixOf is `matrix` from what a plan keeps of it: each value as a text, by its name,
// one inside another by the names with a dot between. Null for a job without a matrix.
func matrixOf(flat map[string]string) workflowplan.Value {
	if len(flat) == 0 {
		return workflowplan.Null()
	}
	type tree struct {
		leaf  *string
		names []string
		under map[string]*tree
	}
	root := &tree{under: map[string]*tree{}}
	for _, name := range sortedKeys(flat) {
		at := root
		for part := range strings.SplitSeq(name, ".") {
			next := at.under[part]
			if next == nil {
				next = &tree{under: map[string]*tree{}}
				at.under[part], at.names = next, append(at.names, part)
			}
			at = next
		}
		value := flat[name]
		at.leaf = &value
	}
	var value func(t *tree) workflowplan.Value
	value = func(t *tree) workflowplan.Value {
		if t.leaf != nil && len(t.names) == 0 {
			return workflowplan.Text(*t.leaf)
		}
		fields := make([]workflowplan.Field, 0, len(t.names))
		for _, name := range t.names {
			fields = append(fields, workflowplan.Field{Name: name, Value: value(t.under[name])})
		}
		return workflowplan.Map(fields...)
	}
	return value(root)
}
