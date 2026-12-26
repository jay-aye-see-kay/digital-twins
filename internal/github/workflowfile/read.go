package workflowfile

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// reader collects what is wrong with a file as it reads it, so that one read gives every
// reason.
type reader struct{ refusals []Refusal }

func (r *reader) refuse(why Reason, at string, line int, detail string) {
	r.refusals = append(r.refusals, Refusal{Reason: why, At: at, Line: line, Detail: detail})
}

// place is a value and where it is. The zero one isn't there.
type place struct {
	value

	at string
}

func (r *reader) refusef(why Reason, p place, format string, args ...any) {
	r.refuse(why, p.at, p.line, fmt.Sprintf(format, args...))
}

// there is whether there is something to read: a null is, and one refused already isn't.
func (p place) there() bool { return p.kind != kindBad }

// each is every item of a list.
func (p place) each() []place {
	items := make([]place, len(p.items))
	for i, item := range p.items {
		items[i] = place{item, index(p.at, i)}
	}
	return items
}

// entries is every field of a map, whose at ends in its name.
func (p place) entries() []entry {
	out := make([]entry, len(p.fields))
	for i, f := range p.fields {
		out[i] = entry{f.name, place{f.value, member(p.at, f.name)}}
	}
	return out
}

type entry struct {
	name string
	place
}

// expression is whether a value is a text with an expression in it.
func (v value) expression() bool { return v.kind == KindText && strings.Contains(v.text, "${{") }

func (r *reader) shape(p place, want string) {
	if !p.there() {
		return
	}
	names := map[Kind]string{
		KindNull: "null", KindBool: "true or false", KindNumber: "a number", KindText: "a text", KindList: "a list", KindMap: "a map",
	}
	r.refusef(ValueShape, p, "it is %s, and the pages have %s", names[p.kind], want)
}

func (r *reader) is(p place, k Kind, want string) bool {
	if p.kind != k {
		r.shape(p, want)
	}
	return p.kind == k
}

// attributes sorts a map's keys by the shape's list, and refuses each that isn't on it.
func (r *reader) attributes(p place, s shape) (read map[string]place, kept []string) {
	known := attributes(s)
	read = map[string]place{}
	for _, f := range p.entries() {
		i := slices.IndexFunc(known, func(a attribute) bool { return a.name == f.name })
		switch {
		case i < 0:
			r.refusef(AttributeUnknown, f.place, "`%s` isn't among the pages' attributes of %s", f.name, s)
		case known[i].use == useRead:
			read[f.name] = f.place
		default:
			kept = append(kept, f.name)
		}
	}
	return read, kept
}

func (r *reader) workflow(root value) Workflow {
	p := place{value: root}
	if root.kind != KindMap {
		if p.there() {
			r.refusef(ComponentMissing, p, "it has neither `on` nor `jobs`")
		}
		return Workflow{}
	}
	read, kept := r.attributes(p, shapeWorkflow)
	return Workflow{
		Name:        blankless(r.text(read[keyName])),
		RunName:     blankless(r.text(read["run-name"])),
		On:          r.triggers(p, read["on"]),
		Permissions: r.permissions(read[keyPermissions]),
		Concurrency: r.concurrency(read[keyConcurrency]),
		Jobs:        r.jobs(p, read[keyJobs]),
		Kept:        kept,
	}
}

// blankless is a text, or none if it is only spaces.
func blankless(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	return text
}

// text reads a text. A number, or true and false, is the text it is, but for one that
// GitHub would write another way than the file does.
func (r *reader) text(p place) string {
	switch p.kind {
	case KindText:
		return p.text
	case KindBool, KindNumber:
		if p.raw == p.text {
			return p.text
		}
		r.refusef(NumberUnclear, p, "a text belongs here, and %s may be read as %s: quote it", p.raw, p.text)
	case kindBad:
	case KindNull, KindList, KindMap:
		r.shape(p, "a text")
	}
	return ""
}

// name reads a text that can't be empty.
func (r *reader) name(p place) string {
	text := r.text(p)
	if p.kind == KindText && blankless(text) == "" {
		r.refusef(ValueNotDocumented, p, "it is empty")
	}
	return text
}

// names reads a list of texts, or one alone. It is nil if there is nothing to read.
func (r *reader) names(p place) []string {
	if !p.there() {
		return nil
	}
	if p.kind != KindList {
		if p.kind == KindMap || p.kind == KindNull {
			r.shape(p, "a text, or a list of them")
			return nil
		}
		return []string{r.name(p)}
	}
	out := []string{}
	for _, item := range p.each() {
		out = append(out, r.name(item))
	}
	return out
}

func (r *reader) oneOf(p place, why Reason, values ...string) string {
	text := r.text(p)
	if p.kind != kindBad && p.kind != KindList && p.kind != KindMap && p.kind != KindNull && !slices.Contains(values, text) {
		r.refusef(why, p, "%q isn't one of `%s`", text, strings.Join(values, "`, `"))
	}
	return text
}

func (r *reader) flag(p place, missing bool) Flag {
	switch {
	case !p.there():
	case p.kind == KindBool:
		return Flag{Value: p.text == yes}
	case p.expression():
		return Flag{Expr: p.text}
	default:
		r.shape(p, "true or false, or an expression")
	}
	return Flag{Value: missing}
}

// sure reads a true or false that can't be an expression.
func (r *reader) sure(p place) bool {
	if p.there() {
		r.is(p, KindBool, "true or false")
	}
	return p.kind == KindBool && p.text == yes
}

func (r *reader) count(p place) Count {
	switch {
	case !p.there():
	case p.expression():
		return Count{Expr: p.text}
	case !r.is(p, KindNumber, "a number, or an expression"):
	default:
		n, err := strconv.ParseInt(p.text, 10, 32)
		if err == nil && n > 0 {
			return Count{Value: int(n)}
		}
		r.refusef(ValueNotDocumented, p, "%s isn't a whole number above 0", p.raw)
	}
	return Count{}
}

func (r *reader) permissions(p place) *Permissions {
	if !p.there() {
		return nil
	}
	if p.kind != KindMap {
		switch all := r.oneOf(p, ValueNotDocumented, "read-all", "write-all"); all {
		case "read-all", "write-all":
			return &Permissions{All: strings.TrimSuffix(all, "-all")}
		}
		return nil
	}
	known := scopes()
	out := &Permissions{}
	for _, f := range p.entries() {
		access, ok := known[f.name]
		if !ok {
			r.refusef(AttributeUnknown, f.place, "`%s` isn't among the page's permissions", f.name)
			continue
		}
		out.Scopes = append(out.Scopes, Scope{Name: f.name, Access: r.oneOf(f.place, AccessInvalid, access...)})
	}
	return out
}

func (r *reader) concurrency(p place) *Concurrency {
	if !p.there() {
		return nil
	}
	out := &Concurrency{Queue: "single"}
	if p.kind != KindMap {
		out.Group = r.name(p)
		return out
	}
	read, _ := r.attributes(p, shapeConcurrency)
	out.Group = r.name(r.need(p, read, "group", AttributeMissing))
	out.CancelInProgress = r.flag(read["cancel-in-progress"], false)
	if queue := read["queue"]; queue.there() {
		out.Queue = r.oneOf(queue, ValueNotDocumented, "single", "max")
		if out.Queue == "max" && out.CancelInProgress.Value {
			r.refusef(QueueAndCancel, queue, "`queue: max` can't be combined with `cancel-in-progress: true`")
		}
	}
	return out
}

// need is an attribute that has to be there.
func (r *reader) need(p place, read map[string]place, name string, why Reason) place {
	v, ok := read[name]
	if !ok {
		r.refusef(why, p, "it has no `%s`", name)
	}
	return v
}

// jobID is the shape of a job's ID, as the page has it.
var jobID = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

func (r *reader) jobs(root, p place) []Job {
	if _, ok := root.get(keyJobs); !ok || p.kind == KindNull || p.kind == KindMap && len(p.fields) == 0 {
		r.refuse(ComponentMissing, keyJobs, p.line, "a workflow has to have one or more jobs")
		return nil
	}
	if !p.there() || !r.is(p, KindMap, "a map of jobs") {
		return nil
	}
	folded := map[string]string{}
	out := make([]Job, 0, len(p.fields))
	for _, f := range p.entries() {
		if !jobID.MatchString(f.name) {
			r.refusef(JobIDInvalid, f.place, "%q doesn't start with a letter or `_`, or has something other than letters, digits, `-` and `_`", f.name)
		}
		r.unlikeOthers(f, folded)
		if f.kind == KindNull {
			f.kind = KindMap // which lacks what a job has to have
		}
		if f.there() && r.is(f.place, KindMap, "a job: a map") {
			out = append(out, r.job(f.name, f.place))
		}
	}
	r.needs(p, out)
	return out
}

// unlikeOthers refuses a name that another differs from only in its case.
func (r *reader) unlikeOthers(f entry, folded map[string]string) {
	if other, ok := folded[strings.ToLower(f.name)]; ok {
		r.refusef(KeyTwice, f.place, "`%s` and `%s` differ only in their case", other, f.name)
	}
	folded[strings.ToLower(f.name)] = f.name
}

func (r *reader) job(id string, p place) Job {
	if _, calls := p.get("uses"); calls {
		return r.callingJob(id, p)
	}
	read, kept := r.attributes(p, shapeJob)
	job := r.anyJob(id, read)
	job.Kept = kept
	job.RunsOn = r.runsOn(r.need(p, read, "runs-on", ComponentMissing))
	job.ContinueOnError = r.flag(read["continue-on-error"], false)
	job.Timeout = r.count(read[keyTimeout])
	job.Environment = r.environment(read["environment"])
	steps, ok := p.get(keySteps)
	if !ok || steps.kind == KindNull || steps.kind == KindList && len(steps.items) == 0 {
		r.refusef(ComponentMissing, p, "a job has to have one or more `steps`, or a workflow that it `uses`")
		return job
	}
	r.steps(place{steps, member(p.at, keySteps)}, map[string]bool{})
	return job
}

// anyJob is what a job with steps and one that calls a workflow both have.
func (r *reader) anyJob(id string, read map[string]place) Job {
	return Job{
		ID:          id,
		Name:        r.text(read[keyName]),
		Needs:       r.names(read["needs"]),
		If:          r.text(read[keyIf]),
		Strategy:    r.strategy(read["strategy"]),
		Permissions: r.permissions(read[keyPermissions]),
		Concurrency: r.concurrency(read[keyConcurrency]),
	}
}

// calledWorkflow is the three forms that `uses` of a job has.
var calledWorkflow = regexp.MustCompile(`^((\./|\$/)\.github/workflows/[^/@]+|[^/@]+/[^/@]+/\.github/workflows/[^/@]+@.+)$`)

func (r *reader) callingJob(id string, p place) Job {
	allowed := attributes(shapeCall)
	mine := p
	mine.fields = nil
	for _, f := range p.entries() {
		if !slices.ContainsFunc(allowed, func(a attribute) bool { return a.name == f.name }) &&
			slices.ContainsFunc(attributes(shapeJob), func(a attribute) bool { return a.name == f.name }) {
			r.refusef(CallInvalid, f.place, "a job that calls a workflow can't have `%s`", f.name)
			continue
		}
		mine.fields = append(mine.fields, field{name: f.name, value: f.value})
	}
	read, kept := r.attributes(mine, shapeCall)
	job := r.anyJob(id, read)
	job.Kept = kept
	job.Call = &Call{Uses: r.called(read["uses"])}
	if with := read["with"]; with.there() && r.is(with, KindMap, "a map of inputs") {
		job.Call.With = with.export().Fields
	}
	switch secrets := read["secrets"]; {
	case !secrets.there():
	case secrets.kind == KindMap:
		job.Call.Secrets = secrets.export().Fields
	default:
		job.Call.InheritSecrets = r.oneOf(secrets, ValueNotDocumented, "inherit") == "inherit"
	}
	return job
}

func (r *reader) called(p place) string {
	uses := r.text(p)
	_, ref, _ := strings.Cut(uses, "@")
	switch {
	case p.kind != KindText:
	case p.expression():
		r.refusef(CallInvalid, p, "`uses` of a job can't have an expression")
	case strings.HasPrefix(uses, "$/") && ref != "":
		r.refusef(CallInvalid, p, "a workflow at `$/` is of the same commit, and can't have a ref")
	case strings.HasPrefix(ref, "refs/heads/"), strings.HasPrefix(ref, "refs/tags/"):
		r.refusef(CallInvalid, p, "a ref can't have a prefix such as `refs/heads`")
	case !calledWorkflow.MatchString(uses):
		r.refusef(ValueNotDocumented, p, "%q isn't a workflow file in this repository or, with a ref, in another", uses)
	}
	return uses
}

func (r *reader) runsOn(p place) *RunsOn {
	if !p.there() {
		return nil
	}
	if p.kind != KindMap {
		return &RunsOn{Labels: r.labels(p)}
	}
	read, _ := r.attributes(p, shapeRunsOn)
	out := &RunsOn{Labels: r.labels(read["labels"])}
	if group := read["group"]; group.there() {
		out.Group = r.name(group)
	}
	if len(p.fields) == 0 {
		r.refusef(ValueNotDocumented, p, "it is empty")
	}
	return out
}

func (r *reader) labels(p place) []string {
	labels := r.names(p)
	if p.kind == KindList && len(p.items) == 0 {
		r.refusef(ValueNotDocumented, p, "it is empty")
	}
	return labels
}

func (r *reader) environment(p place) *Environment {
	if !p.there() {
		return nil
	}
	if p.kind != KindMap {
		return &Environment{Name: r.name(p), Deployment: Flag{Value: true}}
	}
	read, _ := r.attributes(p, shapeEnvironment)
	return &Environment{
		Name:       r.name(r.need(p, read, keyName, AttributeMissing)),
		URL:        r.text(read["url"]),
		Deployment: r.flag(read["deployment"], true),
	}
}

func (r *reader) strategy(p place) *Strategy {
	if !p.there() || !r.is(p, KindMap, "a map with a `matrix`") {
		return nil
	}
	read, _ := r.attributes(p, shapeStrategy)
	return &Strategy{
		Matrix:      r.matrix(read["matrix"]),
		FailFast:    r.flag(read["fail-fast"], true),
		MaxParallel: r.count(read["max-parallel"]),
	}
}

func (r *reader) matrix(p place) *Matrix {
	switch {
	case !p.there():
		return nil
	case p.expression():
		return &Matrix{Expr: p.text}
	case !r.is(p, KindMap, "a map of variables, or an expression"):
		return nil
	case len(p.fields) == 0:
		r.refusef(ValueNotDocumented, p, "it is empty")
	}
	out := &Matrix{}
	folded := map[string]string{}
	for _, f := range p.entries() {
		switch f.name {
		case "include":
			out.Include, out.IncludeExpr = r.combinations(f.place)
			continue
		case "exclude":
			out.Exclude, out.ExcludeExpr = r.combinations(f.place)
			continue
		}
		r.unlikeOthers(f, folded)
		v := Variable{Name: f.name}
		switch {
		case f.expression():
			v.Expr = f.text
		case f.there() && r.is(f.place, KindList, "a list of values, or an expression"):
			v.Values = f.export().Items
			if len(v.Values) == 0 {
				r.refusef(ValueNotDocumented, f.place, "it has no values")
			}
		}
		out.Variables = append(out.Variables, v)
	}
	return out
}

func (r *reader) combinations(p place) (list []Combination, expr string) {
	if p.expression() {
		return nil, p.text
	}
	if !p.there() || !r.is(p, KindList, "a list of combinations, or an expression") {
		return nil, ""
	}
	for _, item := range p.each() {
		if item.there() && r.is(item, KindMap, "a combination: a map") {
			list = append(list, item.export().Fields)
		}
	}
	return list, ""
}

// steps checks the names of steps' attributes, and what a page says that a step can't be.
// What a step does is the runner's.
func (r *reader) steps(p place, ids map[string]bool) {
	if !p.there() || !r.is(p, KindList, "a list of steps") {
		return
	}
	for _, step := range p.each() {
		if step.there() && r.is(step, KindMap, "a step: a map") {
			r.step(step, ids)
		}
	}
}

func (r *reader) step(p place, ids map[string]bool) {
	r.attributes(p, shapeStep)
	var does []string
	for _, f := range p.entries() {
		switch f.name {
		case "uses", "run", keyWait, keyWaitAll, keyCancel:
			does = append(does, f.name)
		case keyParallel:
			does = append(does, f.name)
			r.steps(f.place, ids)
		case "id":
			if id := r.text(f.place); ids[id] {
				r.refusef(StepInvalid, f.place, "another step has the ID %q", id)
			} else {
				ids[id] = true
			}
		case keyTimeout:
			if n, err := strconv.Atoi(f.text); f.kind == KindNumber && (err != nil || n < 1) {
				r.refusef(StepInvalid, f.place, "a step's timeout must be a positive integer")
			}
		}
	}
	if len(does) != 1 {
		r.refusef(StepTypeUnclear, p, "it has %d of `uses`, `run`, `wait`, `wait-all`, `cancel` and `parallel`, and a step does one", len(does))
		return
	}
	if cond, ok := p.get(keyIf); ok && slices.Contains([]string{keyWait, keyWaitAll, keyCancel}, does[0]) {
		r.refuse(StepInvalid, member(p.at, keyIf), cond.line, "a `"+does[0]+"` step always runs, and doesn't support `if`")
	}
}

// needs refuses a need of a job that the file doesn't have, and jobs that need each other.
func (r *reader) needs(p place, jobs []Job) {
	needs := map[string][]string{}
	for _, j := range jobs {
		needs[j.ID] = j.Needs
	}
	const visiting, done = 1, 2
	state := map[string]int{}
	var visit func(id string) (cycle bool)
	visit = func(id string) bool {
		state[id] = visiting
		for _, need := range needs[id] {
			if state[need] == visiting || state[need] == 0 && visit(need) {
				return true
			}
		}
		state[id] = done
		return false
	}
	for _, j := range jobs {
		job, _ := p.get(j.ID)
		at := place{job, member(p.at, j.ID)}
		for _, need := range j.Needs {
			if _, ok := p.get(need); !ok && need != "" {
				r.refusef(NeedsUnknown, at, "it needs %q, which is no job of the file", need)
			}
		}
		if state[j.ID] == 0 && visit(j.ID) {
			r.refusef(NeedsCycle, at, "it needs itself, through the jobs it needs")
			return
		}
	}
}
