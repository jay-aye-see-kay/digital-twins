package workflowplan

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
)

//nolint:gochecknoglobals // a test's flag
var update = flag.Bool("update", false, "write what the corpus plans as, to be read before it is committed")

func mustRead(tb testing.TB, text string) workflowfile.Workflow {
	tb.Helper()
	w, refusals := workflowfile.Read([]byte(text))
	if len(refusals) > 0 {
		tb.Fatalf("%v, in:\n%s", refusals, text)
	}
	return w
}

// pushed is a push to main of acme/api, by a twin that knows no variables.
func pushed(tb testing.TB) Context {
	tb.Helper()
	return Context{
		GitHub: map[string]Value{
			"actor": Text("alice"), "event_name": Text("push"), "ref": Text("refs/heads/main"), "ref_name": Text("main"),
			"ref_type": Text("branch"), "head_ref": Text(""), "base_ref": Text(""), "repository": Text("acme/api"),
			"repository_owner": Text("acme"), "workflow": Text("CI"), "sha": Text("c27d339ee6075c1f744c5d4b200f7901aad2c369"),
			"event": mustJSON(tb, `{"head_commit":{"message":"Rework [skip-docs]"},"forced":false,"client_payload":{"versions":[12,14,16]}}`),
		},
		Inputs: Map(),
	}
}

// inPullRequest is the same repository's pull request #7.
func inPullRequest(tb testing.TB) Context {
	tb.Helper()
	c := pushed(tb)
	c.GitHub["event_name"], c.GitHub["ref"], c.GitHub["ref_name"] = Text("pull_request"), Text("refs/pull/7/merge"), Text("7/merge")
	c.GitHub["head_ref"], c.GitHub["base_ref"] = Text("rework"), Text("main")
	c.GitHub["event"] = mustJSON(tb, `{"action":"opened","number":7,"pull_request":{"draft":false,"labels":[{"name":"bug"}],"user":{"login":"bob"},"head":{"repo":{"full_name":"acme/api"}}}}`)
	return c
}

// reasons is `where reason` of each refusal.
func reasons(refusals []Refusal) []string {
	out := make([]string, 0, len(refusals))
	for _, r := range refusals {
		out = append(out, strings.TrimSpace(r.At+" "+string(r.Reason)))
	}
	return out
}

// jobs is a workflow with the jobs given, each `id: attributes`.
func jobs(list ...string) string {
	var out strings.Builder
	out.WriteString("on: push\njobs:\n")
	for _, j := range list {
		id, attributes, _ := strings.Cut(j, ":")
		if attributes = strings.TrimSpace(attributes); attributes != "" {
			attributes += ", "
		}
		if !strings.Contains(attributes, "uses:") {
			if !strings.Contains(attributes, "runs-on:") {
				attributes += "runs-on: x, "
			}
			attributes += "steps: [{run: make}]"
		}
		out.WriteString("  " + id + ": {" + strings.TrimSuffix(attributes, ", ") + "}\n")
	}
	return out.String()
}

func mustPlan(tb testing.TB, text string, c Context) Plan {
	tb.Helper()
	p, refusals := Of(mustRead(tb, text), c)
	if len(refusals) > 0 {
		tb.Fatalf("%v, in:\n%s", refusals, text)
	}
	return p
}

// combinations is what a matrix, in YAML's flow style, makes: each as JSON.
func combinations(tb testing.TB, m string) ([]string, []Refusal) {
	tb.Helper()
	w := mustRead(tb, jobs("a: strategy: {matrix: "+m+"}, name: '${{ toJSON(matrix) }}'"))
	p, refusals := Of(w, pushed(tb))
	out := make([]string, 0, len(p.Jobs))
	for _, j := range p.Jobs {
		out = append(out, mustJSON(tb, j.Name).is())
	}
	return out, refusals
}

// TestMatrix has the pages' examples, to the letter, and what they don't have.
//
//nolint:funlen // a table
func TestMatrix(t *testing.T) {
	for name, tt := range map[string]struct {
		matrix string
		want   []string
	}{
		"two variables, in the page's order": {"{version: [10, 12, 14], os: [ubuntu-latest, windows-latest]}", []string{
			`{"version":10,"os":"ubuntu-latest"}`, `{"version":10,"os":"windows-latest"}`, `{"version":12,"os":"ubuntu-latest"}`,
			`{"version":12,"os":"windows-latest"}`, `{"version":14,"os":"ubuntu-latest"}`, `{"version":14,"os":"windows-latest"}`,
		}},
		"include, as the page goes through it": {
			"{fruit: [apple, pear], animal: [cat, dog], include: [{color: green}, {color: pink, animal: cat}, {fruit: apple, shape: circle}, {fruit: banana}, {fruit: banana, animal: cat}]}",
			[]string{
				`{"fruit":"apple","animal":"cat","color":"pink","shape":"circle"}`,
				`{"fruit":"apple","animal":"dog","color":"green","shape":"circle"}`,
				`{"fruit":"pear","animal":"cat","color":"pink"}`,
				`{"fruit":"pear","animal":"dog","color":"green"}`,
				`{"fruit":"banana"}`,
				`{"fruit":"banana","animal":"cat"}`,
			},
		},
		"exclude, nine jobs of twelve": {
			"{os: [macos-latest, windows-latest], version: [12, 14, 16], environment: [staging, production], exclude: [{os: macos-latest, version: 12, environment: production}, {os: windows-latest, version: 16}]}",
			[]string{
				`{"os":"macos-latest","version":12,"environment":"staging"}`,
				`{"os":"macos-latest","version":14,"environment":"staging"}`,
				`{"os":"macos-latest","version":14,"environment":"production"}`,
				`{"os":"macos-latest","version":16,"environment":"staging"}`,
				`{"os":"macos-latest","version":16,"environment":"production"}`,
				`{"os":"windows-latest","version":12,"environment":"staging"}`,
				`{"os":"windows-latest","version":12,"environment":"production"}`,
				`{"os":"windows-latest","version":14,"environment":"staging"}`,
				`{"os":"windows-latest","version":14,"environment":"production"}`,
			},
		},
		"maps": {`{os: [ubuntu-latest, macos-latest], node: [{version: 14}, {version: 20, env: NODE_OPTIONS=--openssl-legacy-provider}]}`, []string{
			`{"os":"ubuntu-latest","node":{"version":14}}`,
			`{"os":"ubuntu-latest","node":{"version":20,"env":"NODE_OPTIONS=--openssl-legacy-provider"}}`,
			`{"os":"macos-latest","node":{"version":14}}`,
			`{"os":"macos-latest","node":{"version":20,"env":"NODE_OPTIONS=--openssl-legacy-provider"}}`,
		}},
		"an include that expands": {"{os: [windows-latest, ubuntu-latest], node: [14, 16], include: [{os: windows-latest, node: 16, npm: 6}]}", []string{
			`{"os":"windows-latest","node":14}`, `{"os":"windows-latest","node":16,"npm":6}`,
			`{"os":"ubuntu-latest","node":14}`, `{"os":"ubuntu-latest","node":16}`,
		}},
		"an include that adds": {"{os: [windows-latest, ubuntu-latest], version: [16], include: [{os: windows-latest, version: 17}]}", []string{
			`{"os":"windows-latest","version":16}`, `{"os":"ubuntu-latest","version":16}`, `{"os":"windows-latest","version":17}`,
		}},
		"includes alone": {`{include: [{site: "production", datacenter: "site-a"}, {site: "staging", datacenter: "site-b"}]}`, []string{
			`{"site":"production","datacenter":"site-a"}`, `{"site":"staging","datacenter":"site-b"}`,
		}},
		"continue-on-error's": {"{version: [6, 7, 8], experimental: [false], include: [{version: 9, experimental: true}]}", []string{
			`{"version":6,"experimental":false}`, `{"version":7,"experimental":false}`, `{"version":8,"experimental":false}`, `{"version":9,"experimental":true}`,
		}},
		"an event's versions": {"{version: '${{ github.event.client_payload.versions }}'}", []string{`{"version":12}`, `{"version":14}`, `{"version":16}`}},

		"exclude, then include puts it back":  {"{a: [1, 2], exclude: [{a: 1}], include: [{a: 1}]}", []string{`{"a":2}`, `{"a":1}`}},
		"all excluded, and one included":      {"{a: [1], exclude: [{a: 1}], include: [{b: 1}]}", []string{`{"b":1}`}},
		"names without their case":            {"{OS: [x, y], exclude: [{os: x}], include: [{Os: y, B: 1}, {b: 2}]}", []string{`{"OS":"y","B":2}`}},
		"an exclude of a whole map":           {"{a: [{v: 1}, {v: 2}], exclude: [{a: {v: 2}}]}", nil}, // {v: 1} is alike
		"an exclude of a whole list":          {"{a: [[1], x], exclude: [{a: x}]}", []string{`{"a":[1]}`}},
		"a whole one from JSON":               {`"${{ fromJSON('{\"a\":[1,2],\"include\":[{\"a\":2,\"b\":3}],\"exclude\":[{\"a\":1}]}') }}"`, []string{`{"a":2,"b":3}`}},
		"parts from JSON":                     {`{a: "${{ fromJSON('[1,2]') }}", include: "${{ fromJSON('[{\"a\":3}]') }}", exclude: "${{ fromJSON('[{\"a\":1}]') }}"}`, []string{`{"a":2}`, `{"a":3}`}},
		"a value that is an expression":       {`{os: ["${{ github.repository == 'acme/api' && 'large' || 'ubuntu-latest' }}", "${{ github.ref_name }}-x"]}`, []string{`{"os":"large"}`, `{"os":"main-x"}`}},
		"numbers as they are, and not twice":  {"{a: [3.10, '3.10', 0x10]}", []string{`{"a":3.1}`, `{"a":"3.10"}`, `{"a":16}`}},
		"an include whose values are its own": {"{a: [1], include: [{b: 1}, {b: 2, c: '${{ github.actor }}'}]}", []string{`{"a":1,"b":2,"c":"alice"}`}},
	} {
		got, refusals := combinations(t, tt.matrix)
		if tt.want == nil {
			if len(refusals) != 1 || refusals[0].Reason != MatchUnclear {
				t.Errorf("%s: %v %v", name, got, refusals)
			}
			continue
		}
		if len(refusals) > 0 || !slices.Equal(got, tt.want) {
			t.Errorf("%s:\n%s\nwant\n%s\n%v", name, strings.Join(got, "\n"), strings.Join(tt.want, "\n"), refusals)
		}
	}
}

func numbers(n int) string {
	out := make([]string, n)
	for i := range out {
		out[i] = strconv.Itoa(i)
	}
	return "[" + strings.Join(out, ", ") + "]"
}

func TestMatrixRefusals(t *testing.T) {
	const at = "jobs.a.strategy.matrix"
	for name, tt := range map[string]struct{ matrix, want string }{
		"257":                          {"{a: " + numbers(257) + "}", at + " matrix-too-big"},
		"256 and one included":         {"{a: " + numbers(256) + ", include: [{a: x}]}", at + " matrix-too-big"},
		"257 included":                 {"{include: [" + strings.TrimSuffix(strings.Repeat("{a: 1}, ", 257), ", ") + "]}", at + " matrix-too-big"},
		"far more":                     {"{a: &a " + numbers(300) + ", b: *a, c: *a, d: *a, e: *a, f: *a}", at + " matrix-too-big"},
		"far more, nearly all out":     {"{a: &a " + numbers(300) + ", b: *a, c: *a, d: *a, z: [1, 2], exclude: [{z: 1}, {z: 2}]}", at + " too-much"},
		"an output":                    {"'${{ fromJSON(needs.b.outputs.m) }}'", at + " job-output"},
		"an output, of a variable":     {"{a: '${{ fromJSON(needs.b.outputs.m) }}', c: [1]}", at + ".a job-output"},
		"a variable nobody told":       {"{a: ['${{ vars.A }}']}", at + ".a value-unknown"},
		"nothing left":                 {"{a: [1], exclude: [{a: 1}]}", at + " matrix-empty"},
		"no value":                     {"{a: \"${{ fromJSON('[]') }}\"}", at + ".a matrix-empty"},
		"an exclude of no variable":    {"{a: [1], exclude: [{b: 1}]}", at + ".exclude exclude-unknown"},
		"an exclude of nothing":        {"{a: [1], exclude: [{}]}", at + ".exclude exclude-unknown"},
		"16 and '16', excluded":        {"{a: [16], exclude: [{a: '16'}]}", at + ".exclude match-unclear"},
		"x and X, included":            {"{a: [x], include: [{a: X, b: 1}]}", at + ".include match-unclear"},
		"a part of a map":              {"{a: [{b: 1, c: 2}], exclude: [{a: {b: 1}}]}", at + ".exclude match-unclear"},
		"a list, from JSON":            {"\"${{ fromJSON('[1]') }}\"", at + " value-unusable"},
		"a text for a variable":        {"{a: '${{ github.ref }}'}", at + ".a value-unusable"},
		"a text for an entry":          {"{a: [1], include: \"${{ fromJSON('[1]') }}\"}", at + ".include[0] value-unusable"},
		"the matrix itself":            {"{a: ['${{ matrix.b }}']}", at + ".a[0] context-unavailable"},
		"a name that is an expression": {"{include: [{'${{ github.ref }}': 1}]}", at + ".include[0] value-unusable"},
	} {
		text := jobs("b:", "a: needs: b, strategy: {matrix: "+tt.matrix+"}")
		_, refusals := Of(mustRead(t, text), pushed(t))
		if got := reasons(refusals); !slices.Equal(got, []string{tt.want}) {
			t.Errorf("%s: %q, want %q", name, got, tt.want)
		}
	}
	// That one only is alike doesn't matter where another tells them apart.
	if got, refusals := combinations(t, "{a: [16], b: [1], exclude: [{a: '16', b: 2}]}"); len(got) != 1 {
		t.Error(refusals)
	}
	if got, refusals := combinations(t, "{a: "+numbers(256)+"}"); len(got) != 256 {
		t.Error(refusals)
	}
	// The limit is of what is left: 300 less 100.
	if got, refusals := combinations(t, "{a: "+numbers(150)+", b: [1, 2], exclude: ["+strings.TrimSuffix(strings.Repeat("{b: 1}, ", 1), ", ")+"]}"); len(got) != 150 {
		t.Error(refusals)
	}
}

func TestNames(t *testing.T) {
	long := strings.Repeat("a", 60)
	for name, tt := range map[string]struct {
		job  string
		want []string
	}{
		"the ID":                      {"a:", []string{"a"}},
		"its own":                     {"a: name: Build it", []string{"Build it"}},
		"an expression":               {"a: name: 'Build ${{ github.ref_name }}'", []string{"Build main"}},
		"one that comes to nothing":   {"a: name: '${{ github.head_ref }}'", []string{"a"}},
		"of a matrix":                 {"a: strategy: {matrix: {os: [linux, mac], v: [3.10, true]}}", []string{"a (linux, 3.1)", "a (linux, true)", "a (mac, 3.1)", "a (mac, true)"}},
		"its own, of a matrix":        {"a: name: Test, strategy: {matrix: {os: [linux]}}", []string{"Test (linux)"}},
		"with the matrix in it":       {"a: name: 'on ${{ matrix.os }}', strategy: {matrix: {os: [linux, mac], v: [1]}}", []string{"on linux", "on mac"}},
		"with its place in it":        {"a: name: '${{ strategy.job-index }} of ${{ strategy.job-total }}', strategy: {matrix: {os: [linux, mac]}}", []string{"0 of 2", "1 of 2"}},
		"with what is in the matrix":  {"a: strategy: {matrix: {node: [{v: 14}, {v: 20, env: [x, {y: z}]}]}}", []string{"a (14)", "a (20, x, z)"}},
		"with what an include brings": {"a: strategy: {matrix: {os: [linux, mac], include: [{os: mac, arch: arm, extra: ''}]}}", []string{"a (linux)", "a (mac, arm)"}},
		"of nothing":                  {"a: strategy: {matrix: {os: ['', x]}}", []string{"a", "a (x)"}},
		"a long one":                  {"a: strategy: {matrix: {os: [" + long + "], v: [" + long + "]}}", []string{"a (" + long + ", " + strings.Repeat("a", 32) + "..."}},
		"a long one of 100":           {"a: strategy: {matrix: {os: [" + strings.Repeat("a", 96) + "]}}", []string{"a (" + strings.Repeat("a", 96) + ")"}},
		"a long one of its own":       {"a: name: '${{ matrix.os }}" + long + "', strategy: {matrix: {os: [" + long + "]}}", []string{long + long}},
	} {
		p := mustPlan(t, jobs(tt.job), pushed(t))
		got := make([]string, len(p.Jobs))
		for i, j := range p.Jobs {
			got[i] = j.Name
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: %q, want %q", name, got, tt.want)
		}
	}
}

// TestObservedNames: the names of matrices' jobs that public repositories have, whose
// values are known from the runner's label, the last of them (docs/public-ci.md).
func TestObservedNames(t *testing.T) {
	const m = `{include: [{config: default, shard: 5, num_shards: 10, runner: mt-l-x86iavx512-16-128}, {config: inductor_aoti_fallback, shard: 1, num_shards: 2, runner: mt-l-x86iamx-8-64, unstable: unstable}]}`
	p := mustPlan(t, jobs("test: runs-on: '${{ matrix.runner }}', strategy: {matrix: "+m+"}"), pushed(t))
	for i, want := range []struct{ name, label string }{
		{"test (default, 5, 10, mt-l-x86iavx512-16-128)", "mt-l-x86iavx512-16-128"},
		{"test (inductor_aoti_fallback, 1, 2, mt-l-x86iamx-8-64, unstable)", "mt-l-x86iamx-8-64"},
	} {
		if j := p.Jobs[i]; j.Name != want.name || !slices.Equal(j.Labels, []string{want.label}) || j.MatrixName != "test" {
			t.Errorf("%+v, want %+v", j, want)
		}
	}
}

func TestLabels(t *testing.T) {
	for on, want := range map[string]string{
		"ubuntu-latest":                                             "ubuntu-latest",
		"[self-hosted, linux, x64]":                                 "self-hosted linux x64",
		"[self-hosted, '${{ github.ref_name }}']":                   "self-hosted main",
		"\"${{ fromJSON('[\\\"self-hosted\\\", \\\"big\\\"]') }}\"": "self-hosted big",
		"\"${{ github.ref == 'x' && 'large' || 'small' }}\"":        "small",
		"'${{ github.head_ref }}'":                                  "jobs.a.runs-on value-unusable",
		"'${{ vars.RUNNER }}'":                                      "jobs.a.runs-on value-unknown",
		"\"${{ vars.RUNNER || 'x' }}\"":                             "jobs.a.runs-on value-unknown",
		"\"${{ fromJSON('[]') }}\"":                                 "jobs.a.runs-on value-unusable",
		"\"${{ fromJSON('{}') }}\"":                                 "jobs.a.runs-on value-unusable",
		"{group: big}":                                              "jobs.a.runs-on.group unplanned-group",
		"{labels: [x, y]}":                                          "x y",
		"'${{ needs.b.outputs.runner }}'":                           "jobs.a.runs-on job-output",
		"'${{ env.RUNNER }}'":                                       "jobs.a.runs-on context-unavailable",
		"'${{ matrix.os }}'":                                        "jobs.a.runs-on value-unusable",
	} {
		p, refusals := Of(mustRead(t, jobs("b:", "a: needs: b, runs-on: "+on)), pushed(t))
		got := strings.Join(reasons(refusals), " ")
		if len(refusals) == 0 {
			got = strings.Join(p.Jobs[1].Labels, " ")
		}
		if got != want {
			t.Errorf("%s: %s, want %s", on, got, want)
		}
	}
}

// TestRest is of what else a job's plan has.
func TestRest(t *testing.T) {
	p := mustPlan(t, "run-name: Deploy ${{ github.ref_name }} by @${{ github.actor }}\n"+jobs(
		"a: continue-on-error: '${{ matrix.v == 2 }}', timeout-minutes: '${{ matrix.v }}', strategy: {fail-fast: \"${{ github.ref != 'refs/heads/main' }}\", max-parallel: 2, matrix: {v: [1, 2]}}",
		"b: needs: a, timeout-minutes: 5, continue-on-error: true, strategy: {fail-fast: true, matrix: {v: [1]}}",
	), pushed(t))
	got, err := json.Marshal(p.Jobs)
	if err != nil {
		t.Fatal(err)
	}
	const want = `[{"key":"a","name":"a (1)","matrix_name":"a","matrix":{"v":"1"},"labels":["x"],"when":"success","fail_fast":false,"timeout_minutes":1},` +
		`{"key":"a","name":"a (2)","matrix_name":"a","matrix":{"v":"2"},"labels":["x"],"when":"success","continue_on_error":true,"fail_fast":false,"timeout_minutes":2},` +
		`{"key":"b","name":"b (1)","matrix_name":"b","matrix":{"v":"1"},"labels":["x"],"needs":["a"],"when":"success","continue_on_error":true,"timeout_minutes":5}]`
	if string(got) != want || p.Title != "Deploy main by @alice" {
		t.Errorf("%q\n%s\nwant\n%s", p.Title, got, want)
	}
	if p := mustPlan(t, "run-name: ' ${{ github.head_ref }} '\n"+jobs("a:"), pushed(t)); p.Title != "" {
		t.Errorf("a title of spaces: %q", p.Title)
	}
}

// TestRefusals has what a plan can't be made of, and which of it a job that is certain to
// be skipped doesn't need.
func TestRefusals(t *testing.T) {
	for name, tt := range map[string]struct {
		text string
		want []string
	}{
		"a group without a name":        {"concurrency: '${{ inputs.a }}'\n" + jobs("a:"), []string{"concurrency.group value-unusable"}},
		"a group that isn't known":      {"concurrency: {group: '${{ vars.G }}'}\n" + jobs("a:"), []string{"concurrency.group value-unknown"}},
		"a job's group from an output":  {jobs("a:", "b: needs: a, concurrency: 'x-${{ needs.a.outputs.y }}'"), []string{"jobs.b.concurrency.group job-output"}},
		"a job's group of no name":      {jobs("a: concurrency: '${{ inputs.a }}'"), []string{"jobs.a.concurrency.group value-unusable"}},
		"max, and cancels":              {jobs("a: concurrency: {group: g, queue: max, cancel-in-progress: \"${{ github.event_name == 'push' }}\"}"), []string{"jobs.a.concurrency.cancel-in-progress value-unusable"}},
		"a cancel that isn't a flag":    {"concurrency: {group: g, cancel-in-progress: '${{ github.ref }}'}\n" + jobs("a:"), []string{"concurrency.cancel-in-progress value-unusable"}},
		"an environment without a name": {jobs("a: environment: \"${{ '' }}\""), []string{"jobs.a.environment.name value-unusable"}},
		"a call":                        {jobs("a: uses: ./.github/workflows/b.yml"), []string{"jobs.a.uses unplanned-call"}},
		"a group beside a call":         {jobs("a: uses: ./.github/workflows/b.yml, concurrency: g"), []string{"jobs.a.uses unplanned-call"}},
		"a name with no matrix":         {jobs("a: name: '${{ github.ref }}', strategy: {matrix: {v: [1, 2]}}"), []string{"jobs.a.name name-unclear"}},
		"a flag that isn't one":         {jobs("a: continue-on-error: '${{ matrix.x }}', strategy: {matrix: {v: [1]}}"), []string{"jobs.a.continue-on-error value-unusable"}},
		"half a minute":                 {jobs("a: timeout-minutes: '${{ matrix.v }}', strategy: {matrix: {v: [0.5]}}"), []string{"jobs.a.timeout-minutes value-unusable"}},
		"a strategy without a matrix":   {jobs("a: name: '${{ strategy.job-index }}'"), []string{"jobs.a.name value-unknown"}},
		"a list for a name":             {jobs("a: name: \"${{ fromJSON('[1]') }}\""), []string{"jobs.a.name value-unusable"}},
		"a secret in an if":             {jobs("a: if: secrets.A != ''"), []string{"jobs.a.if context-unavailable"}},
		"the matrix in an if":           {jobs("a: if: matrix.a, strategy: {matrix: {a: [1]}}"), []string{"jobs.a.if context-unavailable"}},
		"always() in a name":            {jobs("a: name: '${{ always() }}'"), []string{"jobs.a.name function-unavailable"}},
		"hashFiles in an if":            {jobs("a: if: hashFiles('a') != ''"), []string{"jobs.a.if function-unavailable"}},
		"what isn't there":              {jobs("a: if: foo.bar == baz()"), []string{"jobs.a.if name-unknown", "jobs.a.if name-unknown"}},
		"too few values":                {jobs("a: if: contains('a')"), []string{"jobs.a.if arguments-wrong"}},
		"an if beside an expression":    {jobs("a: if: '${{ true }} && false'"), []string{"jobs.a.if if-mixed"}},
		"an if in double quotes":        {jobs("a: if: 'github.ref == \"x\"'"), []string{"jobs.a.if double-quotes"}},
		"an if of what isn't known":     {jobs("a: if: vars.X == 'y'"), []string{"jobs.a.if value-unknown"}},
		"the same, after another":       {jobs("a:", "b: needs: a, if: vars.X == 'y'"), []string{"jobs.b.if value-unknown"}},
		"a runner's file":               {jobs("a: name: '${{ github.workspace }}'"), []string{"jobs.a.name runner-only"}},
		"GitHub's comes first":          {jobs("a: if: '${{ x'", "b: if: secrets.A"), []string{"jobs.b.if context-unavailable", "jobs.a.if expression-malformed"}},
		"all at once":                   {jobs("a: concurrency: g, runs-on: {group: g}", "b: runs-on: '${{ vars.A }}'"), []string{"jobs.a.runs-on.group unplanned-group", "jobs.b.runs-on value-unknown"}},
		"unread where it isn't looked":  {jobs("a: concurrency: '${{ secrets.A }}', environment: {name: e, url: '${{ secrets.B }}'}"), []string{"jobs.a.concurrency.group context-unavailable", "jobs.a.environment.url context-unavailable"}},
		"a called workflow's":           {"on: {workflow_call: {inputs: {a: {type: string, default: '${{ secrets.A }}'}}, outputs: {b: {value: '${{ needs.a.outputs.b }}'}}}}\n" + strings.TrimPrefix(jobs("a:"), "on: push\n"), []string{"on.workflow_call.inputs.a.default context-unavailable", "on.workflow_call.outputs.b.value context-unavailable"}},
		"what a call is given":          {jobs("a: uses: ./.github/workflows/b.yml, with: {x: '${{ secrets.A }}'}, secrets: {y: '${{ env.B }}'}"), []string{"jobs.a.with.x context-unavailable", "jobs.a.secrets.y context-unavailable"}},

		// Skipped for certain.
		"skipped, with all of them": {jobs(
			"a: if: false, concurrency: g, environment: e, timeout-minutes: '${{ fromJSON(vars.T) }}'",
			"b: if: github.event_name == 'release', uses: ./.github/workflows/b.yml",
			"c: needs: b, environment: e",
			"d: if: false, needs: c, strategy: {max-parallel: 1, matrix: '${{ fromJSON(needs.c.outputs.m) }}'}",
			"e: if: false, runs-on: '${{ matrix.os }}', strategy: {matrix: {os: '${{ fromJSON(vars.OS) }}'}}",
		), nil},
	} {
		p, refusals := Of(mustRead(t, tt.text), pushed(t))
		if got := reasons(refusals); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %q, want %q", name, got, tt.want)
		}
		if (len(p.Jobs) == 0) != (len(refusals) > 0) {
			t.Errorf("%s: %d jobs and %v", name, len(p.Jobs), refusals)
		}
	}
}

// TestGroups: the concurrency group of a run and of a job is worked out, by the page's
// examples, with whether it cancels what holds it.
// https://docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/control-workflow-concurrency
func TestGroups(t *testing.T) {
	c := pushed(t)
	c.GitHub["head_ref"], c.GitHub["run_id"], c.GitHub["workflow"] = Text(""), Text("42"), Text("CI")
	for text, want := range map[string]string{
		"concurrency: prod": "prod", "concurrency: 'ci-${{ github.ref }}'": "ci-refs/heads/main", "run-name: x": "none",
		"concurrency: {group: production-deploy, queue: max}":                                                                                "production-deploy, max",
		"concurrency: {group: a, queue: single, cancel-in-progress: true}":                                                                   "a, cancels",
		"concurrency: {group: a, queue: max, cancel-in-progress: \"${{ github.ref == 'x' }}\"}":                                              "a, max",
		"concurrency: {group: '${{ github.head_ref || github.run_id }}', cancel-in-progress: true}":                                          "42, cancels",
		"concurrency: {group: '${{ github.workflow }}-${{ github.ref }}', cancel-in-progress: \"${{ !contains(github.ref, 'release/') }}\"}": "CI-refs/heads/main, cancels",
		"concurrency: {group: '${{ github.workflow }}-${{ github.ref }}', cancel-in-progress: \"${{ !contains(github.ref, 'main') }}\"}":     "CI-refs/heads/main",
	} {
		if got := groupText(mustPlan(t, text+"\n"+jobs("a:"), c).Concurrency); got != want {
			t.Errorf("%s: %s, want %s", text, got, want)
		}
	}
	p := mustPlan(t, jobs(
		"a: concurrency: staging",
		"b: concurrency: {group: 'os-${{ matrix.os }}', cancel-in-progress: '${{ matrix.last }}'}, strategy: {max-parallel: 1, matrix: {include: [{os: x, last: false}, {os: y, last: true}]}}",
		"c: strategy: {max-parallel: 2, matrix: {os: [x, y]}}",
		"d: if: false, concurrency: '${{ vars.G }}'",
	), c)
	got := make([]string, 0, len(p.Jobs))
	for _, j := range p.Jobs {
		got = append(got, fmt.Sprintf("%s: %s, %d", j.Name, groupText(j.Concurrency), j.MaxParallel))
	}
	if want := []string{"a: staging, 0", "b (x, false): os-x, 1", "b (y, true): os-y, cancels, 1", "c (x): none, 0", "c (y): none, 0", "d: none, 0"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

func groupText(c *Concurrency) string {
	if c == nil {
		return "none"
	}
	out := c.Group
	if c.CancelInProgress {
		out += ", cancels"
	}
	if c.Queue != "" {
		out += ", " + c.Queue
	}
	return out
}

// TestSkippedMatrix: a matrix that is certain to be skipped is one job with its raw name, and
// its raw labels where they name the matrix. One that may run has those beside its own.
func TestSkippedMatrix(t *testing.T) {
	p := mustPlan(t, jobs(
		"a: if: false, name: 'on ${{ matrix.os }}', strategy: {matrix: {os: [x, y]}}",
		"b: if: false, runs-on: '${{ matrix.os }}', strategy: {matrix: {os: [x, y]}}",
		"c: if: false, uses: ./.github/workflows/b.yml, strategy: {matrix: {os: [x, y]}}",
		"d: runs-on: [z, '${{ matrix.os }}'], strategy: {matrix: {os: [x]}}",
	), pushed(t))
	got, err := json.Marshal(p.Jobs)
	if err != nil {
		t.Fatal(err)
	}
	const want = `[{"key":"a","name":"on ${{ matrix.os }}","matrix_name":"on ${{ matrix.os }}","labels":["x"],"when":"never"},` +
		`{"key":"b","name":"b","matrix_name":"b","matrix_labels":["${{ matrix.os }}"],"labels":["${{ matrix.os }}"],"when":"never"},` +
		`{"key":"c","name":"c","matrix_name":"c","when":"never"},` +
		`{"key":"d","name":"d (x)","matrix_name":"d","matrix_labels":["z","${{ matrix.os }}"],"matrix":{"os":"x"},"labels":["z","x"],"when":"success"}]`
	if string(got) != want {
		t.Errorf("%s\nwant\n%s", got, want)
	}
}

// TestCorpus plans the workflows of the reader's corpus, for a push and for a pull
// request, as plans.want has them.
func TestCorpus(t *testing.T) {
	names, err := filepath.Glob("../workflowfile/testdata/reads/*.yml")
	if err != nil || len(names) < 10 {
		t.Fatal(names, err)
	}
	var out strings.Builder
	for _, name := range names {
		text, err := os.ReadFile(name) //nolint:gosec // G304: a name of testdata
		if err != nil {
			t.Fatal(err)
		}
		for _, on := range []struct {
			event string
			c     Context
		}{{"push", pushed(t)}, {"pull_request", inPullRequest(t)}} {
			fmt.Fprintf(&out, "== %s on %s\n", filepath.Base(name), on.event)
			p, refusals := Of(mustRead(t, string(text)), on.c)
			for _, r := range refusals {
				fmt.Fprintf(&out, "%s\n", r)
			}
			for _, j := range p.Jobs {
				line, err := json.Marshal(j)
				if err != nil {
					t.Fatal(err)
				}
				fmt.Fprintf(&out, "%s\n", line)
			}
		}
	}
	file := filepath.Join("testdata", "plans.want")
	if *update {
		if err := os.WriteFile(file, []byte(out.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(file) //nolint:gosec // G304: a name of testdata
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if out.String() != string(want) {
		t.Errorf("the corpus plans as\n%s\nand plans.want has\n%s", out.String(), want)
	}
}

// TestTooManyJobs: a file that would take long to plan is refused, and one of many jobs
// isn't.
func TestTooManyJobs(t *testing.T) {
	plain := make([]string, 0, 2001)
	plain = append(plain, "j0:")
	matrices := []string{"j0: strategy: {matrix: {a: &a " + numbers(250) + "}}"}
	for i := range 2000 {
		plain = append(plain, fmt.Sprintf("j%d: needs: j%d", i+1, i))
		if i < 250 {
			matrices = append(matrices, fmt.Sprintf("j%d: strategy: {matrix: {a: *a}}", i+1))
		}
	}
	if got := len(mustPlan(t, jobs(plain...), pushed(t)).Jobs); got != 2001 {
		t.Errorf("%d jobs", got)
	}
	_, refusals := Of(mustRead(t, jobs(matrices...)), pushed(t))
	if len(refusals) == 0 || refusals[0].Reason != TooMuch {
		t.Errorf("%v", refusals)
	}
}

// TestDocsReasons holds the doc's table of reasons against the code.
func TestDocsReasons(t *testing.T) {
	text, err := os.ReadFile("../../../docs/actions.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, reason := range Reasons() {
		row := regexp.MustCompile("(?m)^\\| [^|]*`" + regexp.QuoteMeta(string(reason)) + "`[^|]*\\| +" + string(reason.Whose()) + " +\\|")
		if !row.Match(text) {
			t.Errorf("docs/actions.md has no row of %s, %s's", reason, reason.Whose())
		}
	}
}

func FuzzOf(f *testing.F) {
	names, err := filepath.Glob("../workflowfile/testdata/reads/*.yml")
	if err != nil {
		f.Fatal(err)
	}
	for _, name := range names {
		text, err := os.ReadFile(name) //nolint:gosec // G304: a name of testdata
		if err != nil {
			f.Fatal(err)
		}
		f.Add(string(text))
	}
	f.Add(jobs("a: strategy: {matrix: {a: [1, {b: c}], include: [{a: 1, d: '${{ github.event }}'}], exclude: [{a: {b: c}}]}}", "b: needs: a, if: always() && contains(needs.*.result, 'failure')"))
	f.Fuzz(func(t *testing.T, text string) {
		w, unread := workflowfile.Read([]byte(text))
		if len(unread) > 0 {
			return
		}
		p, refusals := Of(w, pushed(t))
		again, refusedAgain := Of(w, pushed(t))
		if !reflect.DeepEqual(p, again) || !slices.Equal(refusals, refusedAgain) {
			t.Error("two plans differ")
		}
		if (len(p.Jobs) == 0) != (len(refusals) > 0) {
			t.Errorf("%d jobs, and %v", len(p.Jobs), refusals)
		}
		for _, j := range p.Jobs {
			if (j.When == "") == (j.If == "") || j.Name == "" || len(j.Labels) == 0 && j.When != WhenNever {
				t.Errorf("a job that can't be told: %+v", j)
			}
		}
	})
}

// FuzzExpression works out any text as an expression, and what is left of it again.
func FuzzExpression(f *testing.F) {
	for _, seed := range []string{
		"always() && needs.build.result == 'success' || !(vars.X && github.event.commits[0].id < 0x1f)",
		"contains(fromJSON('[\"a\"]'), needs.*.result) && format('{0}{{', join(matrix.fruits.*.name, ', '))",
		"case(needs.build.outputs.a == 'b', matrix.vegetables.*.colors[1], toJSON(github))",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		n, why := parse(text)
		if why != nil {
			return
		}
		written := n.String()
		again, why := parse(written)
		if len(written) <= maxExpression && (why != nil || again.String() != written) {
			t.Fatalf("%q is written %q, which is %v, %v", text, written, again, why)
		}
		if (place{contexts: contextNames(), functions: []string{fnHashFiles, fnAlways, fnCancelled, fnFailure, fnSuccess}}).check(n) != nil ||
			n.has(opCall, fnHashFiles, fnAlways, fnCancelled, fnFailure, fnSuccess) {
			return
		}
		for _, truth := range []bool{false, true} {
			e := expressions(t)
			v := e.eval(n, truth)
			if v.known() || len(written) > maxExpression/2 {
				continue
			}
			if why := new(later); v.later != nil {
				if why.add(v.Value); len(why.why) == 0 {
					t.Errorf("%q isn't known, for no reason", text)
				}
			}
			left, why := parse(v.left.String())
			if why != nil {
				t.Fatalf("%q leaves %q: %v", text, v.left, why)
			}
			if rest := expressions(t).eval(left, truth); rest.known() {
				t.Errorf("%q leaves %q, which is known: %s", text, v.left, rest.is())
			}
		}
	})
}
