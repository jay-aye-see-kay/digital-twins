package workflowfile

import (
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// samples has a workflow for each shape, with %s where an attribute goes, and a value of
// each attribute that isn't what a workflow without it has.
func samples() map[shape]struct {
	doc    string
	values map[string]string
} {
	type sample = struct {
		doc    string
		values map[string]string
	}
	job := func(more map[string]string) map[string]string {
		more["name"], more["needs"], more["if"], more["cache-mode"] = "n", "[b]", "always()", "read"
		more["strategy"], more["permissions"], more["concurrency"] = "{fail-fast: false}", "read-all", "g"
		return more
	}
	const b = "b: {runs-on: x, " + steps + "}"
	return map[shape]sample{
		shapeWorkflow: {"{on: push, jobs: {" + b + "}, %s}", map[string]string{
			"name": "n", "run-name": "r", "on": "fork", "permissions": "read-all", "concurrency": "g", "jobs": "{a: {runs-on: y, " + steps + "}}",
			"env": "{A: b}", "defaults": "{run: {shell: sh}}", "cache-mode": "read",
		}},
		shapeJob: {"{on: push, jobs: {" + b + ", a: {runs-on: x, " + steps + ", %s}}}", job(map[string]string{
			"runs-on": "y", "continue-on-error": "true", "timeout-minutes": "5", "environment": "e", "steps": "[{uses: a@b}]", "env": "{A: b}",
			"defaults": "{run: {shell: sh}}", "container": "node:18", "services": "{redis: {image: redis}}", "outputs": "{a: b}", "snapshot": "s",
		})},
		shapeCall: {"{on: push, jobs: {" + b + ", a: {uses: ./.github/workflows/c.yml, %s}}}", job(map[string]string{
			"uses": "./.github/workflows/d.yml", "with": "{a: 1}", "secrets": "inherit",
		})},
		shapeStep: {"{on: push, jobs: {a: {runs-on: x, steps: [{%s}]}}}", map[string]string{
			"id": "a, run: b", "name": "n, run: b", "if": "always(), run: b", "uses": "a@b", "run": "b", "with": "{a: b}, uses: a@b", "env": "{A: b}, run: b",
			"shell": "sh, run: b", "working-directory": "a, run: b", "continue-on-error": "true, run: b", "timeout-minutes": "5, run: b",
			"background": "true, run: b", "wait": "a", "wait-all": "~", "cancel": "a", "parallel": "[{run: b}]",
		}},
		shapeStrategy: {"{on: push, jobs: {a: {runs-on: x, " + steps + ", strategy: {%s}}}}", map[string]string{
			"matrix": "{a: [1]}", "fail-fast": "false", "max-parallel": "2",
		}},
		shapeRunsOn:      {"{on: push, jobs: {a: {" + steps + ", runs-on: {%s}}}}", map[string]string{"group": "g", "labels": "[x, y]"}},
		shapeConcurrency: {"{on: push, concurrency: {group: g, %s}, jobs: {" + b + "}}", map[string]string{"group": "h", "cancel-in-progress": "true", "queue": "max"}},
		shapeEnvironment: {"{on: push, jobs: {a: {runs-on: x, " + steps + ", environment: {name: e, %s}}}}", map[string]string{
			"name": "f", "url": "https://acme.test", "deployment": "false",
		}},
		shapeSchedule: {"{on: {schedule: [{cron: '0 1 * * *', %s}]}, jobs: {" + b + "}}", map[string]string{"cron": "'0 2 * * *'", "timezone": "Europe/Vienna"}},
		shapeInput: {"{on: {workflow_dispatch: {inputs: {a: {%s}}}}, jobs: {" + b + "}}", map[string]string{
			"type": "number", "description": "d", "required": "true", "default": "b", "options": "[b], type: choice",
		}},
		shapeSecret: {"{on: {workflow_call: {secrets: {a: {%s}}}}, jobs: {" + b + "}}", map[string]string{"description": "d", "required": "true"}},
		shapeOutput: {"{on: {workflow_call: {outputs: {a: {value: v, %s}}}}, jobs: {" + b + "}}", map[string]string{"description": "d", "value": "w"}},
	}
}

// with is a shape's sample with an attribute in it, once.
func with(s shape, name, v string) string {
	doc := samples()[s].doc
	if s != shapeWorkflow && s != shapeJob { // drop the sample's own, in the same map
		before, after, _ := strings.Cut(doc, "%s")
		start := strings.LastIndexByte(before, '{')
		own := regexp.MustCompile(`([{ ])`+regexp.QuoteMeta(name)+`: [^,{\[]+, `).ReplaceAllString(before[max(start, 0):], "$1")
		doc = before[:max(start, 0)] + own + "%s" + after
	}
	switch {
	case s == shapeWorkflow && name == "on":
		doc = strings.Replace(doc, "on: push, ", "", 1)
	case s == shapeWorkflow && name == "jobs":
		doc = "{on: push, %s}"
	case s == shapeJob && name == "runs-on":
		doc = strings.Replace(doc, "a: {runs-on: x, ", "a: {", 1)
	case s == shapeJob && name == "steps":
		doc = strings.Replace(doc, "a: {runs-on: x, "+steps, "a: {runs-on: x", 1)
	}
	return strings.Replace(doc, "%s", name+": "+v, 1)
}

// TestEveryAttribute gives each attribute of the list a value. One that is read changes
// the workflow, and one that is kept is named in Kept, but for a step's: none is passed
// over.
func TestEveryAttribute(t *testing.T) {
	for _, s := range shapes() {
		without := strings.Replace(strings.Replace(samples()[s].doc, ", %s", "", 1), "%s", "", 1)
		was, _ := Read([]byte(without))
		for _, a := range attributes(s) {
			t.Run(string(s)+" "+a.name, func(t *testing.T) {
				v, ok := samples()[s].values[a.name]
				if !ok {
					t.Fatal("no sample")
				}
				text := with(s, a.name, v)
				w := mustRead(t, text)
				if s == shapeStep {
					return
				}
				kept := slices.Clone(w.Kept)
				for _, j := range w.Jobs {
					if j.ID == "a" {
						kept = append(kept, j.Kept...)
					}
				}
				if got := slices.Contains(kept, a.name); got != (a.use == useKept) {
					t.Errorf("kept %v, of\n%s", kept, text)
				}
				if a.use == useRead && reflect.DeepEqual(w, was) {
					t.Errorf("it doesn't show, in\n%s", text)
				}
			})
		}
	}
}

// TestDocsList holds the two tables of docs/actions.md against the code, so that nothing
// is kept or refused that they don't show.
func TestDocsList(t *testing.T) {
	text, err := os.ReadFile("../../../docs/actions.md")
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]bool{}
	for line := range strings.Lines(string(text)) {
		rows[regexp.MustCompile(`\s+`).ReplaceAllString(strings.TrimSpace(line), " ")] = true
	}
	for _, s := range shapes() {
		cell := func(u use) string {
			var names []string
			for _, a := range attributes(s) {
				if a.use == u {
					names = append(names, "`"+a.name+"`")
				}
			}
			if names == nil {
				return ""
			}
			return strings.Join(names, ", ") + " "
		}
		row := fmt.Sprintf("| %s | %s| %s|", strings.ToUpper(string(s)[:1])+string(s)[1:], cell(useRead), cell(useKept))
		if !rows[row] {
			t.Errorf("docs/actions.md has no row\n%s", row)
		}
	}
	for _, reason := range Reasons() {
		found := false
		for row := range rows {
			cells := strings.SplitN(row, " | ", 3)
			found = found || len(cells) == 3 && strings.Contains(cells[0], "`"+string(reason)+"`") && cells[1] == string(reason.Whose())
		}
		if !found {
			t.Errorf("docs/actions.md has no row of %s, %s's", reason, reason.Whose())
		}
	}
	if n := len(events()); !strings.Contains(string(text), fmt.Sprintf("`on` takes the %d events", n)) {
		t.Errorf("docs/actions.md doesn't say that there are %d events", n)
	}
}
