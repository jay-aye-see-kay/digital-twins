package prdomain_test

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// The model's own telling of an if: (actions_model_test.go): a condition is made as its text
// and, beside it, as what it asks of the model, so that nothing here reads an expression.

// truth is whether something is so, which it may hang on what nobody told.
type truth int

const (
	no truth = iota
	unsaid
	yes
)

func is(so bool) truth {
	if so {
		return yes
	}
	return no
}

// view is a run as one job's condition sees it, as it is or as if nobody had asked it to stop.
type view struct {
	m     *modelRun
	j     *modelJob
	asked bool
}

type cond struct {
	text   string
	status bool // it calls a status function
	ask    func(*view) truth
}

func andAlso(a, b func(*view) truth) func(*view) truth {
	return func(v *view) truth { return min(a(v), b(v)) }
}

// spared says that a job counts as passed, as it was cancelled and only a stop did that.
func (v *view) spared(end string) bool { return !v.asked && v.m.stop != "" && end == "cancelled" }

func (v *view) failure() truth {
	for key := range v.m.ancestors(v.j) {
		for _, a := range v.m.of(key) {
			if a.outcome() == "failure" {
				return yes
			}
		}
	}
	return no
}

func (v *view) success() truth {
	for key := range v.m.ancestors(v.j) {
		for _, a := range v.m.of(key) {
			if a.outcome() != "success" && !v.spared(a.outcome()) {
				return no
			}
		}
	}
	return is(!v.asked || v.m.stop == "")
}

func (v *view) cancelled() truth { return is(v.asked && v.m.stop != "") }

func (v *view) result(need string) string {
	out := "skipped"
	for _, end := range []string{"success", "cancelled", "failure"} {
		if slices.ContainsFunc(v.m.of(need), func(j *modelJob) bool { return j.outcome() == end }) {
			out = end
		}
	}
	if v.spared(out) {
		return "success"
	}
	return out
}

// output says whether y of a need's outputs is as asked: of a matrix, the last to end that set
// it has it.
func (v *view) output(need string, is func(string) truth) truth {
	last, y := 0, ""
	for _, j := range v.m.of(need) {
		if !j.said || v.spared(v.outcomeOf(need)) {
			return unsaid
		}
		if j.output != "" && j.last > last {
			last, y = j.last, j.output
		}
	}
	return is(y)
}

// outcomeOf is what a need came to, whoever stopped it.
func (v *view) outcomeOf(need string) string {
	return (&view{m: v.m, j: v.j, asked: true}).result(need)
}

func (m *modelRun) conditionOf(j *modelJob) func(*view) truth {
	if j.cond != nil {
		return j.cond.ask
	}
	return map[string]func(*view) truth{
		"": (*view).success, "failure": (*view).failure, "always": func(*view) truth { return yes },
		"not_cancelled": func(v *view) truth { return yes - v.cancelled() }, "never": func(*view) truth { return no },
	}[j.when]
}

// asked is whether the job's if: holds as things are.
func (m *modelRun) asked(j *modelJob) bool {
	so := m.conditionOf(j)(&view{m: m, j: j, asked: true})
	if so == unsaid {
		m.err = fmt.Sprintf("the job %s hangs on what nobody told", j.key)
	}
	return so == yes
}

// unasked is whether it may have held, had nobody asked the run to stop.
func (m *modelRun) unasked(j *modelJob) bool {
	return m.conditionOf(j)(&view{m: m, j: j}) != no
}

// readsY says that a job which isn't made reads the key's outputs.
func (m *modelRun) readsY(key string) bool {
	return slices.ContainsFunc(m.jobs, func(j *modelJob) bool {
		return j.cond != nil && strings.Contains(j.cond.text, "needs."+key+".outputs")
	})
}

// randomConds gives every other key of the plan, about, an if: in place of its when, and says
// what each asks, by its text.
func randomConds(r *rng.Source, p prdomain.Plan) map[string]*cond {
	conds := map[string]*cond{}
	for i := range p {
		switch first := slices.IndexFunc(p, func(j prdomain.PlannedJob) bool { return j.Key == p[i].Key }); {
		case first < i:
			p[i].When, p[i].If = p[first].When, p[first].If
		case r.IntN(2) == 0:
			c := randomCond(r, p[i].Needs, 3)
			if p[i].When, p[i].If = "", c.text; !c.status {
				c = &cond{text: c.text, ask: andAlso((*view).success, c.ask)}
			}
			conds[p[i].If] = c
		}
	}
	return conds
}

// randomCond is an if: of a job that needs those, nested so deep at most.
func randomCond(r *rng.Source, needs []string, depth int) *cond {
	status := func(text string, ask func(*view) truth) *cond { return &cond{text, true, ask} }
	if depth > 0 && r.IntN(4) > 0 {
		a, b := randomCond(r, needs, depth-1), randomCond(r, needs, depth-1)
		switch r.IntN(5) {
		case 0:
			return &cond{"!(" + a.text + ")", a.status, func(v *view) truth { return yes - a.ask(v) }}
		case 1, 2:
			return &cond{"(" + a.text + " || " + b.text + ")", a.status || b.status, func(v *view) truth { return max(a.ask(v), b.ask(v)) }}
		}
		return &cond{"(" + a.text + " && " + b.text + ")", a.status || b.status, andAlso(a.ask, b.ask)}
	}
	if len(needs) == 0 || r.IntN(5) < 2 {
		return []*cond{
			status("always()", func(*view) truth { return yes }), status("success()", (*view).success),
			status("failure()", (*view).failure), status("cancelled()", (*view).cancelled),
		}[r.IntN(4)]
	}
	need, end := needs[r.IntN(len(needs))], []string{"success", "failure", "cancelled", "skipped"}[r.IntN(4)]
	return []*cond{
		{text: "needs." + need + ".result == '" + end + "'", ask: func(v *view) truth { return is(v.result(need) == end) }},
		{text: "contains(needs.*.result, '" + end + "')", ask: func(v *view) truth {
			return is(slices.ContainsFunc(v.j.needs, func(need string) bool { return v.result(need) == end }))
		}},
		{text: "needs." + need + ".outputs.y == 'true'", ask: func(v *view) truth {
			return v.output(need, func(y string) truth { return is(y == "true") })
		}},
		{text: "needs." + need + ".outputs.y", ask: func(v *view) truth {
			return v.output(need, func(y string) truth { return is(y != "") })
		}},
	}[r.IntN(4)]
}
