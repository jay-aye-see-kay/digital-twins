package steps

import (
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// samples has a document for each shape, with %s where another attribute goes, and
// a value of each attribute that isn't what a document without it has.
func samples() map[shape]struct {
	doc    string
	values map[string]string
} {
	type sample = struct {
		doc    string
		values map[string]string
	}
	anyStep := func(more map[string]string) map[string]string {
		more["key"], more["depends_on"], more["allow_dependency_failure"] = "k", "[]", "true"
		more["if"], more["branches"] = "a", "main"
		return more
	}
	block := func(more map[string]string) map[string]string {
		more["prompt"], more["submit"], more["blocked_state"] = "Sure?", "Go", "failed"
		more["fields"], more["allowed_teams"] = "[{key: a}]", "[a]"
		return anyStep(more)
	}
	return map[shape]sample{
		shapePipeline: {"{%s}", map[string]string{
			"steps": "[wait]", "agents": "{a: b}", "priority": "1", "env": "{A: b}", "image": "a", "secrets": "[A]",
			"checkout": "{skip: true}", "cache": "a", "notify": "[a]",
		}},
		shapeCommand: {"[{%s}]", anyStep(map[string]string{
			"command": "a", "label": "a", "agents": "{a: b}", "artifact_paths": "a", "timeout_in_minutes": "1",
			"soft_fail": "true", "retry": "{automatic: true}", "priority": "1", "skip": "why", "plugins": "[a#v1]", "plugin": "a#v1",
			"env": "{A: b}", "image": "a", "secrets": "[A]", "checkout": "{skip: true}", "cache": "a", "matrix": "[a]",
			"parallelism": "1", "concurrency": "1", "concurrency_group": "a", "concurrency_method": "eager",
			"cancel_on_build_failing": "true", "notify": "[a]", "signature": "{value: a}", "if_changed": "a",
		})},
		shapeWait:       {"[{%s}]", anyStep(map[string]string{"wait": "~", "continue_on_failure": "true"})},
		shapeBlock:      {"[{%s}]", block(map[string]string{"block": "a"})},
		shapeInput:      {"[{%s}]", block(map[string]string{"input": "a"})},
		shapeDependency: {"[{command: a, depends_on: [{%s}]}]", map[string]string{"step": "a", "allow_failure": "false"}},
		shapeSoftFail:   {"[{command: a, soft_fail: [{%s}]}]", map[string]string{"exit_status": "1"}},
		shapeRetry:      {"[{command: a, retry: {%s}}]", map[string]string{"automatic": "true", "manual": "false"}},
		shapeAutomatic: {"[{command: a, retry: {automatic: [{%s}]}}]", map[string]string{
			"exit_status": "1", "signal": "kill", "signal_reason": "none", "limit": "0",
		}},
		shapeManual: {"[{command: a, retry: {manual: {%s}}}]", map[string]string{
			"allowed": "false", "permit_on_passed": "true", "reason": "a",
		}},
		shapeText: {"[{block: a, fields: [{%s}]}]", map[string]string{
			"text": "a", "key": "a", "hint": "a", "required": "false", "default": "a", "format": "a",
		}},
		shapeSelect: {"[{block: a, fields: [{%s}]}]", map[string]string{
			"select": "a", "key": "a", "hint": "a", "required": "false", "default": "a", "multiple": "true",
			"options": "[{label: a, value: a}]",
		}},
		shapeOption: {"[{block: a, fields: [{select: a, key: a, options: [{%s}]}]}]", map[string]string{"label": "a", "value": "a"}},
	}
}

// needs are the attributes without which a shape isn't read.
func needs(s shape) []string {
	switch s {
	case shapePipeline:
		return []string{"steps"}
	case shapeCommand:
		return []string{"command"}
	case shapeWait:
		return []string{"wait"}
	case shapeBlock:
		return []string{"block"}
	case shapeInput:
		return []string{"input"}
	case shapeDependency:
		return []string{"step"}
	case shapeSoftFail:
		return []string{"exit_status"}
	case shapeText:
		return []string{"key"}
	case shapeSelect:
		return []string{"key", "select", "options"}
	case shapeOption:
		return []string{"label", "value"}
	case shapeRetry, shapeAutomatic, shapeManual:
	}
	return nil
}

// TestEveryAttribute gives each attribute of the list a value. One that is read
// changes the pipeline, one that is kept is in Kept as written, and any other is
// refused as the list says: none is passed over.
func TestEveryAttribute(t *testing.T) {
	for _, s := range shapes() {
		for _, a := range attributes(s) {
			t.Run(string(s)+" "+a.name, func(t *testing.T) {
				v, ok := samples()[s].values[a.name]
				if !ok {
					t.Fatal("no sample")
				}
				skip := a.name
				if a.name == "plugins" || a.name == "plugin" {
					skip = "command" // they say what the step is as well
				}
				with := sampleOf(s, skip, a.name+": "+v)
				for _, alias := range a.aliases {
					if got, want := mustRead(t, sampleOf(s, skip, alias+": "+v)), mustRead(t, with); !reflect.DeepEqual(got, want) {
						t.Errorf("its alias %s reads as %+v and it as %+v", alias, got, want)
					}
				}
				checkUse(t, s, a, v, with)
			})
		}
	}
}

// sampleOf is a document with a shape's needs, but for one, and more.
func sampleOf(s shape, skip string, more ...string) string {
	sample := samples()[s]
	var in []string
	for _, name := range needs(s) {
		if name != skip {
			in = append(in, name+": "+sample.values[name])
		}
	}
	return fmt.Sprintf(sample.doc, strings.Join(append(in, more...), ", "))
}

func checkUse(t *testing.T, s shape, a attribute, v, with string) {
	t.Helper()
	switch a.use {
	case useRead:
		p := mustRead(t, with)
		if without, refusals := Read([]byte(sampleOf(s, a.name))); len(refusals) == 0 && reflect.DeepEqual(p, without) {
			t.Error("it changes nothing")
		}
	case useKept:
		p := mustRead(t, with)
		kept := p.Kept
		if s != shapePipeline {
			kept = p.Steps[0].Kept
		}
		if len(kept) != 1 || kept[0].Name != a.name || valueOf(t, string(kept[0].Value)) != valueOf(t, v) {
			t.Errorf("it is kept as %v", kept)
		}
	case useWaits, useAgent:
		want := AttributeWaits
		if a.use == useAgent {
			want = AgentApplied
		}
		_, refusals := Read([]byte(with))
		if len(refusals) != 1 || refusals[0].Reason != want || !strings.Contains(refusals[0].Detail, "`"+a.name+"`") {
			t.Errorf("refused as %v", refusals)
		}
	}
}

func valueOf(t *testing.T, text string) string {
	t.Helper()
	r := &reader{}
	v, ok := r.parse([]byte(text))
	if !ok || len(r.refusals) > 0 {
		t.Fatal(r.refusals)
	}
	return string(v.json())
}

// TestDocsList holds the two tables of docs/buildkite.md against the code, so that
// nothing is kept or refused that they don't show.
func TestDocsList(t *testing.T) {
	text, err := os.ReadFile("../../../docs/buildkite.md")
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]bool{}
	for line := range strings.Lines(string(text)) {
		rows[regexp.MustCompile(`\s+`).ReplaceAllString(strings.TrimSpace(line), " ")] = true
	}
	for _, s := range shapes() {
		cell := func(uses ...use) string {
			var names []string
			for _, a := range attributes(s) {
				if !slices.Contains(uses, a.use) {
					continue
				}
				name := "`" + a.name + "`"
				if len(a.aliases) > 0 {
					name += " (`" + strings.Join(a.aliases, "`, `") + "`)"
				}
				names = append(names, name)
			}
			if names == nil {
				return ""
			}
			return strings.Join(names, ", ") + " "
		}
		row := fmt.Sprintf("| %s | %s| %s| %s|", strings.ToUpper(string(s)[:1])+string(s)[1:], cell(useRead), cell(useKept), cell(useWaits, useAgent))
		if !rows[row] {
			t.Errorf("docs/buildkite.md has no row\n%s", row)
		}
	}
	for _, reason := range Reasons() {
		start := fmt.Sprintf("| `%s` | %s | ", reason, reason.Whose())
		found := false
		for row := range rows {
			found = found || strings.HasPrefix(row, start)
		}
		if !found {
			t.Errorf("docs/buildkite.md has no row that starts %s", start)
		}
	}
}
