package steps

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

//nolint:gochecknoglobals // a test's flag
var update = flag.Bool("update", false, "write what the corpus reads as, to be read before it is committed")

func corpus(tb testing.TB) map[string][]byte {
	tb.Helper()
	files := map[string][]byte{}
	for _, pattern := range []string{"*.yml", "uploaded.json"} {
		names, err := filepath.Glob(filepath.Join("testdata", "reads", pattern))
		if err != nil {
			tb.Fatal(err)
		}
		for _, name := range names {
			text, err := os.ReadFile(name) //nolint:gosec // G304: a name of testdata
			if err != nil {
				tb.Fatal(err)
			}
			files[filepath.Base(name)] = text
		}
	}
	if len(files) < 8 {
		tb.Fatalf("the corpus has %d files", len(files))
	}
	return files
}

// mustRead reads a document that has to be read.
func mustRead(t *testing.T, text string) Pipeline {
	t.Helper()
	p, refusals := Read([]byte(text))
	for _, r := range refusals {
		t.Errorf("refused: %s", r)
	}
	if len(refusals) > 0 {
		t.Fatalf("in:\n%s", text)
	}
	return p
}

// TestCorpus reads each pipeline whole, as its .want file has it.
func TestCorpus(t *testing.T) {
	for name, text := range corpus(t) {
		t.Run(name, func(t *testing.T) {
			var p any = mustRead(t, string(text))
			got, err := json.MarshalIndent(p, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, '\n')
			file := filepath.Join("testdata", "reads", name+".want")
			if *update {
				if err := os.WriteFile(file, got, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(file) //nolint:gosec // G304: a name of testdata
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("%s reads as\n%s\nand its .want has\n%s", name, got, want)
			}
		})
	}
}

// TestSameAsJSON holds a YAML pipeline against the JSON an agent would upload of it,
// with its anchors and merges done.
func TestSameAsJSON(t *testing.T) {
	for name, text := range corpus(t) {
		t.Run(name, func(t *testing.T) {
			want := mustRead(t, string(text))
			r := &reader{}
			root, ok := r.parse(text)
			if !ok {
				t.Fatal(r.refusals)
			}
			root.fields = slices.DeleteFunc(root.fields, func(f field) bool { return slices.Contains(want.Unused, f.name) })
			want.Unused = nil
			if got := mustRead(t, string(root.json())); !reflect.DeepEqual(got, want) {
				t.Errorf("as JSON it reads as\n%+v\nand not\n%+v", got, want)
			}
		})
	}
}

// TestNothingIsDropped puts a key that nobody knows in every map of the corpus that
// is looked into. Each has to be refused, and where it is.
func TestNothingIsDropped(t *testing.T) {
	const stray = "stray"
	tried := 0
	for name, text := range corpus(t) {
		r := &reader{}
		root, _ := r.parse(text)
		root.fields = slices.DeleteFunc(root.fields, func(f field) bool { return f.value.anchor })
		var walk func(v value, at string, put func(value) value)
		walk = func(v value, at string, put func(value) value) {
			if v.kind == kindMap {
				with := v
				with.fields = append(slices.Clone(v.fields), field{name: stray, value: value{kind: kindNull}})
				_, refusals := Read(put(with).json())
				if len(refusals) != 1 || refusals[0].Reason != AttributeUnknown || refusals[0].At != member(at, stray) {
					t.Errorf("%s: with a stray key at %q: %v", name, at, refusals)
				}
				tried++
			}
			for i, f := range v.fields {
				switch f.name {
				case "env", "agents", "plugins", "checkout", "secrets", "cache":
					continue // any key is one of theirs
				}
				walk(f.value, member(at, f.name), func(inner value) value {
					out := v
					out.fields = slices.Clone(v.fields)
					out.fields[i].value = inner
					return put(out)
				})
			}
			for i, item := range v.items {
				walk(item, index(at, i), func(inner value) value {
					out := v
					out.items = slices.Clone(v.items)
					out.items[i] = inner
					return put(out)
				})
			}
		}
		walk(root, "", func(v value) value { return v })
	}
	if tried < 40 {
		t.Errorf("only %d maps were tried", tried)
	}
}

// refusedAs reads a document that has to be refused, and gives `where reason` of
// each refusal.
func refusedAs(text string) []string {
	p, refusals := Read([]byte(text))
	got := make([]string, 0, len(refusals))
	for _, r := range refusals {
		got = append(got, strings.TrimSpace(r.At+" "+string(r.Reason)))
	}
	if len(refusals) > 0 && !reflect.DeepEqual(p, Pipeline{}) {
		got = append(got, fmt.Sprintf("and a pipeline: %+v", p))
	}
	return got
}

// step is a pipeline of one step.
func step(attributes ...string) string {
	return "steps:\n  - " + strings.Join(attributes, "\n    ") + "\n"
}

//nolint:funlen // a table
func TestRefusals(t *testing.T) {
	const cmd = "command: make"
	const uuid = "8ad09bbe-54f3-4d7c-9e42-7d3f1f8f8c11"
	tests := map[string]struct {
		text string
		want []string
	}{
		// Buildkite's own.
		"nothing":               {"", []string{"blank"}},
		"spaces":                {" \n\t\n", []string{"blank"}},
		"a comment":             {"# steps:\n", []string{"blank"}},
		"an empty document":     {"---\n", []string{"blank"}},
		"null in JSON":          {"null", []string{"blank"}},
		"not YAML":              {"steps:\n  - command: \"a\n", []string{"malformed"}},
		"a tab":                 {"steps:\n\t- wait\n", []string{"malformed"}},
		"JSON cut short":        {`{"steps": [`, []string{"malformed"}},
		"an alias of nothing":   {"steps:\n  - *step\n", []string{"malformed"}},
		"a key used twice":      {"steps:\n  - {command: a, key: k}\n  - {wait: ~, id: k}\n", []string{"steps[1].id step-key-taken"}},
		"a key like a UUID":     {step(cmd, "key: "+uuid), []string{"steps[0].key step-key-uuid"}},
		"a field's key":         {step("block: b", "fields: [{text: t, key: a b}]"), []string{"steps[0].fields[0].key field-key-invalid"}},
		"a group in a group":    {step("group: a", "steps: [wait, {group: b, steps: [wait]}]"), []string{"steps[0].steps[1] nested-group", "steps[0] step-waits"}},
		"plugin beside plugins": {step("plugin: a#v1", "plugins: [b#v1]"), []string{"steps[0].plugin plugin-and-plugins"}},
		"plugin with two":       {step("plugin: {a#v1: ~, b#v1: ~}"), []string{"steps[0].plugin plugin-and-plugins"}},
		"plugin with a list":    {step("plugin: [a#v1]"), []string{"steps[0].plugin plugin-and-plugins"}},
		"what an agent applies": {step(cmd, `if_changed: "**.go"`), []string{"steps[0].if_changed agent-applied"}},
		"Buildkite's reason is first": {"steps:\n  - {command: a, if: b, key: k}\n  - {command: a, key: k}\n",
			[]string{"steps[1].key step-key-taken", "steps[0].if attribute-waits"}},

		// What waits for a later slice.
		"a trigger":            {step("trigger: deploy", "async: true"), []string{"steps[0] step-waits"}},
		"a group with no name": {step("group: ~", "label: Setup", "steps: [wait]"), []string{"steps[0] step-waits"}},
		"flow control": {step(cmd, "if: build.branch == 'main'", "branches: main", "matrix: [a, b]", "parallelism: 2"),
			[]string{"steps[0].if attribute-waits", "steps[0].branches attribute-waits", "steps[0].matrix attribute-waits", "steps[0].parallelism attribute-waits"}},
		"concurrency as a map": {step(cmd, "concurrency: {limit: 1, group: g}"), []string{"steps[0].concurrency attribute-waits"}},
		"allowed teams":        {step("block: b", "allowed_teams: [a]"), []string{"steps[0].allowed_teams attribute-waits"}},
		"notify":               {"notify: [{email: a@example.com}]\nsteps: []\n", []string{"notify attribute-waits"}},

		// What no page has.
		"an attribute nobody knows":      {step(cmd, "comand: x"), []string{"steps[0].comand attribute-unknown"}},
		"a command's on a wait":          {step("wait: ~", "timeout_in_minutes: 1"), []string{"steps[0].timeout_in_minutes attribute-unknown"}},
		"a top level's":                  {"step: []\nsteps: []\n", []string{"step attribute-unknown"}},
		"an anchor's place, in JSON":     {`{"common": [], "steps": []}`, []string{"common attribute-unknown"}},
		"an alias beside its name":       {step(cmd, "commands: [a]"), []string{"steps[0].commands attribute-twice"}},
		"no steps":                       {"env: {}\n", []string{"steps-missing"}},
		"in a list at the top":           {"- {command: a, if: b, label: 1.10}\n", []string{"[0].label value-ambiguous", "[0].if attribute-waits"}},
		"steps that are null":            {"steps:\n", []string{"steps value-shape"}},
		"a text for a document":          {"wait\n", []string{"value-shape"}},
		"a word for a step":              {"steps: [waiter]\n", []string{"steps[0] step-type-unclear"}},
		"a list for a step":              {"steps: [[wait]]\n", []string{"steps[0] value-shape"}},
		"a step of no type":              {step("label: a"), []string{"steps[0] step-type-unclear"}},
		"a step of two":                  {step("wait: ~", "block: b"), []string{"steps[0] step-type-unclear"}},
		"what fell into a wait":          {step("wait: continue_on_failure"), []string{"steps[0].wait value-shape"}},
		"a key with a dot":               {step(cmd, "key: unit.v2"), []string{"steps[0].key step-key-not-documented"}},
		"an empty key":                   {step(cmd, `key: ""`), []string{"steps[0].key step-key-not-documented"}},
		"a command in a command":         {step("command: [[a]]"), []string{"steps[0].command[0] value-shape"}},
		"a command that is null":         {step("command: [~]"), []string{"steps[0].command[0] value-shape"}},
		"a dependency with no step":      {step(cmd, "depends_on: [{allow_failure: true}]"), []string{"steps[0].depends_on[0] attribute-missing"}},
		"a dependency on nothing":        {step(cmd, `depends_on: ["", ~]`), []string{"steps[0].depends_on[0] value-shape", "steps[0].depends_on[1] value-shape"}},
		"a dependency as a map":          {step(cmd, "depends_on: {step: a}"), []string{"steps[0].depends_on value-shape"}},
		"agents as a text":               {step(cmd, "agents: queue=a"), []string{"steps[0].agents value-shape"}},
		"a rule with no value":           {step(cmd, "agents: [docker]"), []string{"steps[0].agents[0] value-not-documented"}},
		"a tag with none":                {step(cmd, "agents: {docker: ~}"), []string{"steps[0].agents.docker value-shape"}},
		"env as a list":                  {step(cmd, "env: [A=1]"), []string{"steps[0].env value-shape"}},
		"env with a map in it":           {"env: {A: {b: c}}\nsteps: []\n", []string{"env.A value-shape"}},
		"soft_fail with a bare number":   {step(cmd, "soft_fail: [1]"), []string{"steps[0].soft_fail[0] value-shape"}},
		"soft_fail with an empty map":    {step(cmd, "soft_fail: [{}]"), []string{"steps[0].soft_fail[0] attribute-missing"}},
		"soft_fail as a map":             {step(cmd, "soft_fail: {exit_status: 1}"), []string{"steps[0].soft_fail value-shape"}},
		"an exit status over 255":        {step(cmd, "soft_fail: [{exit_status: 256}]"), []string{"steps[0].soft_fail[0].exit_status value-not-documented"}},
		"an empty retry":                 {step(cmd, "retry: {}"), []string{"steps[0].retry attribute-missing"}},
		"a retry limit over 10":          {step(cmd, "retry: {automatic: {limit: 11}}"), []string{"steps[0].retry.automatic.limit value-not-documented"}},
		"a wildcard among others":        {step(cmd, `retry: {automatic: [{exit_status: [1, "*"]}]}`), []string{"steps[0].retry.automatic[0].exit_status[1] value-shape"}},
		"a signal's reason nobody knows": {step(cmd, "retry: {automatic: {signal_reason: bored}}"), []string{"steps[0].retry.automatic.signal_reason value-not-documented"}},
		"a signal that is no name":       {step(cmd, "retry: {automatic: {signal: 9}}"), []string{"steps[0].retry.automatic.signal value-not-documented"}},
		"a timeout of none":              {step(cmd, "timeout_in_minutes: 0"), []string{"steps[0].timeout_in_minutes value-not-documented"}},
		"a timeout and a half":           {step(cmd, "timeout_in_minutes: 1.5"), []string{"steps[0].timeout_in_minutes value-shape"}},
		"a variable nobody put in":       {step(cmd, "priority: $PRIORITY"), []string{"steps[0].priority value-shape"}},
		"a priority too big":             {step(cmd, "priority: 3000000000"), []string{"steps[0].priority value-not-documented"}},
		"a long reason":                  {step(cmd, "skip: "+strings.Repeat("é", 71)), []string{"steps[0].skip value-not-documented"}},
		"a flag that is a number":        {step("wait: ~", "continue_on_failure: 1"), []string{"steps[0].continue_on_failure value-shape"}},
		"a state that can't be":          {step("block: b", "blocked_state: blocked"), []string{"steps[0].blocked_state value-not-documented"}},
		"a field with no key":            {step("block: b", "fields: [{text: t}]"), []string{"steps[0].fields[0] attribute-missing"}},
		"a choice of nothing":            {step("block: b", "fields: [{select: s, key: k}]"), []string{"steps[0].fields[0] attribute-missing"}},
		"a choice with no value":         {step("block: b", "fields: [{select: s, key: k, options: [{label: l}]}]"), []string{"steps[0].fields[0].options[0] attribute-missing"}},
		"two defaults for one choice":    {step("block: b", "fields: [{select: s, key: k, default: [a], options: []}]"), []string{"steps[0].fields[0].default value-shape"}},
		"a field of two kinds":           {step("block: b", "fields: [{select: s, text: t, key: k}]"), []string{"steps[0].fields[0] value-shape"}},

		// YAML's traps.
		"an attribute twice":          {step(cmd, "label: a", "label: b"), []string{"steps[0].label key-twice"}},
		"an attribute twice, in JSON": {`{"steps": [{"command": "a", "command": "b"}]}`, []string{"steps[0].command key-twice"}},
		"a variable twice":            {step(cmd, "env: {A: 1, A: 2}"), []string{"steps[0].env.A key-twice"}},
		"two merges":                  {"a: &a {env: {}}\nsteps:\n  - {<<: *a, <<: *a, command: b}\n", []string{"steps[0].<< key-twice"}},
		"a merge of a list's text":    {"a: &a [b]\nsteps:\n  - {<<: *a, command: b}\n", []string{"steps[0].<< merge-not-map"}},
		"an alias inside itself":      {"steps: &a\n  - *a\n", []string{"malformed"}},
		"a conditional as a tag":      {step(cmd, "if: !build.pull_request.draft"), []string{"steps[0].if tagged", "steps[0].if attribute-waits"}},
		"a set":                       {step(cmd, "agents: !!set {a, b}"), []string{"steps[0].agents tagged"}},
		"a key that is null":          {step(cmd, "env: {~: a}"), []string{"steps[0].env.~ key-not-text"}},
		"a key that is a list":        {step(cmd, "env: {[a]: a}"), []string{"steps[0].env. key-not-text"}},
		"several documents":           {"steps: []\n---\nsteps: []\n", []string{"several-documents"}},
		"many reasons at once":        {step(cmd, "env: {A: 1.10}", "if: a", "nope: 1"), []string{"steps[0].env.A value-ambiguous", "steps[0].if attribute-waits", "steps[0].nope attribute-unknown"}},
	}
	seen := map[Reason]bool{ExcessiveAliasing: true} // TestAliases
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if got := refusedAs(tt.text); !slices.Equal(got, tt.want) {
				t.Errorf("refused as %q, want %q, of\n%s", got, tt.want, tt.text)
			}
		})
		_, refusals := Read([]byte(tt.text))
		for _, r := range refusals {
			seen[r.Reason] = true
		}
	}
	for _, reason := range Reasons() {
		if !seen[reason] {
			t.Errorf("nothing here is refused as %s", reason)
		}
	}
}

// TestAmbiguous has what YAML 1.1 and 1.2, or two readers of one, make different
// things of. Each is refused wherever it stands, in what is only kept too.
func TestAmbiguous(t *testing.T) {
	for _, text := range []string{
		"yes", "No", "on", "OFF", // true and false in 1.1
		"1.10", "1.0", "3.", ".5", "1e3", "1E+3", ".inf", "-.INF", ".NaN", // floats, whose text is lost
		"0755", "0o755", "0x1F", "0b11", "1_000", "+1", "-0", "08", // integers in one, or not as written
		"12345678901234567890",       // an integer beyond 64 bits
		"22:22", "1:30:00", "1:30.5", // base 60 in 1.1
		"2026-01-02", "2026-1-2", "2026-01-02T03:04:05Z", "2026-01-02 03:04:05 -5", // dates
	} {
		for at, doc := range map[string]string{
			"steps[0].label":             step("command: make", "label: "+text),
			"steps[0].env.A":             step("command: make", "env: {A: "+text+"}"),
			"steps[0].plugins[0].a#v1.b": step("plugins: [{a#v1: {b: " + text + "}}]"),
			"steps[0].env." + text:       step("command: make", "env:", "  "+text+": a"),
			"steps[0].command[0]":        step("command:", "  - "+text),
		} {
			if got, want := refusedAs(doc), []string{at + " value-ambiguous"}; !slices.Equal(got, want) {
				t.Errorf("%s: refused as %q, want %q", text, got, want)
			}
		}
		quoted := mustRead(t, step("command: make", `label: "`+text+`"`))
		if got := quoted.Steps[0].Label; got != text {
			t.Errorf("%q in quotes reads as %q", text, got)
		}
	}
	for _, text := range []string{
		"y", "N", "1.2.3", "v1.10", "0", "-7", "1.5", "8080:80", "127.0.0.1:80", "a:b", "2026-01", "main", "$A", "1,000", "=", "12 34",
		"e3", "9f8e7d6", "next", "nope", "one", "2026-01-02-rc", ":5", "1.5h",
	} {
		if got := mustRead(t, step("command: make", "label: "+text)).Steps[0].Label; got != text {
			t.Errorf("%q reads as %q", text, got)
		}
	}
	for _, number := range []string{"1.10", "1.0", "1e3", "12345678901234567890", "0.0000001"} {
		doc := `{"steps": [{"command": "make", "env": {"A": ` + number + `}}]}`
		if got, want := refusedAs(doc), []string{"steps[0].env.A value-ambiguous"}; !slices.Equal(got, want) {
			t.Errorf("%s in JSON: refused as %q, want %q", number, got, want)
		}
	}
}

func TestMerges(t *testing.T) {
	const stores = "x:\n  - &a {label: a, command: a, priority: 1}\n  - &b {label: b, command: b, timeout: 2}\n"
	for text, want := range map[string][3]any{
		"{<<: *a}":                               {"a", "a", 0},
		"{<<: *a, label: own}":                   {"own", "a", 0},
		"{label: own, <<: *a}":                   {"own", "a", 0}, // its own wins wherever it stands
		"{<<: [*a, *b]}":                         {"a", "a", 2},   // the first wins
		"{<<: [*b, *a], command: own}":           {"b", "own", 2},
		"{<<: {<<: *a, timeout: 5}, label: own}": {"own", "a", 5},
	} {
		s := mustRead(t, stores+"steps:\n  - "+text+"\n").Steps[0]
		if got := [3]any{s.Label, s.Command.Commands[0], s.Command.Timeout}; got != want {
			t.Errorf("%s reads as %v, want %v", text, got, want)
		}
	}
	if got := mustRead(t, "steps:\n  - {&k key: a, label: *k, command: *k}\n").Steps[0]; got.Label != "key" {
		t.Errorf("an alias of a key reads as %q", got.Label)
	}
	if got := refusedAs("steps:\n  - {\"<<\": {command: a}, command: b}\n"); !slices.Equal(got, []string{"steps[0].<< attribute-unknown"}) {
		t.Errorf("a quoted << is a key like any other, and was refused as %q", got)
	}
}

// TestAliases has aliases of aliases, that make a document of a few lines too big to
// hold, and an ordinary use of one that isn't refused.
func TestAliases(t *testing.T) {
	var list, merge strings.Builder
	list.WriteString("a0: &a0 [1, 2, 3, 4, 5, 6, 7, 8, 9]\n")
	merge.WriteString("a0: &a0 {x: 1}\n")
	for i := range 60 {
		again := strings.TrimSuffix(strings.Repeat(fmt.Sprintf("*a%d, ", i), 9), ", ")
		fmt.Fprintf(&list, "a%d: &a%d [%s]\n", i+1, i+1, again)
		fmt.Fprintf(&merge, "a%d: &a%d {b: *a%d, c: *a%d, <<: *a%d}\n", i+1, i+1, i, i, i)
	}
	long := "a: &a " + strings.Repeat("x", 1_000_000) + "\nb: &b [" + strings.TrimSuffix(strings.Repeat("*a, ", 5000), ", ") + "]\nsteps: []\n"
	for name, text := range map[string]string{
		"lists":  list.String() + "steps: []\n",
		"merges": merge.String() + "steps: []\n",
		"a text": long,
	} {
		p, refusals := Read([]byte(text))
		want := Refusal{Reason: ExcessiveAliasing, Detail: "document contains excessive aliasing", Quoted: true}
		if len(refusals) != 1 || refusals[0] != want || p.Steps != nil {
			t.Errorf("%s: %v", name, refusals)
		}
	}

	var ordinary strings.Builder
	ordinary.WriteString("common: &common\n  command: make\n  env: {")
	for i := range 50 {
		fmt.Fprintf(&ordinary, "V%d: a, ", i)
	}
	ordinary.WriteString("}\nsteps:\n")
	for i := range 500 {
		fmt.Fprintf(&ordinary, "  - {<<: *common, key: k%d}\n", i)
	}
	if got := len(mustRead(t, ordinary.String()).Steps); got != 500 {
		t.Errorf("%d steps", got)
	}
}

func TestRefusalSays(t *testing.T) {
	_, refusals := Read([]byte("steps:\n  - {command: a, key: k}\n  - command: b\n    key: k\n    if: c\n"))
	if len(refusals) != 2 {
		t.Fatal(refusals)
	}
	const words = `The key "k" has already been used by another step in this build`
	if r := refusals[0]; !r.Quoted || r.Detail != words || r.Reason.Whose() != Buildkite || r.Line != 4 {
		t.Errorf("%+v", r)
	}
	if got, want := refusals[1].String(), "steps[1].if (line 5): attribute-waits: `if` isn't built: it waits for flow control (slice 2)"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	if refusals[1].Reason.Whose() != Twin || refusals[1].Quoted {
		t.Errorf("%+v", refusals[1])
	}
}

// TestDependsOnNothing tells a step that doesn't say from one that says nothing.
func TestDependsOnNothing(t *testing.T) {
	if got := mustRead(t, step("command: a")).Steps[0].DependsOn; got != nil {
		t.Errorf("a step that doesn't say depends on %v", got)
	}
	for _, none := range []string{"~", "[]", ""} {
		if got := mustRead(t, step("command: a", "depends_on: "+none)).Steps[0].DependsOn; got == nil || len(got) != 0 {
			t.Errorf("depends_on: %s is %#v", none, got)
		}
	}
}

// TestNull has null for every attribute that isn't what the step is, but `depends_on`:
// the page says of `concurrency` that it is as if it weren't there.
func TestNull(t *testing.T) {
	for _, s := range []shape{shapeCommand, shapeWait, shapeBlock, shapeInput} {
		is := needs(s)[0] + ": " + samples()[s].values[needs(s)[0]]
		nulls := []string{is}
		for _, a := range attributes(s) {
			if a.name != needs(s)[0] && a.name != "depends_on" && a.name != "plugin" {
				nulls = append(nulls, a.name+": ~")
			}
		}
		if got, want := mustRead(t, step(nulls...)), mustRead(t, step(is)); !reflect.DeepEqual(got, want) {
			t.Errorf("%s with nulls reads as %+v, want %+v", s, got, want)
		}
	}
}

func FuzzRead(f *testing.F) {
	for _, text := range corpus(f) {
		f.Add(text)
	}
	f.Add([]byte("a: &a [*a]\n? [b]\n: {<<: [*a, {c: 1}]}\nsteps: !!set {}\n"))
	f.Fuzz(func(t *testing.T, text []byte) {
		p, refusals := Read(text)
		again, refusedAgain := Read(text)
		if !reflect.DeepEqual(p, again) || !slices.Equal(refusals, refusedAgain) {
			t.Error("two reads differ")
		}
		if len(refusals) > 0 && !reflect.DeepEqual(p, Pipeline{}) {
			t.Error("a pipeline and a refusal")
		}
	})
}
