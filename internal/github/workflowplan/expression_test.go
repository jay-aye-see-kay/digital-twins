package workflowplan

import (
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
)

// fruits and vegetables are the page's, for its object filters.
const (
	fruits     = `[{"name":"apple","quantity":1},{"name":"orange","quantity":2},{"name":"pear","quantity":1}]`
	vegetables = `{"scallions":{"colors":["green","white","red"],"ediblePortions":["roots","stalks"]},
		"beets":{"colors":["purple","red","gold","white","pink"],"ediblePortions":["roots","stems","leaves"]},
		"artichokes":{"colors":["green","purple","red","black"],"ediblePortions":["hearts","stems","leaves"]}}`
)

func mustJSON(tb testing.TB, text string) Value {
	tb.Helper()
	v, ok := FromJSON(text)
	if !ok {
		tb.Fatalf("not JSON: %s", text)
	}
	return v
}

// expressions evaluates in a context of the pages' examples.
func expressions(tb testing.TB) *evaluator {
	tb.Helper()
	c := Context{
		GitHub: map[string]Value{
			"ref": Text("refs/heads/main"), "event_name": Text("push"), "actor": Text("octocat"), "ref_protected": Bool(false),
			"head_ref": Text(""),
			"event": Part(
				Field{"issue", mustJSON(tb, `{"number":7,"labels":[{"name":"bug"},{"name":"help wanted"},{"id":3}],"pull_request":null}`)},
				Field{"commits", mustJSON(tb, `[{"id":"a"},{"id":"b"}]`)},
			),
		},
		Inputs: Map(), Vars: Value{},
	}
	needs := Map(Field{"build", neededJob(resultOf("build"), outputOf("build"))}, Field{"lint", neededJob(resultOf("lint"), outputOf("lint"))})
	return &evaluator{spent: new(int), contexts: map[string]Value{
		"github": c.github(), "inputs": c.Inputs, "vars": c.Vars, "needs": needs,
		"matrix": Map(Field{"fruits", mustJSON(tb, fruits)}, Field{"Vegetables", mustJSON(tb, vegetables)}, Field{"os", Text("ubuntu-latest")}, Field{"node", Number(16)}),
	}}
}

// is what an expression comes to, as one line of JSON, or the reason it is refused for.
func (v Value) is() string {
	if v.open() {
		why := &later{}
		why.add(v)
		out := make([]string, len(why.why))
		for i, r := range why.why {
			out[i] = string(r.Reason)
		}
		return strings.Join(slices.Compact(out), " ")
	}
	var b strings.Builder
	v.writeJSON(&b, false, "")
	return b.String()
}

func eval(tb testing.TB, expr string) string {
	tb.Helper()
	n, why := parse(expr)
	if why != nil {
		return string(why.Reason)
	}
	return expressions(tb).eval(n, false).is()
}

//nolint:funlen // a table
func TestExpressions(t *testing.T) {
	for _, tt := range []struct{ expr, want string }{
		// The page's literals.
		{"null", `null`},
		{"false", `false`},
		{"711", `711`},
		{"-9.2", `-9.2`},
		{"0xff", `255`},
		{"0o17", `15`},
		{"-2.99e-2", `-0.0299`},
		{"'It''s open source!'", `"It's open source!"`},
		{`"double"`, "double-quotes"},
		{`github.event_name == "push"`, "double-quotes"},
		{"0XFF", "expression-malformed"},
		{"0O17", "expression-malformed"},
		{".5", `0.5`},
		{"1.", `1`},
		{"+1", `1`},
		{"-0", `0`},
		{"''", `""`},
		{"''''", `"'"`},
		{"True", "value-unknown"}, // a context, which the check says there isn't

		// What isn't an expression.
		{"", "expression-malformed"},
		{" ", "expression-malformed"},
		{"'open", "expression-malformed"},
		{"(1", "expression-malformed"},
		{"1)", "expression-malformed"},
		{"1 2", "expression-malformed"},
		{"1 = 1", "expression-malformed"},
		{"1 & 1", "expression-malformed"},
		{"a..b", "expression-malformed"},
		{"a.1", "expression-malformed"},
		{"a[1", "expression-malformed"},
		{"a[]", "expression-malformed"},
		{"!", "expression-malformed"},
		{"1abc", "expression-malformed"},
		{"1.2.3", "expression-malformed"},
		{"1e999", "expression-malformed"},
		{"0xffffffffffffffffff", "expression-malformed"},
		{"contains('a',)", "expression-malformed"},
		{"1 + 1", "expression-malformed"},
		{strings.Repeat("(", 60) + "1" + strings.Repeat(")", 60), "too-much"},
		{strings.Repeat("!", 60) + "1", "too-much"},
		{"'" + strings.Repeat("a", maxExpression) + "'", "too-much"},

		// What binds most.
		{"!false && false", `false`},
		{"!(false && false)", `true`},
		{"true || false && false", `true`},
		{"(true || false) && false", `false`},
		{"1 < 2 == true", `true`},
		{"3 > 2 > 1", `false`}, // true > 1
		{"1 == 1 && 2 == 2", `true`},
		{"!1 == 0", `true`}, // false == 0

		// The loose comparison, by the page's table.
		{"null == 0", `true`},
		{"null == ''", `true`},
		{"null == false", `true`},
		{"null == null", `true`},
		{"true == 1", `true`},
		{"false == ''", `true`},
		{"true == 'true'", `false`},
		{"true != 'true'", `true`},
		{"'1' == 1", `true`},
		{"'1.0' == 1", `true`},
		{"'1e0' == 1", `true`},
		{"'01' == 1", `false`},    // not a legal JSON number
		{"'0x10' == 16", `false`}, // the same
		{"' 1' == 1", `false`},
		{"'true' == 1", `false`},
		{"'' == 0", `true`},
		{"'a' == 0", `false`},
		{"'Push' == 'pUSH'", `true`},
		{"'É' == 'é'", `true`},
		{"'a' != 'A'", `false`},
		{"'a' < 1", `false`},
		{"'a' >= 1", `false`},
		{"'2' > 1", `true`},
		{"'a' < 'B'", `true`},
		{"'10' < '9'", `true`}, // as texts
		{"fromJSON('10') < fromJSON('9')", `false`},
		{"null >= 0", `true`},
		{"true > false", `true`},
		{"1 <= 1", `true`},
		{"matrix.fruits == matrix.fruits", `true`}, // the same instance
		{"matrix.fruits == fromJSON('[]')", `false`},
		{"fromJSON('{}') == fromJSON('{}')", `false`},
		{"matrix.fruits != null", `true`},
		{"matrix.fruits == 'a'", `false`},

		// What counts as true, and what && and || give.
		{"!''", `true`},
		{"!0", `true`},
		{"!-0", `true`},
		{"!null", `true`},
		{"!'false'", `false`},
		{"!'0'", `false`},
		{"!fromJSON('[]')", `false`},
		{"1 && 'a'", `"a"`},
		{"0 && 'a'", `0`},
		{"'' || 'b'", `"b"`},
		{"'a' || 'b'", `"a"`},
		{"github.event_name == 'push' && 'x' || 'y'", `"x"`},
		{"github.event_name == 'pull_request' && 'x' || 'y'", `"y"`},

		// Contexts.
		{"github.ref", `"refs/heads/main"`},
		{"github['ref']", `"refs/heads/main"`},
		{"GitHub.REF", `"refs/heads/main"`},
		{"github[format('{0}', 'ref')]", `"refs/heads/main"`},
		{"github.nothing", `null`},
		{"github.nothing.more", `null`},
		{"github.ref.more", `null`},
		{"github.token", `null`},
		{"github.job", `null`},
		{"github.head_ref", `""`},
		{"github.sha", "value-unknown"},
		{"github.workspace", "runner-only"},
		{"github.event.issue.number", `7`},
		{"github.event.issue.nothing", `null`},
		{"github.event.comment", "value-unknown"},
		{"github.event.comment.body", "value-unknown"},
		{"github.event.issue.pull_request", `null`},
		{"github.event != null", `true`},
		{"toJSON(github.event)", "value-unknown"},
		{"inputs.deploy", `null`},
		{"inputs.deploy != true", `true`},
		{"vars.RUNNER", "value-unknown"},
		{"vars", "value-unknown"},
		{"matrix.OS", `"ubuntu-latest"`},
		{"matrix.vegetables.beets.colors[1]", `"red"`},
		{"needs.build.result", "job-result"},
		{"needs.build.outputs.version", "job-output"},
		{"needs.build.outputs['a b']", "job-output"},
		{"needs.other.result", `null`},
		{"needs.build.nothing", `null`},

		// Lists.
		{"github.event.commits[0].id", `"a"`},
		{"github.event.commits['1'].id", `"b"`},
		{"github.event.commits[1.9].id", `"b"`},
		{"github.event.commits[2]", `null`},
		{"github.event.commits[-1]", `null`},
		{"github.event.commits.id", `null`},
		{"github.event.commits[github.event.commits]", "cast-unclear"},

		// Object filters: the page's two, and what isn't there.
		{"matrix.fruits.*.name", `["apple","orange","pear"]`},
		{"matrix.fruits[*].name", `["apple","orange","pear"]`},
		{"matrix.vegetables.*.ediblePortions", `[["roots","stalks"],["roots","stems","leaves"],["hearts","stems","leaves"]]`},
		{"matrix.vegetables.*.ediblePortions.*", `["roots","stalks","roots","stems","leaves","hearts","stems","leaves"]`},
		{"matrix.vegetables.*.ediblePortions[0]", `["roots","roots","hearts"]`},
		{"github.event.issue.labels.*.name", `["bug","help wanted"]`},
		{"github.event.issue.nothing.*.name", `[]`},
		{"matrix.os.*", `[]`},
		{"(matrix.fruits.*).name", `["apple","orange","pear"]`},

		// Functions: the page's examples first.
		{"contains('Hello world', 'llo')", `true`},
		{"contains(github.event.issue.labels.*.name, 'bug')", `true`},
		{`contains(fromJSON('["push", "pull_request"]'), github.event_name)`, `true`},
		{"startsWith('Hello world', 'He')", `true`},
		{"endsWith('Hello world', 'ld')", `true`},
		{"format('Hello {0} {1} {2}', 'Mona', 'the', 'Octocat')", `"Hello Mona the Octocat"`},
		{"format('{{Hello {0} {1} {2}!}}', 'Mona', 'the', 'Octocat')", `"{Hello Mona the Octocat!}"`},
		{"join(github.event.issue.labels.*.name, ', ')", `"bug, help wanted"`},
		{"case(github.ref == 'refs/heads/main', 'production', 'development')", `"production"`},
		{"case(github.ref == 'refs/heads/dev', 'production', startsWith(github.ref, 'refs/heads/m'), 'm', 'unknown')", `"m"`},
		{"case(false, 1, 'unknown')", `"unknown"`},

		{"CONTAINS('HELLO', 'ell')", `true`},
		{"contains(null, 'a')", `false`},
		{"contains('a', null)", `true`},
		{"contains('a1b', 1)", `true`},
		{"contains(fromJSON('[1, 2]'), '2')", `true`},
		{"contains(fromJSON('[1, 2]'), '3')", `false`},
		{"contains(fromJSON('[true]'), 'true')", "cast-unclear"},
		{"contains(fromJSON('[true, \"true\"]'), 'true')", `true`},
		{"contains(matrix.fruits, 'apple')", `false`}, // of maps, as people find out
		{"contains(matrix.vegetables, 'beets')", "cast-unclear"},
		{"contains(needs.*.result, 'failure')", "job-result"},
		{"startsWith('Refs/x', 'refs/')", `true`},
		{"startsWith(matrix.fruits, 'a')", "cast-unclear"},
		{"endsWith(16, 6)", `true`},
		{"format('{0}{0}{1}', 1.50, null)", `"1.51.5"`},
		{"format('{1}', 'a')", "arguments-wrong"},
		{"format('{', 'a')", "arguments-wrong"},
		{"format('{a}', 'a')", "arguments-wrong"},
		{"format('{0}', matrix.fruits)", "cast-unclear"},
		{"join(fromJSON('[1, null, true, \"a\"]'))", `"1,,true,a"`},
		{"join('a', '-')", `"a"`},
		{"join(null)", `""`},
		{"join(fromJSON('[]'))", `""`},
		{"join(matrix.fruits)", "cast-unclear"},
		{"toJson(matrix.fruits[0])", `"{\n  \"name\": \"apple\",\n  \"quantity\": 1\n}"`},
		{"toJSON(fromJSON('{\"a\":[],\"b\":{},\"c\":[1,\"<\"]}'))", `"{\n  \"a\": [],\n  \"b\": {},\n  \"c\": [\n    1,\n    \"<\"\n  ]\n}"`},
		{"toJSON('a')", `"\"a\""`},
		{"fromJSON('3.10')", `3.1`},
		{"fromJSON('true')", `true`},
		{"fromJSON('\"a\"')", `"a"`},
		{"fromJSON(toJSON(matrix.fruits)).*.quantity", `[1,2,1]`},
		{"fromJSON('')", "json-invalid"},
		{"fromJSON('[1,]')", "json-invalid"},
		{"fromJSON('{\"a\":1,\"A\":2}')", "json-invalid"},
		{"fromJSON('1e999')", "json-invalid"},
		{"fromJSON('1 2')", "json-invalid"},
		{"case('a', 1, 2)", "cast-unclear"},
		{"case(true, 1, false, 2)", "arguments-wrong"},

		// How numbers are written.
		{"format('{0}', 3.10)", `"3.1"`},
		{"format('{0}', 100)", `"100"`},
		{"format('{0}', -0.5)", `"-0.5"`},
		{"format('{0}', 160562179776)", `"160562179776"`},
		{"format('{0}', 123456789012345)", `"123456789012345"`},
		{"format('{0}', 1234567890123456)", `"1.23456789012346E+15"`},
		{"format('{0}', 1e21)", `"1E+21"`},
		{"format('{0}', 0.0001)", `"0.0001"`},
		{"format('{0}', 0.00001)", `"1E-05"`},
		{"format('{0}', 0.1234567890123456)", `"0.123456789012346"`},
		{"format('{0}', 999999999999999.9)", `"1E+15"`},

		// What isn't reached isn't asked, and an error isn't passed over.
		{"false && vars.X", `false`},
		{"true || fromJSON('')", `true`},
		{"vars.X && false", "value-unknown"}, // which may be ''
		{"!(vars.X && false)", `true`},
		{"!(vars.X || true)", `false`},
		{"!(fromJSON('') && false)", "json-invalid"},
		{"case(vars.X == 'a', 1, 2)", "value-unknown"},
	} {
		if got := eval(t, tt.expr); got != tt.want {
			t.Errorf("%.80s is %s, want %s", tt.expr, got, tt.want)
		}
	}
}

// TestExpressionsAreWrittenBack: an expression written out is read as itself.
func TestExpressionsAreWrittenBack(t *testing.T) {
	for _, tt := range []struct{ expr, want string }{
		{"a.b['c'].*[0]", "a.b.c.*[0]"},
		{"a['c d']['']", "a['c d']['']"},
		{"a && (b && c) || d", "a && (b && c) || d"},
		{"(a || b) && c", "(a || b) && c"},
		{"((a == b)) != c", "a == b != c"},
		{"!(a == 'It''s') && !b", "!(a == 'It''s') && !b"},
		{"tojson( A )", "toJSON(a)"},
		{"-1e30 < 0xff", "-1e+30 < 255"},
		{"(1).a", "(1).a"},
		{"a < (b == c)", "a < (b == c)"},
	} {
		n, why := parse(tt.expr)
		if why != nil {
			t.Errorf("%s: %v", tt.expr, why)
			continue
		}
		again, why := parse(n.String())
		if n.String() != tt.want || why != nil || again.String() != tt.want {
			t.Errorf("%s is written %s, want %s", tt.expr, n, tt.want)
		}
	}
}

func TestText(t *testing.T) {
	for text, want := range map[string]string{
		"plain":                             `"plain"`,
		"":                                  `""`,
		"${{ matrix.node }}":                `16`, // what the expression gives
		"${{ matrix.fruits }}":              fruits,
		"v${{ matrix.node }}":               `"v16"`,
		"${{matrix.os}} ${{matrix.node}}":   `"ubuntu-latest 16"`,
		"a${{ null }}b${{ true }}":          `"abtrue"`,
		"${{ '}}' }}!":                      `"}}!"`,
		"${{ format('{{0}}', 1) }}":         `"{0}"`,
		"$ {{ x }}":                         `"$ {{ x }}"`,
		"${{ matrix.os":                     "expression-malformed",
		"${{ }}":                            "expression-malformed",
		"a ${{ matrix.fruits }}":            "cast-unclear",
		"a ${{ vars.A }} ${{ github.sha }}": "value-unknown",
	} {
		if got := expressions(t).text(text).is(); got != want {
			t.Errorf("%q is %s, want %s", text, got, want)
		}
	}
}

// TestExpressionsCost: an expression whose texts double at each level ends.
func TestExpressionsCost(t *testing.T) {
	bomb := "'aaaaaaaaaa'"
	for range 48 {
		bomb = "format('{0}{0}', " + bomb + ")"
	}
	if got := eval(t, bomb); got != "too-much" {
		t.Errorf("a text that doubles is %.80s", got)
	}
	e := expressions(t)
	e.contexts["matrix"] = Map(Field{"a", Text(strings.Repeat("a", maxText))})
	if got := e.text(strings.Repeat("${{ contains(matrix.a, matrix.a) }}", 500)).is(); got != "too-much" {
		t.Errorf("many long searches are %.80s", got)
	}
	if got := e.text("${{ join(fromJSON('[1,2]'), matrix.a) }}${{ matrix.a }}").is(); got != "too-much" {
		t.Errorf("a long text is %.80s", got)
	}
}

// TestAvailability holds what may be used where against the page's table, as it has it.
func TestAvailability(t *testing.T) {
	const page = "| `run-name` | `github, inputs, vars` | None |" + `
| ` + "`concurrency` | `github, inputs, vars` | None |" + `
| ` + "`jobs.<job_id>.concurrency` | `github, needs, strategy, matrix, inputs, vars` | None |" + `
| ` + "`jobs.<job_id>.continue-on-error` | `github, needs, strategy, vars, matrix, inputs` | None |" + `
| ` + "`jobs.<job_id>.environment` | `github, needs, strategy, matrix, vars, inputs` | None |" + `
| ` + "`jobs.<job_id>.environment.url` | `github, needs, strategy, matrix, job, runner, env, vars, steps, inputs` | None |" + `
| ` + "`jobs.<job_id>.if` | `github, needs, vars, inputs` | `always, cancelled, success, failure` |" + `
| ` + "`jobs.<job_id>.name` | `github, needs, strategy, matrix, vars, inputs` | None |" + `
| ` + "`jobs.<job_id>.runs-on` | `github, needs, strategy, matrix, vars, inputs` | None |" + `
| ` + "`jobs.<job_id>.secrets.<secret_id>` | `github, needs, strategy, matrix, secrets, inputs, vars` | None |" + `
| ` + "`jobs.<job_id>.strategy` | `github, needs, vars, inputs` | None |" + `
| ` + "`jobs.<job_id>.timeout-minutes` | `github, needs, strategy, matrix, vars, inputs` | None |" + `
| ` + "`jobs.<job_id>.with.<input_id>` | `github, needs, strategy, matrix, inputs, vars` | None |" + `
| ` + "`on.workflow_call.inputs.<inputs_id>.default` | `github, inputs, vars` | None |" + `
| ` + "`on.workflow_call.outputs.<output_id>.value` | `github, jobs, vars, inputs` | None |"
	rows := strings.Split(page, "\n")
	if len(rows) != len(places()) {
		t.Fatalf("%d rows, and %d places", len(rows), len(places()))
	}
	for i, p := range places() {
		cells := strings.Split(strings.Trim(rows[i], "| "), " | ")
		var functions []string
		if cells[2] != "None" {
			functions = strings.Split(strings.Trim(cells[2], "`"), ", ")
		}
		same := func(a, b []string) bool {
			return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
		}
		if cells[0] != "`"+p.key+"`" || !same(strings.Split(strings.Trim(cells[1], "`"), ", "), p.contexts) || !same(functions, p.functions) {
			t.Errorf("%+v, and the page has %s", p, rows[i])
		}
	}
}

func TestReasons(t *testing.T) {
	if DoubleQuotes.Whose() != workflowfile.GitHub || JobOutput.Whose() != workflowfile.Twin {
		t.Error("whose a refusal is")
	}
	if got := (Refusal{MatrixEmpty, "jobs.a", "it makes no job"}).String(); got != "jobs.a: matrix-empty: it makes no job" {
		t.Error(got)
	}
	if got := (Refusal{Reason: MatrixEmpty, Detail: "it makes no job"}).String(); got != "matrix-empty: it makes no job" {
		t.Error(got)
	}
}
