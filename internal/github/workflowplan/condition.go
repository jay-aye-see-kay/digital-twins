package workflowplan

import (
	"slices"
	"strings"
)

// When is when a job runs, once the jobs it needs are over: the words of a run's plan
// (prdomain.JobWhen).
type When string

// Every condition a plan has words for.
const (
	WhenSuccess      When = "success"
	WhenAlways       When = "always"
	WhenFailure      When = "failure"
	WhenNotCancelled When = "not_cancelled"
	WhenNever        When = "never"
)

// Condition is what is left of a job's `if` once all that is known when its run is
// requested is worked out: a word for it, or an expression in GitHub's language that has
// only the status functions and what the jobs it needs came to, `needs.<job_id>.result`
// and `needs.<job_id>.outputs`. As in a file, an expression that calls none of the status
// functions is `success() && (…)`. One of the two is set.
type Condition struct {
	When When   `json:"when,omitempty"`
	If   string `json:"if,omitempty"`
}

// The results a job can have, for those that need it.
const (
	ResultSuccess   = "success"
	ResultFailure   = "failure"
	ResultCancelled = "cancelled"
	ResultSkipped   = "skipped"
)

// Needed is what one of the jobs that a job needs came to.
type Needed struct {
	Job    string // its ID
	Result string // empty if it isn't over
	// Outputs are its outputs; nil if nobody told them, which isn't that it has none. Of a job
	// that isn't over they aren't known, but for a nil one, which nobody will tell.
	Outputs map[string]string
}

// Facts are what a condition asks about, once the jobs that a job needs are over.
type Facts struct {
	// Failed is whether one of the jobs it needs, or that those need in turn, failed, and
	// Unpassed whether one didn't pass.
	Failed, Unpassed bool
	// Open is whether one of them isn't over, which only Untold is asked of.
	Open      bool
	Cancelled bool // the run was asked to stop
	Needs     []Needed
}

// expression is the condition as one.
func (c Condition) expression() (*node, *Refusal) {
	switch c.When {
	case WhenSuccess:
		return ask(fnSuccess), nil
	case WhenAlways:
		return ask(fnAlways), nil
	case WhenFailure:
		return ask(fnFailure), nil
	case WhenNotCancelled:
		return &node{op: opNot, args: []*node{ask(fnCancelled)}}, nil
	case WhenNever:
		return literal(Bool(false)), nil
	}
	own, why := condition(c.If)
	if why != nil {
		return nil, why
	}
	return withStatus(own), nil
}

// ask is a call of a status function.
func ask(name string) *node {
	f, _ := functionNamed(name)
	return &node{op: opCall, text: name, call: f}
}

// callsStatus says that an `if` calls a status function.
func (n *node) callsStatus() bool {
	return n.has(opCall, fnSuccess, fnAlways, fnCancelled, fnFailure)
}

// withStatus is all that GitHub asks of an `if`: "a default status check of success() is
// applied unless you include one of these functions" (documented).
func withStatus(n *node) *node {
	if n.callsStatus() {
		return n
	}
	return &node{op: opAnd, text: "&&", args: []*node{ask(fnSuccess), n}}
}

// Check is why a plan can't have the condition, for a job that needs those jobs: it isn't an
// expression, or it reads something else than they came to.
func (c Condition) Check(needs []string) []Refusal {
	n, why := c.expression()
	if why != nil {
		return []Refusal{*why}
	}
	left := place{key: "a plan's `if`", contexts: []string{ctxNeeds}, functions: []string{fnAlways, fnCancelled, fnFailure, fnSuccess}}
	out := left.check(n)
	n.walk(func(n *node) {
		if n.op != opIndex || n.args[0].op != opName || n.args[0].text != ctxNeeds || n.args[1].op != opLiteral {
			return
		}
		job, _ := n.args[1].value.cast()
		if !slices.ContainsFunc(needs, func(need string) bool { return fold(need) == fold(job) }) {
			out = append(out, Refusal{Reason: NameUnknown, Detail: "the job doesn't need `" + job + "`, and so `" + n.String() + "` is nothing"})
		}
	})
	return out
}

// Holds is whether the job runs, of a condition that Check has nothing against. It is a pure
// function, so a run whose plan has the condition replays from it. The refusals are of what
// the facts don't tell, such as an output that nobody reported, and of what fails, such as
// fromJSON of one that isn't JSON.
func (c Condition) Holds(f Facts) (bool, []Refusal) {
	n, why := c.expression()
	if why != nil {
		return false, []Refusal{*why}
	}
	return f.hold(n)
}

// Untold is what the condition may read, once the jobs that the job needs are over, of those
// that are over already and that nobody told: their outputs. Whatever becomes of the others,
// and if the run is asked to stop, Holds doesn't miss anything of these jobs that isn't here.
func (c Condition) Untold(f Facts) []Refusal {
	n, why := c.expression()
	if why != nil {
		return []Refusal{*why}
	}
	e := f.evaluator()
	if !f.Cancelled {
		e.status[fnCancelled] = pending()
		if !f.Unpassed && !f.Failed {
			e.status[fnSuccess] = pending()
		}
	}
	if f.Open && !f.Failed {
		e.status[fnFailure] = pending()
	}
	v := e.eval(n, true)
	if v.known() {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(v.later.why), func(r Refusal) bool { return r.Reason != JobOutput })
}

// pending is what a job that isn't over, or a stop that may come, will settle.
func pending() Value { return waits(statusLater, "it isn't settled yet") }

func (f Facts) hold(n *node) (bool, []Refusal) {
	v := f.evaluator().eval(n, true)
	if !v.known() {
		return false, v.later.why
	}
	return v.truthy(), nil
}

func (f Facts) evaluator() *evaluator {
	needs := make([]Field, len(f.Needs))
	for i, need := range f.Needs {
		result, outputs := Text(need.Result), waits(JobOutput, "nobody told the outputs of the job `"+need.Job+"`")
		switch {
		case need.Result == "":
			result = pending()
			if need.Outputs != nil {
				outputs = pending()
			}
		case need.Outputs != nil:
			names := make([]string, 0, len(need.Outputs))
			for name := range need.Outputs {
				names = append(names, name)
			}
			slices.Sort(names)
			var fields []Field
			for _, name := range names {
				fields = append(fields, Field{name, Text(need.Outputs[name])})
			}
			outputs = Map(fields...)
		}
		needs[i] = Field{need.Job, neededJob(result, outputs)}
	}
	return &evaluator{
		contexts: map[string]Value{ctxNeeds: Map(needs...)},
		status: map[string]Value{
			fnAlways: Bool(true), fnCancelled: Bool(f.Cancelled), fnFailure: Bool(f.Failed),
			fnSuccess: Bool(!f.Unpassed && !f.Failed && !f.Cancelled),
		},
		spent: new(int),
	}
}

func neededJob(result, outputs Value) Value {
	return Map(Field{"result", result}, Field{"outputs", outputs})
}

func waits(why Reason, detail string) Value {
	return Value{kind: kindLater, later: &later{why: []Refusal{{Reason: why, Detail: detail}}}}
}

func outputOf(job string) Value {
	return waits(JobOutput, "the outputs of the job `"+job+"` are known only once a runner has done it")
}

func resultOf(job string) Value {
	return waits(JobResult, "the result of the job `"+job+"` is known only once it is over")
}

// statusLater is of a status function that depends on what happens.
const statusLater Reason = "status"

// condition reads a job's `if`, which is an expression with or without its ${{ }}.
func condition(text string) (*node, *Refusal) {
	if !strings.Contains(text, "${{") {
		return parse(text)
	}
	parts, why := pieces(text)
	if why != nil {
		return nil, why
	}
	if len(parts) != 1 {
		return nil, &Refusal{Reason: IfMixed, Detail: "it has an expression in `${{ }}` and something beside it, if only the end of a line, and so may be a text, which is always true"}
	}
	return parts[0].expr, nil
}

// fate is what the plan knows of a job when it asks those that need it.
type fate struct {
	never bool // it is certain to be skipped
	// Of the jobs it needs, and those they need in turn: whether one is certain to be
	// skipped, and whether one isn't.
	skipped, open bool
}

// above is what is known of all the jobs that a job needs, as its own fate has it.
func (p *planner) above(needs []string) fate {
	var out fate
	for _, id := range needs {
		f := p.fates[id]
		out.skipped = out.skipped || f.never || f.skipped
		out.open = out.open || !f.never || f.open
	}
	return out
}

// condition works out when a job runs, from its `if` and what became of the jobs it needs:
// one that is certain to be skipped fails nothing and lets nothing after it run on
// success(). Without a status function it is `success() && …` (documented).
func (p *planner) condition(id, text string, needs []string) (Condition, bool) {
	n := ask(fnSuccess)
	if text != "" {
		own, _ := condition(text) // checked
		n = withStatus(own)
	}
	if len(needs) == 0 {
		return p.first(id, n)
	}
	failure, success := waits(statusLater, fnFailure), waits(statusLater, fnSuccess)
	above := p.above(needs)
	if !above.open {
		failure = Bool(false)
	}
	if above.skipped {
		success = Bool(false)
	}
	e := p.evaluator(p.needed(needs))
	e.status = map[string]Value{fnAlways: Bool(true), fnCancelled: waits(statusLater, fnCancelled), fnFailure: failure, fnSuccess: success}
	v := e.eval(n, true)
	if v.known() {
		if v.truthy() {
			return Condition{When: WhenAlways}, true
		}
		return Condition{When: WhenNever}, true
	}
	var unknown []Refusal
	for _, why := range v.later.why {
		if !slices.Contains([]Reason{statusLater, JobResult, JobOutput}, why.Reason) {
			unknown = append(unknown, why)
		}
	}
	if unknown != nil {
		p.refuse("jobs."+id+".if", unknown...)
		return Condition{}, false
	}
	if when, ok := p.word(v.left, needs); ok {
		return Condition{When: when}, true
	}
	left := v.left
	if !left.callsStatus() { // it did, and what it came to isn't success()
		left = &node{op: opAnd, text: "&&", args: []*node{ask(fnAlways), left}}
	}
	out := Condition{If: left.String()}
	if why := out.Check(needs); why != nil { // such as one that has got too long
		p.refuse("jobs."+id+".if", why...)
		return Condition{}, false
	}
	return out, true
}

// first is the condition of a job that needs none: it is asked as the run is requested,
// when nothing has failed, and again if the run is cancelled.
func (p *planner) first(id string, n *node) (Condition, bool) {
	e := p.evaluator(Map())
	ask := func(cancelled bool) (truth, ok bool) {
		e.status = map[string]Value{fnAlways: Bool(true), fnCancelled: Bool(cancelled), fnFailure: Bool(false), fnSuccess: Bool(!cancelled)}
		v := e.eval(n, true)
		if !v.known() {
			p.refuse("jobs."+id+".if", v.later.why...)
			return false, false
		}
		return v.truthy(), true
	}
	runs, ok := ask(false)
	if !ok || !runs {
		return Condition{When: WhenNever}, ok
	}
	goesOn, ok := ask(true)
	switch {
	case goesOn:
		return Condition{When: WhenAlways}, ok
	case n.has(opCall, fnCancelled):
		return Condition{When: WhenNotCancelled}, ok
	}
	return Condition{When: WhenSuccess}, ok
}

// needed is the `needs` of a job when the run is requested. A job that is certain to be
// skipped has its result already, and no outputs.
func (p *planner) needed(needs []string) Value {
	fields := make([]Field, len(needs))
	for i, id := range needs {
		if p.fates[id].never {
			fields[i] = Field{id, neededJob(Text(ResultSkipped), Map())}
		} else {
			fields[i] = Field{id, neededJob(resultOf(id), outputOf(id))}
		}
	}
	return Map(fields...)
}

// word is the one of a plan's words that a condition is the same as, whatever the jobs it
// needs come to. ok is false if there is none, or if there is too much to try.
func (p *planner) word(n *node, needs []string) (When, bool) {
	switch n.String() {
	case "success()":
		return WhenSuccess, true
	case "failure()":
		return WhenFailure, true
	case "!cancelled()":
		return WhenNotCancelled, true
	}
	words := []When{WhenSuccess, WhenAlways, WhenFailure, WhenNotCancelled, WhenNever}
	const most = 20_000 // nodes to work out
	states := p.states(needs, most/n.count())
	if *p.spent += 20 * len(states) * n.count(); states == nil || *p.spent > maxSpent {
		return "", false
	}
	for _, f := range states {
		holds, why := f.hold(n)
		if why != nil {
			return "", false // an output matters
		}
		words = slices.DeleteFunc(words, func(w When) bool {
			same, _ := Condition{When: w}.Holds(f)
			return same != holds
		})
		if len(words) == 0 {
			return "", false
		}
	}
	return words[0], true
}

// states are all that the jobs a job needs can come to, for its condition. It is nil if
// there are more than most.
func (p *planner) states(needs []string, most int) []Facts {
	needs = slices.Compact(slices.Sorted(slices.Values(needs)))
	results := []string{ResultSuccess, ResultFailure, ResultCancelled, ResultSkipped}
	all := []Facts{{}}
	for _, id := range needs {
		could := results
		if p.fates[id].never {
			could = []string{ResultSkipped}
		}
		if len(all)*len(could) > most {
			return nil
		}
		var next []Facts
		for _, f := range all {
			for _, result := range could {
				with := f
				with.Needs = append(slices.Clone(f.Needs), Needed{Job: id, Result: result})
				with.Failed = f.Failed || result == ResultFailure
				with.Unpassed = f.Unpassed || result != ResultSuccess
				next = append(next, with)
			}
		}
		all = next
	}
	// Jobs further up can have failed, or been skipped, whatever became of these.
	further, skipped := false, p.above(needs).skipped
	for _, id := range needs {
		further = further || p.fates[id].open
	}
	var out []Facts
	for _, f := range all {
		f.Unpassed = f.Unpassed || skipped
		could := []Facts{f}
		if further {
			f.Unpassed = true
			could = append(could, f)
			f.Failed = true
			could = append(could, f)
		}
		for _, f := range could {
			out = append(out, f)
			f.Cancelled = true
			out = append(out, f)
		}
	}
	return out
}
