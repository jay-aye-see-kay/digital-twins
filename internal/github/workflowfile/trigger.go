package workflowfile

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

func (r *reader) triggers(root, p place) []Trigger {
	if _, ok := root.get("on"); !ok || p.kind == KindNull || p.kind == KindMap && len(p.fields) == 0 || p.kind == KindList && len(p.items) == 0 {
		r.refuse(ComponentMissing, "on", p.line, "a workflow has to have one or more events that trigger it")
		return nil
	}
	if !p.there() {
		return nil
	}
	if p.kind != KindMap {
		var out []Trigger
		seen := map[string]bool{}
		for _, name := range r.names(p) {
			if seen[name] {
				r.refusef(KeyTwice, p, "the event %q is there twice", name)
			}
			seen[name] = true
			if e, ok := r.event(p, name); ok {
				out = append(out, r.trigger(e, place{at: p.at, kind: KindNull, line: p.line}))
			}
		}
		return out
	}
	var out []Trigger
	for _, f := range p.entries() {
		if e, ok := r.event(f.place, f.name); ok {
			out = append(out, r.trigger(e, f.place))
		}
	}
	return out
}

func (r *reader) event(p place, name string) (event, bool) {
	all := events()
	i := slices.IndexFunc(all, func(e event) bool { return e.name == name })
	if i < 0 {
		if name != "" { // which is refused already
			r.refusef(EventUnknown, p, "%q isn't among the page's events that trigger workflows", name)
		}
		return event{}, false
	}
	return all[i], true
}

func (r *reader) trigger(e event, p place) Trigger {
	t := Trigger{Event: e.name}
	switch {
	case e.name == eventSchedule:
		t.Schedules = r.schedules(p)
		return t
	case p.kind == KindNull || !p.there() || !r.is(p, KindMap, "nothing, or a map of what limits the event"):
		return t
	}
	lists := map[string]*[]string{
		onBranches: &t.Branches, onBranchesIgnore: &t.BranchesIgnore, onTags: &t.Tags, onTagsIgnore: &t.TagsIgnore,
		onPaths: &t.Paths, onPathsIgnore: &t.PathsIgnore, onWorkflows: &t.Workflows, onNames: &t.Names, onVersions: &t.Versions,
	}
	for _, f := range p.entries() {
		if !slices.Contains(e.takes, f.name) {
			r.refusef(AttributeUnknown, f.place, "`%s` isn't among what the pages have for `%s`", f.name, e.name)
			continue
		}
		switch f.name {
		case onTypes:
			t.Types = r.activities(e, f.place)
		case onBranches, onTags, onPaths:
			*lists[f.name] = r.patterns(f.place)
		case onInputs:
			t.Inputs = r.inputs(e, f.place)
		case onSecrets:
			t.Secrets = r.secrets(f.place)
		case onOutputs:
			t.Outputs = r.outputs(f.place)
		default:
			*lists[f.name] = r.names(f.place)
		}
	}
	r.together(p)
	return t
}

// together refuses a filter beside the one that is its opposite.
func (r *reader) together(p place) {
	for _, name := range []string{onBranches, onTags, onPaths} {
		_, only := p.get(name)
		if ignore, both := p.get(name + "-ignore"); only && both {
			r.refuse(FiltersTogether, member(p.at, name+"-ignore"), ignore.line, fmt.Sprintf("an event can't have both `%s` and `%s-ignore`", name, name))
		}
	}
}

// patterns reads a filter that may leave out what it let in, with `!`.
func (r *reader) patterns(p place) []string {
	list := r.names(p)
	if len(list) > 0 && !slices.ContainsFunc(list, func(s string) bool { return !strings.HasPrefix(s, "!") }) {
		r.refusef(FiltersNegative, p, "it has only patterns that begin with `!`, and at least one has to be without")
	}
	return list
}

func (r *reader) activities(e event, p place) []string {
	types := r.names(p)
	if e.name == eventRepoDispatch {
		return types // whoever sends one names it
	}
	for _, t := range types {
		if t != "" && !slices.Contains(e.types, t) {
			r.refusef(ValueNotDocumented, p, "%q isn't an activity type of `%s`", t, e.name)
		}
	}
	return types
}

func (r *reader) schedules(p place) []Schedule {
	if !p.there() || !r.is(p, KindList, "a list of maps with a `cron`") {
		return nil
	}
	if len(p.items) == 0 {
		r.refusef(ValueNotDocumented, p, "it is empty")
	}
	var out []Schedule
	for _, item := range p.each() {
		if !item.there() || !r.is(item, KindMap, "a map with a `cron`") {
			continue
		}
		read, _ := r.attributes(item, shapeSchedule)
		s := Schedule{Cron: r.cron(r.need(item, read, "cron", AttributeMissing))}
		if zone := read["timezone"]; zone.there() {
			s.Timezone = r.name(zone)
		}
		out = append(out, s)
	}
	return out
}

// cron checks that a time has the five fields the page gives, each of what it allows.
func (r *reader) cron(p place) string {
	text := r.text(p)
	if p.kind != KindText {
		if text != "" {
			r.refusef(CronInvalid, p, "it has one field, and cron syntax has five")
		}
		return text
	}
	fields := strings.Fields(text)
	if len(fields) != 5 {
		r.refusef(CronInvalid, p, "it has %d fields, and cron syntax has five", len(fields))
		return text
	}
	for i, f := range cronFields() {
		if !cronField(fields[i], f.from, f.to, f.words) {
			r.refusef(CronInvalid, p, "%q isn't a %s: %d to %d, with `*`, `,`, `-` and `/`", fields[i], f.name, f.from, f.to)
		}
	}
	return text
}

// cronPart is one of the five fields of a cron.
type cronPart struct {
	name     string
	from, to int
	words    []string // for from and on
}

func cronFields() [5]cronPart {
	months := []string{"JAN", "FEB", "MAR", "APR", "MAY", "JUN", "JUL", "AUG", "SEP", "OCT", "NOV", "DEC"}
	days := []string{"SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"}
	return [5]cronPart{{"minute", 0, 59, nil}, {"hour", 0, 23, nil}, {"day of the month", 1, 31, nil}, {"month", 1, 12, months}, {"day of the week", 0, 6, days}}
}

func cronField(text string, from, to int, words []string) bool {
	number := func(s string) (int, bool) {
		if i := slices.Index(words, strings.ToUpper(s)); i >= 0 {
			return from + i, true
		}
		n, err := strconv.ParseUint(s, 10, 16)
		return int(n), err == nil && int(n) >= from && int(n) <= to
	}
	for part := range strings.SplitSeq(text, ",") {
		values, step, stepped := strings.Cut(part, "/")
		if n, err := strconv.ParseUint(step, 10, 16); stepped && (err != nil || n == 0) {
			return false
		}
		if values == "*" {
			continue
		}
		first, last, ranged := strings.Cut(values, "-")
		a, ok := number(first)
		if !ok {
			return false
		}
		if b, ok := number(last); ranged && (!ok || b < a) {
			return false
		}
	}
	return true
}

// maxInputs is how many a workflow that is dispatched may have.
const maxInputs = 25

const (
	inputString = "string"
	inputChoice = "choice"
)

func (r *reader) inputs(e event, p place) []Input {
	if !p.there() || !r.is(p, KindMap, "a map of inputs") {
		return nil
	}
	types := []string{"boolean", "number", inputString}
	if e.name == eventDispatch {
		types = append(types, inputChoice, "environment")
		if len(p.fields) > maxInputs {
			r.refusef(InputInvalid, p, "it has %d inputs, and %d is the most", len(p.fields), maxInputs)
		}
	}
	out := make([]Input, 0, len(p.fields))
	for _, f := range p.entries() {
		if f.kind == KindNull {
			f.kind = KindMap
		}
		if !f.there() || !r.is(f.place, KindMap, "an input: a map") {
			continue
		}
		read, _ := r.attributes(f.place, shapeInput)
		in := Input{Name: f.name, Type: inputString, Description: r.text(read[keyDescription]), Required: r.sure(read[keyRequired])}
		if kind, ok := read["type"]; ok {
			in.Type = r.oneOf(kind, InputInvalid, types...)
		} else if e.name == eventCall {
			r.refusef(InputInvalid, f.place, "an input of `workflow_call` has to have a `type`")
		}
		if d := read["default"]; d.there() {
			if d.kind == KindList || d.kind == KindMap || d.kind == KindNull {
				r.shape(d, "a value of the input's type")
			}
			v := d.export()
			in.Default = &v
		}
		r.options(&in, f.place, read)
		out = append(out, in)
	}
	return out
}

// options reads those of a choice.
func (r *reader) options(in *Input, p place, read map[string]place) {
	options, ok := read["options"]
	switch {
	case in.Type == inputChoice && !ok:
		r.refusef(AttributeMissing, p, "a choice has no `options`")
	case in.Type == inputChoice:
		in.Options = r.names(options)
		if d := in.Default; d != nil && d.Kind != KindNull && !slices.Contains(in.Options, d.Text) {
			r.refusef(InputInvalid, read["default"], "the default %q isn't one of the `options`", d.Text)
		}
	case ok:
		r.refusef(InputInvalid, options, "`options` is for an input of type `choice`")
	}
}

func (r *reader) secrets(p place) []Secret {
	if !p.there() || !r.is(p, KindMap, "a map of secrets") {
		return nil
	}
	out := make([]Secret, 0, len(p.fields))
	for _, f := range p.entries() {
		s := Secret{Name: f.name}
		if f.kind != KindNull && f.there() && r.is(f.place, KindMap, "nothing, or a map with `required`") {
			read, _ := r.attributes(f.place, shapeSecret)
			s.Description, s.Required = r.text(read[keyDescription]), r.sure(read[keyRequired])
		}
		out = append(out, s)
	}
	return out
}

func (r *reader) outputs(p place) []Output {
	if !p.there() || !r.is(p, KindMap, "a map of outputs") {
		return nil
	}
	out := make([]Output, 0, len(p.fields))
	for _, f := range p.entries() {
		if f.there() && r.is(f.place, KindMap, "an output: a map with a `value`") {
			read, _ := r.attributes(f.place, shapeOutput)
			out = append(out, Output{
				Name: f.name, Description: r.text(read[keyDescription]), Value: r.text(r.need(f.place, read, "value", AttributeMissing)),
			})
		}
	}
	return out
}
