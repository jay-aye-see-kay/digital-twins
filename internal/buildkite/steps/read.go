package steps

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// reader collects what is wrong with a document as it reads it, so that one read
// gives every reason.
type reader struct {
	refusals []Refusal

	keys map[string]bool // of the steps read so far
}

func (r *reader) refuse(why Reason, at string, line int, detail string) {
	r.refusals = append(r.refusals, Refusal{Reason: why, At: at, Line: line, Detail: detail})
}

// place is a value and where it is.
type place struct {
	value

	at string
}

func (p place) item(i int) place { return place{p.items[i], index(p.at, i)} }

// each is every item of a list, or the value itself where it isn't one.
func (p place) each() []place {
	if p.kind != kindList {
		return []place{p}
	}
	items := make([]place, len(p.items))
	for i := range p.items {
		items[i] = p.item(i)
	}
	return items
}

// attrs are a map's attributes that are to be read, by their names and never an
// alias, and those that are kept.
type attrs struct {
	read map[string]place
	kept []Kept
}

// attributes sorts a map's keys by the shape's list, and refuses each that the
// slice has no answer for. An attribute that is null is as one that isn't there,
// but for the few where a page gives null a meaning, which are read.
func (r *reader) attributes(p place, s shape) attrs {
	known := attributes(s)
	got := attrs{read: map[string]place{}}
	seen := map[string]string{}
	for _, f := range p.fields {
		at := place{f.value, member(p.at, f.name)}
		i := slices.IndexFunc(known, func(a attribute) bool {
			return a.name == f.name || slices.Contains(a.aliases, f.name)
		})
		if i < 0 {
			if s == shapePipeline && f.value.anchor {
				continue // the caller lists it
			}
			r.refuse(AttributeUnknown, at.at, at.line, fmt.Sprintf("`%s` isn't in the pages' attributes of %s", f.name, s))
			continue
		}
		a := known[i]
		if other, ok := seen[a.name]; ok {
			r.refuse(AttributeTwice, at.at, at.line, fmt.Sprintf("`%s` and `%s` are one attribute", other, f.name))
			continue
		}
		seen[a.name] = f.name
		if at.kind == kindNull && !nullSpeaks(a.name) {
			continue
		}
		switch a.use {
		case useRead:
			got.read[a.name] = at
		case useKept:
			got.kept = append(got.kept, Kept{Name: a.name, Value: at.json()})
		case useWaits:
			r.refuse(AttributeWaits, at.at, at.line, fmt.Sprintf("`%s` isn't built: it waits for %s", a.name, waitsFor(a.name)))
		case useAgent:
			r.refuse(AgentApplied, at.at, at.line, fmt.Sprintf("only an agent applies `%s`, as it uploads: it isn't accepted in a pipeline's own steps", a.name))
		}
	}
	return got
}

// nullSpeaks is whether null says something: that a step depends on nothing, or
// that it is a step with no text.
func nullSpeaks(name string) bool {
	switch name {
	case "depends_on", string(KindWait), string(KindBlock), string(KindInput), "steps":
		return true
	default:
		return false
	}
}

func (r *reader) pipeline(root value) Pipeline {
	p := place{value: root}
	if root.kind == kindList {
		return Pipeline{Steps: r.steps(p)}
	}
	if !r.is(p, kindMap, "a map with `steps`, or a list of steps") {
		return Pipeline{}
	}
	var out Pipeline
	got := r.attributes(p, shapePipeline)
	out.Kept = got.kept
	for _, f := range root.fields {
		if f.value.anchor && !slices.ContainsFunc(attributes(shapePipeline), func(a attribute) bool { return a.name == f.name }) {
			out.Unused = append(out.Unused, f.name)
		}
	}
	r.env(p)
	out.Agents = r.agents(got.read)
	out.Priority = r.priority(got.read)
	list, ok := got.read["steps"]
	if !ok {
		r.refuse(StepsMissing, "", 0, "it has no `steps`")
		return out
	}
	out.Steps = r.steps(list)
	return out
}

func (r *reader) steps(list place) []Step {
	if !r.is(list, kindList, "a list of steps") {
		return nil
	}
	r.keys = map[string]bool{}
	out := make([]Step, 0, len(list.items))
	for i := range list.items {
		if s, ok := r.step(list.item(i)); ok {
			out = append(out, s)
		}
	}
	return out
}

func (r *reader) step(p place) (Step, bool) {
	if p.kind == kindText {
		return r.wordStep(p)
	}
	if !r.is(p, kindMap, "a step: a map, or a word such as `wait`") {
		return Step{}, false
	}
	// The key that says what a step is, with those that say the same.
	types := []struct {
		name string
		keys []string
	}{
		{string(KindCommand), []string{string(KindCommand), "commands", "plugins", "plugin"}},
		{string(KindWait), []string{string(KindWait)}},
		{string(KindBlock), []string{string(KindBlock)}},
		{string(KindInput), []string{string(KindInput)}},
		{"trigger", []string{"trigger"}},
		{"group", []string{"group"}},
	}
	var found []string
	for _, t := range types {
		if slices.ContainsFunc(t.keys, func(k string) bool { _, ok := p.get(k); return ok }) {
			found = append(found, t.name)
		}
	}
	if len(found) != 1 {
		detail := "it has none of `command`, `plugins`, `wait`, `block`, `input`, `trigger` and `group`, which say what a step is"
		if len(found) > 1 {
			detail = "it is more than one step: `" + strings.Join(found, "`, `") + "`"
		}
		r.refuse(StepTypeUnclear, p.at, p.line, detail)
		return Step{}, false
	}
	switch Kind(found[0]) {
	case KindCommand:
		return r.commandStep(p), true
	case KindWait:
		return r.waitStep(p), true
	case KindBlock:
		return r.blockStep(p, KindBlock, shapeBlock), true
	case KindInput:
		return r.blockStep(p, KindInput, shapeInput), true
	}
	r.refuse(StepWaits, p.at, p.line, fmt.Sprintf("a %s step isn't built: it waits for %s", found[0], waitsFor(found[0])))
	r.nestedGroups(p)
	return Step{}, false
}

// nestedGroups looks into a step that isn't built for the one thing that Buildkite
// says it refuses there.
func (r *reader) nestedGroups(p place) {
	list, _ := p.get("steps")
	if list.kind != kindList {
		return
	}
	for i, inner := range list.items {
		if _, ok := inner.get("group"); ok {
			r.refuse(NestedGroup, index(member(p.at, "steps"), i), inner.line, "a group can't be inside another")
		}
	}
}

// wordStep is a step written as one word, which is a map with that key and null.
func (r *reader) wordStep(p place) (Step, bool) {
	switch Kind(p.text) {
	case KindWait:
		return Step{Kind: KindWait, Wait: &Wait{}}, true
	case KindBlock:
		return Step{Kind: KindBlock, Block: &Block{Submit: submit}}, true
	case KindInput:
		return Step{Kind: KindInput, Block: &Block{Submit: submit}}, true
	case KindCommand: // needs something to run
	}
	r.refuse(StepTypeUnclear, p.at, p.line, fmt.Sprintf("%q isn't a step: `wait`, `block` and `input` are", p.text))
	return Step{}, false
}

// submit is what a block's button says.
const submit = "Continue"

func (r *reader) anyStep(kind Kind, got attrs) Step {
	return Step{
		Kind:                   kind,
		Key:                    r.stepKey(got.read["key"]),
		DependsOn:              r.dependsOn(got.read["depends_on"]),
		AllowDependencyFailure: r.flag(got.read["allow_dependency_failure"], false),
		Kept:                   got.kept,
	}
}

func (r *reader) commandStep(p place) Step {
	got := r.attributes(p, shapeCommand)
	r.env(p)
	r.plugins(p)
	s := r.anyStep(KindCommand, got)
	s.Label = r.text(got.read["label"])
	skip, why := r.skip(got.read["skip"])
	s.Command = &Command{
		Commands:      r.texts(got.read[string(KindCommand)]),
		Agents:        r.agents(got.read),
		ArtifactPaths: r.texts(got.read["artifact_paths"]),
		SoftFail:      r.softFail(got.read["soft_fail"]),
		Retry:         r.retry(got.read["retry"]),
		Timeout:       r.timeout(got.read["timeout_in_minutes"]),
		Priority:      r.priority(got.read),
		Skip:          skip,
		SkipReason:    why,
	}
	return s
}

func (r *reader) waitStep(p place) Step {
	got := r.attributes(p, shapeWait)
	s := r.anyStep(KindWait, got)
	if w := got.read[string(KindWait)]; w.kind != kindBad && w.kind != kindNull && (w.kind != kindText || w.text != "") {
		r.shape(w, "nothing: `wait: ~`")
	}
	s.Wait = &Wait{ContinueOnFailure: r.flag(got.read["continue_on_failure"], false)}
	return s
}

func (r *reader) blockStep(p place, kind Kind, sh shape) Step {
	got := r.attributes(p, sh)
	s := r.anyStep(kind, got)
	s.Label = r.text(got.read[string(kind)])
	s.Block = &Block{
		Prompt:       r.text(got.read["prompt"]),
		Submit:       submit,
		BlockedState: r.oneOf(got.read["blocked_state"], "passed", "failed", "running"),
		Fields:       r.formFields(got.read["fields"]),
	}
	if text := r.text(got.read["submit"]); text != "" {
		s.Block.Submit = text
	}
	return s
}

var (
	uuid       = regexp.MustCompile(`(?i)^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
	stepKey    = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	fieldKey   = regexp.MustCompile(`^[A-Za-z0-9/_-]+$`)
	signalName = regexp.MustCompile(`^[a-z][a-z0-9+-]*$`)
)

func (r *reader) stepKey(p place) string {
	key := r.text(p)
	switch {
	case !p.given():
		return ""
	case uuid.MatchString(key):
		r.refuse(StepKeyUUID, p.at, p.line, fmt.Sprintf("the key %q has the pattern of a UUID", key))
	case !stepKey.MatchString(key):
		r.refuse(StepKeyNotDocumented, p.at, p.line, fmt.Sprintf("the key %q has something other than letters, digits, dashes and underscores, and no page says what may be in one", key))
	case r.keys[key]:
		r.refusals = append(r.refusals, Refusal{Reason: StepKeyTaken, At: p.at, Line: p.line, Detail: KeyTakenMessage(key), Quoted: true})
	}
	r.keys[key] = true
	return key
}

// KeyTakenMessage is what Buildkite says of a key that a step of the build has
// already. The reader knows only its own document's.
func KeyTakenMessage(key string) string {
	return fmt.Sprintf(`The key "%s" has already been used by another step in this build`, key)
}

func (r *reader) dependsOn(p place) []Dependency {
	switch p.kind {
	case kindBad:
		return nil
	case kindNull:
		return []Dependency{}
	case kindText, kindInt, kindFloat, kindList:
	case kindBool, kindMap:
		r.shape(p, "a step's key, or a list of them")
		return nil
	}
	out := []Dependency{}
	for _, item := range p.each() {
		if item.kind != kindMap {
			out = append(out, Dependency{Step: r.name(item, "a step's key")})
			continue
		}
		got := r.attributes(item, shapeDependency)
		d := Dependency{Step: r.name(r.need(item, got, "step"), "a step's key")}
		if allow := got.read["allow_failure"]; allow.given() {
			b := r.flag(allow, false)
			d.AllowFailure = &b
		}
		out = append(out, d)
	}
	return out
}

func (r *reader) agents(read map[string]place) []string {
	p := read["agents"]
	switch {
	case !p.given():
		return nil
	case p.kind == kindList:
		out := []string{}
		for _, item := range p.each() {
			rule := r.text(item)
			if item.given() && !strings.Contains(rule, "=") {
				r.refuse(ValueNotDocumented, item.at, item.line, "a rule in a list is a tag and its value, such as `queue=deploy`")
			}
			out = append(out, rule)
		}
		return out
	case r.is(p, kindMap, "a map of tags to values, or a list such as `queue=deploy`"):
		out := []string{}
		for _, f := range p.fields {
			v := place{f.value, member(p.at, f.name)}
			out = append(out, f.name+"="+r.name(v, "a tag's value, or `*` for any"))
		}
		return out
	}
	return nil
}

func (r *reader) softFail(p place) SoftFail {
	if p.kind != kindList {
		return SoftFail{Any: r.flag(p, false)}
	}
	var out SoftFail
	for _, item := range p.each() {
		if !r.is(item, kindMap, "a map with an `exit_status`") {
			continue
		}
		status := r.need(item, r.attributes(item, shapeSoftFail), "exit_status")
		if status.wildcard() {
			out.Any = true
			continue
		}
		if n, ok := r.exitStatus(status); ok {
			out.ExitStatuses = append(out.ExitStatuses, n)
		}
	}
	return out
}

func (r *reader) exitStatus(p place) (int, bool) {
	n, ok := r.integer(p, "an exit status, or `\"*\"`")
	if ok && (n < -1 || n > 255) {
		r.refuse(ValueNotDocumented, p.at, p.line, "an exit status is from 0 to 255, or -1")
		return 0, false
	}
	return n, ok
}

func (r *reader) retry(p place) Retry {
	out := Retry{Manual: ManualRetry{Allowed: true}}
	if !p.given() || !r.is(p, kindMap, "a map with `automatic` or `manual`") {
		return out
	}
	got := r.attributes(p, shapeRetry)
	if len(p.fields) == 0 {
		r.refuse(AttributeMissing, p.at, p.line, "it has neither `automatic` nor `manual`")
	}
	auto := got.read["automatic"]
	if auto.kind == kindMap || auto.kind == kindList {
		for _, item := range auto.each() {
			if r.is(item, kindMap, "a rule: a map") {
				out.Automatic = append(out.Automatic, r.retryRule(item))
			}
		}
	} else if r.flag(auto, false) {
		out.Automatic = []RetryRule{{Limit: retryLimit}}
	}
	manual := got.read["manual"]
	if manual.kind != kindMap {
		out.Manual.Allowed = r.flag(manual, true)
		return out
	}
	of := r.attributes(manual, shapeManual).read
	out.Manual.Allowed = r.flag(of["allowed"], true)
	out.Manual.Reason = r.text(of["reason"])
	if permit := of["permit_on_passed"]; permit.given() {
		b := r.flag(permit, false)
		out.Manual.PermitOnPassed = &b
	}
	return out
}

const (
	retryLimit    = 2  // of a rule that has none
	maxRetryLimit = 10 // the most it may have
)

func (r *reader) retryRule(p place) RetryRule {
	got := r.attributes(p, shapeAutomatic).read
	rule := RetryRule{Limit: retryLimit}
	if status := got["exit_status"]; status.given() && !status.wildcard() {
		rule.ExitStatuses = []int{}
		for _, item := range status.each() {
			if n, ok := r.exitStatus(item); ok {
				rule.ExitStatuses = append(rule.ExitStatuses, n)
			}
		}
	}
	if signal := got["signal"]; signal.given() && !signal.wildcard() {
		rule.Signals = []string{}
		for _, item := range signal.each() {
			name := strings.TrimPrefix(strings.ToLower(r.text(item)), "sig")
			if item.kind != kindBad && !signalName.MatchString(name) {
				r.refuse(ValueNotDocumented, item.at, item.line, "a signal is a name such as `SIGKILL` or `kill`, or `none`, or `\"*\"` alone")
			}
			rule.Signals = append(rule.Signals, name)
		}
	}
	if reason := got["signal_reason"]; reason.given() && !reason.wildcard() {
		rule.SignalReasons = []string{}
		for _, item := range reason.each() {
			rule.SignalReasons = append(rule.SignalReasons, r.oneOf(item, "none", "cancel", "agent_stop", "agent_refused",
				"agent_incompatible", "process_run_error", "signature_rejected", "stack_error"))
		}
	}
	rule.TimedOut = !got["exit_status"].given() && slices.Contains(rule.SignalReasons, "cancel")
	if limit := got["limit"]; limit.given() {
		n, ok := r.integer(limit, "a number of retries")
		if ok && (n < 0 || n > maxRetryLimit) {
			r.refuse(ValueNotDocumented, limit.at, limit.line, "a limit is from 0 to 10")
		}
		rule.Limit = n
	}
	return rule
}

// MaxInteger is the most that a whole number may be, a timeout's minutes among them:
// the twin's own limit, as no page gives one.
const MaxInteger = math.MaxInt32

func (r *reader) timeout(p place) int {
	if !p.given() {
		return 0
	}
	n, ok := r.integer(p, "a number of minutes")
	if ok && n < 1 {
		r.refuse(ValueNotDocumented, p.at, p.line, "a timeout is at least a minute")
	}
	return n
}

func (r *reader) priority(read map[string]place) *int {
	p := read["priority"]
	if !p.given() {
		return nil
	}
	n, ok := r.integer(p, "a whole number")
	if !ok {
		return nil
	}
	return &n
}

// skipReason is how long the reason of a skipped step may be.
const skipReason = 70

// skip is true, false, or a text that is the reason: an empty one is false.
func (r *reader) skip(p place) (bool, string) {
	if p.kind != kindText {
		return r.flag(p, false), ""
	}
	if utf8.RuneCountInString(p.text) > skipReason {
		r.refuse(ValueNotDocumented, p.at, p.line, "a reason has a limit of 70 characters, and no page says what becomes of a longer one")
	}
	return p.text != "", p.text
}

// env checks that `env` is a map of plain values, and leaves it to be kept.
func (r *reader) env(p place) {
	v, _ := p.get("env")
	env := place{v, member(p.at, "env")}
	if !env.given() || !r.is(env, kindMap, "a map of variables") {
		return
	}
	for _, f := range env.fields {
		if f.value.kind == kindList || f.value.kind == kindMap {
			r.shape(place{f.value, member(env.at, f.name)}, "a text")
		}
	}
}

// plugins refuses what a page says that a step can't have.
func (r *reader) plugins(p place) {
	one, ok := p.get("plugin")
	if !ok {
		return
	}
	at := member(p.at, "plugin")
	if _, both := p.get("plugins"); both {
		r.refuse(PluginAndPlugins, at, one.line, "a step can't have both `plugin` and `plugins`")
	}
	if one.kind == kindList || len(one.fields) > 1 {
		r.refuse(PluginAndPlugins, at, one.line, "`plugin` is one plugin: `plugins` takes several")
	}
}

func (r *reader) formFields(p place) []Field {
	if !p.given() || !r.is(p, kindList, "a list of fields") {
		return nil
	}
	out := make([]Field, 0, len(p.items))
	for _, item := range p.each() {
		if !r.is(item, kindMap, "a field: a map with `text` or `select`") {
			continue
		}
		_, text := item.get("text")
		_, choice := item.get("select")
		switch {
		case text && choice:
			r.refuse(ValueShape, item.at, item.line, "it has both `text` and `select`")
		case choice:
			out = append(out, r.selectField(item))
		default:
			out = append(out, r.textField(item)) // `text` is optional
		}
	}
	return out
}

func (r *reader) anyField(p place, got attrs, name string) Field {
	return Field{
		Key:      r.fieldKey(r.need(p, got, "key")),
		Name:     r.text(got.read[name]),
		Hint:     r.text(got.read["hint"]),
		Required: r.flag(got.read["required"], true),
	}
}

func (r *reader) textField(p place) Field {
	got := r.attributes(p, shapeText)
	f := r.anyField(p, got, "text")
	f.Format = r.text(got.read["format"])
	if d := got.read["default"]; d.given() {
		f.Default = []string{r.text(d)}
	}
	return f
}

func (r *reader) selectField(p place) Field {
	got := r.attributes(p, shapeSelect)
	f := r.anyField(p, got, "select")
	f.Select = true
	f.Multiple = r.flag(got.read["multiple"], false)
	if d := got.read["default"]; d.given() {
		if d.kind == kindList && !f.Multiple {
			r.shape(d, "one option's value, as `multiple` isn't true")
		}
		f.Default = r.texts(d)
	}
	options := r.need(p, got, "options")
	if options.kind == kindBad || !r.is(options, kindList, "a list of options") {
		return f
	}
	for _, item := range options.each() {
		if !r.is(item, kindMap, "an option: a map with `label` and `value`") {
			continue
		}
		of := r.attributes(item, shapeOption)
		f.Options = append(f.Options, Option{
			Label: r.text(r.need(item, of, "label")),
			Value: r.text(r.need(item, of, "value")),
		})
	}
	return f
}

func (r *reader) fieldKey(p place) string {
	key := r.text(p)
	if p.given() && !fieldKey.MatchString(key) {
		r.refuse(FieldKeyInvalid, p.at, p.line, fmt.Sprintf("the key %q has something other than letters, digits, slashes, dashes and underscores", key))
	}
	return key
}

// given is whether there is a value to read: not null, nor one refused already.
func (v value) given() bool { return v.kind != kindBad && v.kind != kindNull }

func (v value) wildcard() bool { return v.kind == kindText && v.text == "*" }

func (r *reader) shape(p place, want string) {
	if p.kind == kindBad {
		return
	}
	names := map[kind]string{
		kindNull: "null", kindBool: "true or false", kindInt: "a number", kindFloat: "a number",
		kindText: "a text", kindList: "a list", kindMap: "a map",
	}
	r.refuse(ValueShape, p.at, p.line, fmt.Sprintf("it is %s, and the pages have %s", names[p.kind], want))
}

func (r *reader) is(p place, k kind, want string) bool {
	if p.kind != k {
		r.shape(p, want)
	}
	return p.kind == k
}

// need is an attribute that has to be there.
func (r *reader) need(p place, got attrs, name string) place {
	v, ok := got.read[name]
	if !ok {
		r.refuse(AttributeMissing, p.at, p.line, fmt.Sprintf("it has no `%s`", name))
	}
	return v
}

// text reads a text. A number, or true and false, is the text it is written as.
func (r *reader) text(p place) string {
	switch p.kind {
	case kindText, kindBool, kindInt, kindFloat:
		return p.text
	case kindNull, kindBad:
	case kindList, kindMap:
		r.shape(p, "a text")
	}
	return ""
}

// name reads a text that can't be empty.
func (r *reader) name(p place, want string) string {
	text := r.text(p)
	if p.kind == kindNull || (p.kind == kindText && text == "") {
		r.refuse(ValueShape, p.at, p.line, "it is empty, and the pages have "+want)
	}
	return text
}

// texts reads a text, or a list of them.
func (r *reader) texts(p place) []string {
	if !p.given() {
		return nil
	}
	out := []string{}
	for _, item := range p.each() {
		if item.kind == kindNull {
			r.shape(item, "a text")
		}
		out = append(out, r.text(item))
	}
	return out
}

func (r *reader) oneOf(p place, values ...string) string {
	text := r.text(p)
	if p.given() && p.kind != kindList && p.kind != kindMap && !slices.Contains(values, text) {
		r.refuse(ValueNotDocumented, p.at, p.line, fmt.Sprintf("%q isn't one of `%s`", text, strings.Join(values, "`, `")))
	}
	return text
}

// flag reads true or false. A text of the same is taken too: a variable that the
// agent put in is always a text.
func (r *reader) flag(p place, missing bool) bool {
	if !p.given() {
		return missing
	}
	if (p.kind == kindBool || p.kind == kindText) && (p.text == yes || p.text == no) {
		return p.text == yes
	}
	r.shape(p, "true or false")
	return missing
}

// integer reads a whole number, or a text of one, as flag does.
func (r *reader) integer(p place, want string) (int, bool) {
	if p.kind == kindInt || p.kind == kindText {
		if k, ok := number(p.text); ok && k == kindInt {
			if n, err := strconv.Atoi(p.text); err == nil && n >= -MaxInteger-1 && n <= MaxInteger {
				return n, true
			}
			r.refuse(ValueNotDocumented, p.at, p.line, p.text+" is too big")
			return 0, false
		}
	}
	r.shape(p, want)
	return 0, false
}
