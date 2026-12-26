package workflowfile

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
	names, err := filepath.Glob(filepath.Join("testdata", "reads", "*.yml"))
	if err != nil {
		tb.Fatal(err)
	}
	if len(names) < 10 {
		tb.Fatalf("the corpus has %d files", len(names))
	}
	files := map[string][]byte{}
	for _, name := range names {
		text, err := os.ReadFile(name) //nolint:gosec // G304: a name of testdata
		if err != nil {
			tb.Fatal(err)
		}
		files[filepath.Base(name)] = text
	}
	return files
}

// mustRead reads a file that has to be read.
func mustRead(t *testing.T, text string) Workflow {
	t.Helper()
	w, refusals := Read([]byte(text))
	for _, r := range refusals {
		t.Errorf("refused: %s", r)
	}
	if len(refusals) > 0 {
		t.Fatalf("in:\n%s", text)
	}
	return w
}

// TestCorpus reads each workflow whole, as its .want file has it.
func TestCorpus(t *testing.T) {
	for name, text := range corpus(t) {
		t.Run(name, func(t *testing.T) {
			var w any = mustRead(t, string(text))
			got, err := json.MarshalIndent(w, "", "  ")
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

// yamlOf writes a value as YAML's flow style, which JSON is.
func yamlOf(v value) string {
	switch v.kind {
	case KindNull:
		return "null"
	case KindBool, KindNumber:
		return v.raw
	case KindList:
		items := make([]string, len(v.items))
		for i, item := range v.items {
			items[i] = yamlOf(item)
		}
		return "[" + strings.Join(items, ", ") + "]"
	case KindMap:
		fields := make([]string, len(v.fields))
		for i, f := range v.fields {
			fields[i] = quoted(f.name) + ": " + yamlOf(f.value)
		}
		return "{" + strings.Join(fields, ", ") + "}"
	case KindText, kindBad:
	}
	return quoted(v.text)
}

func quoted(text string) string {
	out, err := json.Marshal(text)
	if err != nil {
		panic(err) // a string always encodes
	}
	return string(out)
}

// TestAliasesAreWhatTheyName reads each workflow with its aliases written out.
func TestAliasesAreWhatTheyName(t *testing.T) {
	for name, text := range corpus(t) {
		root, _ := (&reader{}).parse(text)
		if got, want := mustRead(t, yamlOf(root)), mustRead(t, string(text)); !reflect.DeepEqual(got, want) {
			t.Errorf("%s written out reads as\n%+v\nand not\n%+v", name, got, want)
		}
	}
}

// TestNothingIsDropped puts a key that nobody knows in every map of the corpus that is
// looked into. Each has to be refused, and where it is, but in a map whose keys are
// anybody's, where it has to show.
func TestNothingIsDropped(t *testing.T) {
	const stray = "stray"
	tried, shown := 0, 0
	for name, text := range corpus(t) {
		root, _ := (&reader{}).parse(text)
		whole := mustRead(t, string(text))
		var walk func(v value, at string, put func(value) value)
		walk = func(v value, at string, put func(value) value) {
			last := at[strings.LastIndexAny(at, ".]")+1:]
			switch last {
			case "env", "defaults", "container", "services", "outputs", "snapshot": // kept
				if !strings.HasPrefix(at, "on.") {
					return
				}
			}
			if v.kind == KindMap && !strings.Contains(at, "].with") {
				with := v
				with.fields = append(slices.Clone(v.fields), field{name: stray, value: value{kind: KindNull}})
				w, refusals := Read([]byte(yamlOf(put(with))))
				switch {
				case len(refusals) == 0 && !reflect.DeepEqual(w, whole):
					shown++
				case len(refusals) == 0, refusals[0].At != member(at, stray) && !strings.HasPrefix(refusals[0].At, member(at, stray)):
					t.Errorf("%s: with a stray key at %q: %v", name, at, refusals)
				}
				tried++
			}
			for i, f := range v.fields {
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
	if tried < 100 || shown > tried/4 {
		t.Errorf("%d maps were tried, and %d took any key", tried, shown)
	}
}

// refusedAs reads a file that has to be refused, and gives `where reason` of each
// refusal.
func refusedAs(text string) []string {
	w, refusals := Read([]byte(text))
	got := make([]string, 0, len(refusals))
	for _, r := range refusals {
		got = append(got, strings.TrimSpace(r.At+" "+string(r.Reason)))
	}
	if len(refusals) > 0 && !reflect.DeepEqual(w, Workflow{}) {
		got = append(got, fmt.Sprintf("and a workflow: %+v", w))
	}
	return got
}

const steps = "steps: [{run: make}]"

// job is a workflow of one job, which has the attributes beside what it needs.
func job(attributes ...string) string {
	return "on: push\njobs:\n  a:\n    runs-on: x\n    " + steps + "\n    " + strings.Join(attributes, "\n    ") + "\n"
}

// on is a workflow with a trigger.
func on(trigger string) string {
	return "on: " + trigger + "\njobs: {a: {runs-on: x, " + steps + "}}\n"
}

func inputs(dispatch string) string { return on("{workflow_dispatch: {inputs: {" + dispatch + "}}}") }

//nolint:funlen // a table
func TestRefusals(t *testing.T) {
	many := make([]string, 26)
	for i := range many {
		many[i] = fmt.Sprintf("i%d: {type: string}", i)
	}
	tests := map[string]struct {
		text string
		want []string
	}{
		// GitHub's own.
		"not YAML":                {"on: push\njobs:\n  a: \"b\n", []string{"malformed"}},
		"a pattern unquoted":      {on("{push: {paths: [**/README.md]}}"), []string{"malformed"}},
		"brackets in a list":      {on("{push: {branches: [ main, release/v[0-9].[0-9] ]}}"), []string{"malformed"}},
		"an alias of nothing":     {job("env: *env"), []string{"malformed"}},
		"an alias inside itself":  {"on: push\njobs: &a {b: *a}\n", []string{"malformed"}},
		"too big":                 {job("env: {A: " + strings.Repeat("a", maxSize) + "}"), []string{"file-too-big"}},
		"nothing":                 {"", []string{"component-missing"}},
		"comments":                {"# later\n", []string{"component-missing"}},
		"a text":                  {"x", []string{"component-missing"}},
		"an empty map":            {"{}", []string{"on component-missing", "jobs component-missing"}},
		"no jobs":                 {"on: workflow_dispatch\n", []string{"jobs component-missing"}},
		"empty jobs":              {"on: push\njobs: {}\n", []string{"jobs component-missing"}},
		"null jobs":               {"on: push\njobs:\n", []string{"jobs component-missing"}},
		"null events":             {"on:\njobs: {a: {runs-on: x, " + steps + "}}\n", []string{"on component-missing"}},
		"no events in a list":     {on("[]"), []string{"on component-missing"}},
		"a job of nothing":        {"on: push\njobs:\n  a:\n", []string{"jobs.a component-missing", "jobs.a component-missing"}},
		"a job on no runner":      {"on: push\njobs: {a: {" + steps + "}}\n", []string{"jobs.a component-missing"}},
		"a job with no steps":     {"on: push\njobs: {a: {runs-on: x, steps: []}}\n", []string{"jobs.a component-missing"}},
		"an if with a bare mark":  {job("if: !cancelled()"), []string{"jobs.a.if exclamation-mark"}},
		"a pattern with one":      {"on:\n  push:\n    branches:\n      - main\n      - !dev\njobs: {a: {runs-on: x, " + steps + "}}\n", []string{"on.push.branches[1] exclamation-mark"}},
		"a job ID with a space":   {"on: push\njobs: {a b: {runs-on: x, " + steps + "}}\n", []string{"jobs.a b job-id-invalid"}},
		"a job ID with a digit":   {"on: push\njobs: {1a: {runs-on: x, " + steps + "}}\n", []string{"jobs.1a job-id-invalid"}},
		"two jobs of one ID":      {"on: push\njobs:\n  a: {runs-on: x, " + steps + "}\n  a: {runs-on: x, " + steps + "}\n", []string{"jobs.a job-id-taken"}},
		"both filters":            {on("{push: {branches: [a], branches-ignore: [b], tags: [a], tags-ignore: [b]}}"), []string{"on.push.branches-ignore filters-together", "on.push.tags-ignore filters-together"}},
		"both filters of paths":   {on("{pull_request: {paths: [a], paths-ignore: [b]}}"), []string{"on.pull_request.paths-ignore filters-together"}},
		"only what is left out":   {on("{push: {branches: ['!a', '!b']}}"), []string{"on.push.branches filters-negative"}},
		"a cron by name":          {on("{schedule: [{cron: '@daily'}]}"), []string{"on.schedule[0].cron cron-invalid"}},
		"a cron with six fields":  {on("{schedule: [{cron: '0 0 0 * * *'}]}"), []string{"on.schedule[0].cron cron-invalid"}},
		"a cron with no 24:00":    {on("{schedule: [{cron: '0 24 * * *'}]}"), []string{"on.schedule[0].cron cron-invalid"}},
		"a cron with a bad step":  {on("{schedule: [{cron: '*/0 5-3 0 JAN-FOO 7'}]}"), slices.Repeat([]string{"on.schedule[0].cron cron-invalid"}, 5)},
		"a cron that is a number": {on("{schedule: [{cron: 5}]}"), []string{"on.schedule[0].cron cron-invalid"}},
		"an input's type":         {inputs("a: {type: text}"), []string{"on.workflow_dispatch.inputs.a.type input-invalid"}},
		"options on a string":     {inputs("a: {type: string, options: [b]}"), []string{"on.workflow_dispatch.inputs.a.options input-invalid"}},
		"a default not an option": {inputs("a: {type: choice, options: [b], default: c}"), []string{"on.workflow_dispatch.inputs.a.default input-invalid"}},
		"26 inputs":               {inputs(strings.Join(many, ", ")), []string{"on.workflow_dispatch.inputs input-invalid"}},
		"a call's input, no type": {on("{workflow_call: {inputs: {a: }}}"), []string{"on.workflow_call.inputs.a input-invalid"}},
		"a call's choice":         {on("{workflow_call: {inputs: {a: {type: choice, options: [b]}}}}"), []string{"on.workflow_call.inputs.a.type input-invalid"}},
		"an access nobody has":    {job("permissions: {contents: admin, id-token: read, vulnerability-alerts: write}"), []string{"jobs.a.permissions.contents access-invalid", "jobs.a.permissions.id-token access-invalid", "jobs.a.permissions.vulnerability-alerts access-invalid"}},
		"a queue that cancels":    {job("concurrency: {group: g, queue: max, cancel-in-progress: true}"), []string{"jobs.a.concurrency.queue queue-and-cancel"}},
		"a call on a runner":      {job("uses: ./.github/workflows/b.yml"), []string{"jobs.a.runs-on call-invalid", "jobs.a.steps call-invalid"}},
		"a call by expression":    {"on: push\njobs: {a: {uses: './.github/workflows/${{ inputs.a }}.yml'}}\n", []string{"jobs.a.uses call-invalid"}},
		"a call at its own ref":   {"on: push\njobs: {a: {uses: $/.github/workflows/b.yml@v1}}\n", []string{"jobs.a.uses call-invalid"}},
		"a call at a full ref":    {"on: push\njobs: {a: {uses: o/r/.github/workflows/b.yml@refs/heads/main}}\n", []string{"jobs.a.uses call-invalid"}},
		"a wait with an if":       {"on: push\njobs: {a: {runs-on: x, steps: [{id: b, run: c, background: true}, {wait: b, if: always()}]}}\n", []string{"jobs.a.steps[1].if step-invalid"}},
		"a step's ID twice":       {"on: push\njobs: {a: {runs-on: x, steps: [{id: b, run: c}, {parallel: [{id: b, run: d}]}]}}\n", []string{"jobs.a.steps[1].parallel[0].id step-invalid"}},
		"half a minute":           {"on: push\njobs: {a: {runs-on: x, steps: [{run: b, timeout-minutes: 0.5}]}}\n", []string{"jobs.a.steps[0].timeout-minutes step-invalid"}},
		"GitHub's reason is first": {"on: [push, nope]\njobs: {}\n",
			[]string{"jobs component-missing", "on event-unknown"}},

		// What no page settles.
		"an attribute nobody knows": {job("run-on: x"), []string{"jobs.a.run-on attribute-unknown"}},
		"a top level's":             {"job: {}\n" + job(), []string{"job attribute-unknown"}},
		"a step's":                  {"on: push\njobs: {a: {runs-on: x, steps: [{runs: make, run: make}]}}\n", []string{"jobs.a.steps[0].runs attribute-unknown"}},
		"an event's":                {on("{issues: {branches: [a]}, push: {types: [a]}}"), []string{"on.issues.branches attribute-unknown", "on.push.types attribute-unknown"}},
		"a call's on a job":         {job("with: {a: b}"), []string{"jobs.a.with attribute-unknown"}},
		"a permission":              {job("permissions: {content: read}"), []string{"jobs.a.permissions.content attribute-unknown"}},
		"an event nobody knows":     {on("[pushes]"), []string{"on event-unknown"}},
		"an event of comments":      {on("pull_request_comment"), []string{"on event-unknown"}},
		"an event twice":            {on("[push, push]"), []string{"on key-twice"}},
		"an activity nobody knows":  {on("{issues: {types: [open]}}"), []string{"on.issues.types value-not-documented"}},
		"no cron":                   {on("{schedule: [{timezone: UTC}]}"), []string{"on.schedule[0] attribute-missing"}},
		"a schedule of nothing":     {on("{schedule: }"), []string{"on.schedule value-shape"}},
		"a schedule of none":        {on("{schedule: []}"), []string{"on.schedule value-not-documented"}},
		"a choice of nothing":       {inputs("a: {type: choice}"), []string{"on.workflow_dispatch.inputs.a attribute-missing"}},
		"a default list":            {inputs("a: {default: [b]}"), []string{"on.workflow_dispatch.inputs.a.default value-shape"}},
		"a required text":           {inputs("a: {required: 'true'}"), []string{"on.workflow_dispatch.inputs.a.required value-shape"}},
		"an output of nothing":      {on("{workflow_call: {outputs: {a: {description: b}}}}"), []string{"on.workflow_call.outputs.a attribute-missing"}},
		"events as a number":        {on("1"), []string{"on event-unknown"}},
		"an event's list":           {on("{push: [main]}"), []string{"on.push value-shape"}},
		"filters of null":           {on("{push: {branches: }}"), []string{"on.push.branches value-shape"}},
		"jobs as a list":            {"on: push\njobs: [a]\n", []string{"jobs value-shape"}},
		"a job as a text":           {"on: push\njobs: {a: b}\n", []string{"jobs.a value-shape"}},
		"steps as a map":            {"on: push\njobs: {a: {runs-on: x, steps: {run: b}}}\n", []string{"jobs.a.steps value-shape"}},
		"a step as a text":          {"on: push\njobs: {a: {runs-on: x, steps: [make]}}\n", []string{"jobs.a.steps[0] value-shape"}},
		"a step of nothing":         {"on: push\njobs: {a: {runs-on: x, steps: [{name: b}]}}\n", []string{"jobs.a.steps[0] step-type-unclear"}},
		"a step of two":             {"on: push\njobs: {a: {runs-on: x, steps: [{run: b, uses: c}]}}\n", []string{"jobs.a.steps[0] step-type-unclear"}},
		"a name that is a list":     {job("name: [b]"), []string{"jobs.a.name value-shape"}},
		"a version for a name":      {job("name: 1.10"), []string{"jobs.a.name number-unclear"}},
		"a version for a branch":    {on("{push: {branches: [1.0]}}"), []string{"on.push.branches[0] number-unclear"}},
		"infinity":                  {job("strategy: {matrix: {a: [.inf, 1e20, 12345678901234567890, -0]}}"), slices.Repeat([]string{"number-unclear"}, 4)},
		"an empty matrix":           {job("strategy: {matrix: {}}"), []string{"jobs.a.strategy.matrix value-not-documented"}},
		"a variable of none":        {job("strategy: {matrix: {a: []}}"), []string{"jobs.a.strategy.matrix.a value-not-documented"}},
		"a variable of one":         {job("strategy: {matrix: {a: b}}"), []string{"jobs.a.strategy.matrix.a value-shape"}},
		"one variable twice":        {job("strategy: {matrix: {os: [a], OS: [b]}}"), []string{"jobs.a.strategy.matrix.OS key-twice"}},
		"an include as a map":       {job("strategy: {matrix: {include: {a: b}}}"), []string{"jobs.a.strategy.matrix.include value-shape"}},
		"a timeout of none":         {job("timeout-minutes: 0"), []string{"jobs.a.timeout-minutes value-not-documented"}},
		"a timeout in words":        {job("timeout-minutes: '5'"), []string{"jobs.a.timeout-minutes value-shape"}},
		"a flag in words":           {job("continue-on-error: 'true'"), []string{"jobs.a.continue-on-error value-shape"}},
		"a runner of nothing":       {"on: push\njobs: {a: {runs-on: [], " + steps + "}, b: {runs-on: {}, " + steps + "}}\n", []string{"jobs.a.runs-on value-not-documented", "jobs.b.runs-on value-not-documented"}},
		"an environment, no name":   {job("environment: {url: b}"), []string{"jobs.a.environment attribute-missing"}},
		"a group with no name":      {job("concurrency: {cancel-in-progress: true}"), []string{"jobs.a.concurrency attribute-missing"}},
		"a call of no file":         {"on: push\njobs: {a: {uses: actions/checkout@v6}}\n", []string{"jobs.a.uses value-not-documented"}},
		"secrets in a word":         {"on: push\njobs: {a: {uses: ./.github/workflows/b.yml, secrets: all}}\n", []string{"jobs.a.secrets value-not-documented"}},
		"a need of nobody":          {job("needs: b"), []string{"jobs.a needs-unknown"}},
		"a need of itself":          {job("needs: a"), []string{"jobs.a needs-cycle"}},
		"needs in a ring":           {"on: push\njobs:\n  a: {needs: b, runs-on: x, " + steps + "}\n  b: {needs: [a], runs-on: x, " + steps + "}\n", []string{"jobs.a needs-cycle"}},
		"job IDs but for their case": {"on: push\njobs:\n  a: {runs-on: x, " + steps + "}\n  A: {runs-on: x, " + steps + "}\n",
			[]string{"jobs.A key-twice"}},

		// YAML's traps.
		"an attribute twice":   {job("name: b", "name: c"), []string{"jobs.a.name key-twice"}},
		"a variable twice":     {job("env: {A: 1, A: 2}"), []string{"jobs.a.env.A key-twice"}},
		"a merge":              {job("env: {<<: {A: b}}"), []string{"jobs.a.env.<< merged"}},
		"a tag":                {job("env: !!set {a}"), []string{"jobs.a.env tagged"}},
		"a key that is true":   {"true: push\njobs: {a: {runs-on: x, " + steps + "}}\n", []string{"on component-missing", "true key-not-text"}},
		"a key that is a list": {job("env: {[a]: b}"), []string{"jobs.a.env. key-not-text"}},
		"a key like a version": {job("env: {1.10: b}"), []string{"jobs.a.env.1.10 key-not-text"}},
		"several documents":    {job() + "---\n" + job(), []string{"several-documents"}},
	}
	seen := map[Reason]bool{ExcessiveAliasing: true} // TestAliases
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got := refusedAs(tt.text)
			if name == "infinity" {
				for i := range got {
					got[i] = got[i][strings.LastIndex(got[i], " ")+1:]
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("refused as %q, want %q, of\n%.400s", got, tt.want, tt.text)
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

// TestAliases has aliases of aliases, that make a file of a few lines too big to hold,
// and an ordinary use of one that isn't refused.
func TestAliases(t *testing.T) {
	var bomb strings.Builder
	bomb.WriteString("a0: &a0 [1, 2, 3, 4, 5, 6, 7, 8, 9]\n")
	for i := range 60 {
		fmt.Fprintf(&bomb, "a%d: &a%d [%s]\n", i+1, i+1, strings.TrimSuffix(strings.Repeat(fmt.Sprintf("*a%d, ", i), 9), ", "))
	}
	long := "a: &a " + strings.Repeat("x", 400_000) + "\nb: &b [" + strings.TrimSuffix(strings.Repeat("*a, ", 5000), ", ") + "]\n"
	for name, text := range map[string]string{"lists": bomb.String(), "a text": long} {
		if got, want := refusedAs(text), []string{"excessive-aliasing"}; !slices.Equal(got, want) {
			t.Errorf("%s: %q", name, got)
		}
	}

	var ordinary strings.Builder
	ordinary.WriteString("on: push\njobs:\n  a0: &job\n    runs-on: x\n    " + steps + "\n    env: {")
	for i := range 50 {
		fmt.Fprintf(&ordinary, "V%d: a, ", i)
	}
	ordinary.WriteString("}\n")
	for i := range 250 {
		fmt.Fprintf(&ordinary, "  b%d: *job\n", i)
	}
	if got := len(mustRead(t, ordinary.String()).Jobs); got != 251 {
		t.Errorf("%d jobs", got)
	}
}

// TestExpressionsAreKept: an expression is the text it is in, wherever one may be.
func TestExpressionsAreKept(t *testing.T) {
	const e = "${{ fromJSON(vars.X) }}"
	w := mustRead(t, "run-name: r "+e+"\n"+job("name: n "+e, "if: "+e, "timeout-minutes: "+e, "continue-on-error: "+e,
		"strategy: {matrix: '"+e+"', fail-fast: '"+e+"', max-parallel: '"+e+"'}", "environment: "+e, "concurrency: "+e))
	j := w.Jobs[0]
	got := []string{w.RunName, j.Name, j.If, j.Timeout.Expr, j.ContinueOnError.Expr, j.Strategy.Matrix.Expr, j.Strategy.FailFast.Expr,
		j.Strategy.MaxParallel.Expr, j.Environment.Name, j.Concurrency.Group}
	if want := []string{"r " + e, "n " + e, e, e, e, e, e, e, e, e}; !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

// TestDefaults: what a job that says little has.
func TestDefaults(t *testing.T) {
	w := mustRead(t, job("strategy: {matrix: {a: [1]}}", "environment: e", "concurrency: g"))
	j := w.Jobs[0]
	if !j.Strategy.FailFast.Value || !j.Environment.Deployment.Value || j.Concurrency.Queue != "single" || j.ContinueOnError.Value ||
		j.Timeout != (Count{}) || j.Permissions != nil || w.Permissions != nil || w.On[0].Types != nil {
		t.Errorf("%+v", w)
	}
	if got := mustRead(t, "permissions: {}\nrun-name: '  '\n"+job()); got.Permissions == nil || got.RunName != "" {
		t.Errorf("no permissions, and a blank run-name: %+v", got)
	}
}

func TestMatrixName(t *testing.T) {
	for text, want := range map[string]string{
		job("strategy: {matrix: {os: [a, b]}}", "name: 'test (${{ matrix.os }})'"): "test (${{ matrix.os }})",
		job("strategy: {matrix: {os: [a, b]}}"):                                    "a",
		job("strategy: {fail-fast: false}", "name: b"):                             "",
		job("name: b"): "",
	} {
		if got := mustRead(t, text).Jobs[0].MatrixName(); got != want {
			t.Errorf("%q, want %q, of\n%s", got, want, text)
		}
	}
}

// TestNameOf: a workflow's name is its file's, the path if it has none or GitHub refuses
// the file, and isn't known if only the twin does.
func TestNameOf(t *testing.T) {
	const path = ".github/workflows/ci.yml"
	for name, c := range map[string]struct{ text, want string }{
		"a name":                       {"name: CI\n" + job(), "CI"},
		"none":                         {job(), path},
		"null":                         {"name:\n" + job(), ""}, // the pages have a text
		"blank":                        {"name: ' '\n" + job(), path},
		"one that GitHub refuses":      {"name: CI\non: push\n", path},
		"not YAML":                     {"name: \"CI\n", path},
		"one that the twin refuses":    {"name: CI\nnope: 1\n" + job(), ""},
		"the same, without a name":     {"nope: 1\n" + job(), path},
		"refused by both":              {"name: CI\nnope: 1\non: push\n", path},
		"several documents, one named": {"name: CI\n---\nname: CD\n", ""},
	} {
		got, refusals := NameOf(path, []byte(c.text))
		if got != c.want || (got == "") != (len(refusals) > 0) {
			t.Errorf("%s: %q, want %q; %v", name, got, c.want, refusals)
		}
	}
}

func TestRefusalSays(t *testing.T) {
	_, refusals := Read([]byte(job("needs: b")))
	if len(refusals) != 1 || refusals[0].Reason.Whose() != Twin {
		t.Fatal(refusals)
	}
	if got, want := refusals[0].String(), `jobs.a (line 4): needs-unknown: it needs "b", which is no job of the file`; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	if _, refusals = Read(nil); refusals[0].Reason.Whose() != GitHub {
		t.Error("a file with nothing in it isn't GitHub's to refuse")
	}
}

func FuzzRead(f *testing.F) {
	for _, text := range corpus(f) {
		f.Add(text)
	}
	f.Add([]byte("on: &a [*a]\n? [b]\n: {<<: [*a, {c: 1}]}\njobs: !!set {}\n"))
	f.Fuzz(func(t *testing.T, text []byte) {
		w, refusals := Read(text)
		again, refusedAgain := Read(text)
		if !reflect.DeepEqual(w, again) || !slices.Equal(refusals, refusedAgain) {
			t.Error("two reads differ")
		}
		if len(refusals) > 0 && !reflect.DeepEqual(w, Workflow{}) {
			t.Error("a workflow and a refusal")
		}
		if name, why := NameOf("p", text); (name == "") != (len(why) > 0) {
			t.Errorf("the name %q, and %v", name, why)
		}
	})
}
