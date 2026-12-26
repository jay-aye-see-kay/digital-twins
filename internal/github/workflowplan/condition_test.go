package workflowplan

import (
	"strconv"
	"strings"
	"testing"
)

// after is a workflow whose job `job` has the `if` and needs `needs`, after a build, a
// test of it, and a deploy that is skipped but in a release.
func after(needs, cond string) string {
	if cond != "" {
		cond = ", if: " + quote(cond)
	}
	if needs != "" {
		cond = ", needs: [" + needs + "]" + cond
	}
	return jobs("build:", "test: needs: build", "lint:", "deploy: needs: test, if: github.event_name == 'release'", "job: name: j"+cond)
}

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// conditionOf is the word or the expression a plan has for a job's `if`.
func conditionOf(t *testing.T, needs, cond string, c Context) string {
	t.Helper()
	p, refusals := Of(mustRead(t, after(needs, cond)), c)
	if len(refusals) > 0 {
		return strings.Join(reasons(refusals), " ")
	}
	last := p.Jobs[len(p.Jobs)-1].Condition
	if last.If != "" {
		return last.If
	}
	return string(last.When)
}

//nolint:funlen // a table
func TestConditions(t *testing.T) {
	for _, tt := range []struct{ needs, cond, onPush, onPull string }{
		// Known when the run is requested.
		{"", "", "success", "success"},
		{"build", "", "success", "success"},
		{"build, test", "", "success", "success"},
		{"", "true", "success", "success"},
		{"", "false", "never", "never"},
		{"", "github.event_name == 'pull_request'", "never", "success"},
		{"", "${{ github.event_name == 'push' }}", "success", "never"},
		{"", "github.ref == 'refs/heads/main'", "success", "never"},
		{"", "${{ ! startsWith(github.ref, 'refs/tags/') }}", "success", "success"},
		{"", "github.repository == 'octo-org/octo-repo-prod'", "never", "never"},
		{"", "github.event_name != 'pull_request' || github.event.pull_request.head.repo.full_name != github.repository", "success", "never"},
		{"", "github.event.pull_request.user.login != 'octobot' && github.event.pull_request.user.login != 'dependabot[bot]'", "success", "success"},
		{"", "!github.event.pull_request.draft", "success", "success"},
		{"", "contains(github.event.pull_request.labels.*.name, 'bug')", "never", "success"},
		{"", "!contains(github.event.head_commit.message, '[skip-docs]')", "never", "success"},
		{"", "github.event.pull_request", "never", "success"},
		{"", "inputs.dry_run", "never", "never"},
		{"", "github.event_name == 'push' || vars.PULLS == 'true'", "success", "jobs.job.if value-unknown"},
		{"build", "github.event_name == 'push'", "success", "never"},
		{"build", "${{ true }}", "success", "success"},

		// The status functions of a job that needs none.
		{"", "always()", "always", "always"},
		{"", "failure()", "never", "never"},
		{"", "cancelled()", "never", "never"},
		{"", "!cancelled()", "not_cancelled", "not_cancelled"},
		{"", "success()", "success", "success"},
		{"", "success() || failure()", "success", "success"},
		{"", "always() && github.event_name == 'push'", "always", "never"},
		{"", "failure() && vars.X", "never", "never"},
		{"", "github.event_name == 'push' || cancelled()", "always", "never"},

		// Of one that does, where a plan has a word for it.
		{"build", "always()", "always", "always"},
		{"build", "${{ failure() }}", "failure", "failure"},
		{"build", "!cancelled()", "not_cancelled", "not_cancelled"},
		{"build", "always() && !cancelled()", "not_cancelled", "not_cancelled"},
		{"build", "always() && github.event_name == 'pull_request'", "never", "always"},
		{"build", "failure() && github.ref == 'refs/heads/main'", "failure", "never"},
		{"build", "Always()", "always", "always"},
		{"build", "success() && needs.build.result == 'success'", "success", "success"},
		{"build", "needs.build.result == 'success'", "success", "success"},
		{"build, lint", "!contains(needs.*.result, 'failure')", "success", "success"},
		{"build", "needs.build.result == 'failure'", "never", "never"}, // as success() is asked too
		{"build", "contains(needs.*.result, 'failure') || failure()", "failure", "failure"},
		{"build", "always() && (failure() || !failure())", "always", "always"},
		{"build", "success() && failure()", "never", "never"},
		{"test", "needs.build.result == 'success'", "never", "never"}, // it isn't a direct need

		// What only an expression says.
		{"build", "cancelled()", "cancelled()", "cancelled()"},
		{"build", "!failure()", "!failure()", "!failure()"},
		{"build", "success() || failure()", "success() || failure()", "success() || failure()"},
		{"build", "!failure() && !cancelled()", "!failure() && !cancelled()", "!failure() && !cancelled()"},
		{"build", "${{ always() && needs.build.result == 'success' && github.actor == 'alice' }}", "always() && needs.build.result == 'success'", "always() && needs.build.result == 'success'"},
		{"build, test", "always() && contains(needs.*.result, 'failure')", "always() && contains(needs.*.result, 'failure')", "always() && contains(needs.*.result, 'failure')"},
		{"build", "!cancelled() && needs.build.result != 'failure'", "!cancelled() && needs.build.result != 'failure'", "!cancelled() && needs.build.result != 'failure'"},
		{"build, lint", "always() && (needs.build.result == 'success' || needs.build.result == 'skipped')", "always() && (needs.build.result == 'success' || needs.build.result == 'skipped')", "always() && (needs.build.result == 'success' || needs.build.result == 'skipped')"},
		{"build", "always() && contains(fromJSON('[\"success\", \"skipped\"]'), needs.build.result)", `always() && contains(fromJSON('["success","skipped"]'), needs.build.result)`, `always() && contains(fromJSON('["success","skipped"]'), needs.build.result)`},
		{"build", "always() && join(needs.*.result, ',') != 'success'", "always() && join(needs.*.result, ',') != 'success'", "always() && join(needs.*.result, ',') != 'success'"},

		// Outputs: a runner tells them.
		{"build", "needs.build.outputs.changed == 'true'", "success() && needs.build.outputs.changed == 'true'", "success() && needs.build.outputs.changed == 'true'"},
		{"build", "github.event_name == 'push' || needs.build.outputs.changed == 'true'", "success", "success() && needs.build.outputs.changed == 'true'"},
		{"build", "github.event_name == 'push' && needs.build.outputs.changed", "success() && needs.build.outputs.changed", "never"},
		{"build", "fromJSON(needs.build.outputs.changed)", "success() && fromJSON(needs.build.outputs.changed)", "success() && fromJSON(needs.build.outputs.changed)"},
		{"build", "needs.build.outputs.changed == github.ref_name", "success() && needs.build.outputs.changed == 'main'", "success() && needs.build.outputs.changed == '7/merge'"},
		{"build", "needs.build.outputs[github.event_name] == 'x'", "success() && needs.build.outputs.push == 'x'", "success() && needs.build.outputs.pull_request == 'x'"},

		// After a job that is certain to be skipped.
		{"deploy", "", "never", "never"},
		{"deploy", "github.actor == 'alice'", "never", "never"},
		{"deploy", "vars.X == 'y'", "never", "never"}, // whatever it is
		{"deploy", "always()", "always", "always"},
		{"deploy", "always() && needs.deploy.result == 'success'", "never", "never"},
		{"deploy", "always() && needs.deploy.result == 'skipped'", "always", "always"},
		{"deploy", "always() && needs.deploy.outputs.url", "never", "never"},
		{"deploy", "failure()", "failure", "failure"}, // of what the deploy needs
		{"build, deploy", "always() && contains(needs.*.result, 'failure')", "always() && contains(needs.*.result, 'failure')", "always() && contains(needs.*.result, 'failure')"},

		// What isn't known, and matters.
		{"build", "vars.X == 'y'", "jobs.job.if value-unknown", "jobs.job.if value-unknown"},
		{"build", "always() && github.workspace == 'y'", "jobs.job.if runner-only", "jobs.job.if runner-only"},
		{"build", "always() && fromJSON('x')", "jobs.job.if json-invalid", "jobs.job.if json-invalid"},
	} {
		if got := conditionOf(t, tt.needs, tt.cond, pushed(t)); got != tt.onPush {
			t.Errorf("needs %q, if %q, on a push: %s, want %s", tt.needs, tt.cond, got, tt.onPush)
		}
		if got := conditionOf(t, tt.needs, tt.cond, inPullRequest(t)); got != tt.onPull {
			t.Errorf("needs %q, if %q, on a pull request: %s, want %s", tt.needs, tt.cond, got, tt.onPull)
		}
	}
}

func TestHolds(t *testing.T) {
	passed := Facts{Needs: []Needed{{Job: "build", Result: ResultSuccess, Outputs: map[string]string{"changed": "true", "b": ""}}}}
	failed := Facts{Failed: true, Unpassed: true, Needs: []Needed{{Job: "build", Result: ResultFailure}}}
	skipped := Facts{Unpassed: true, Needs: []Needed{{Job: "build", Result: ResultSkipped}}}
	stopped := passed
	stopped.Cancelled = true
	for _, tt := range []struct {
		c    Condition
		want string // of passed, failed, skipped and stopped
	}{
		{Condition{When: WhenSuccess}, "true/false/false/false"},
		{Condition{When: WhenAlways}, "true/true/true/true"},
		{Condition{When: WhenFailure}, "false/true/false/false"},
		{Condition{When: WhenNotCancelled}, "true/true/true/false"},
		{Condition{When: WhenNever}, "false/false/false/false"},
		{Condition{If: "success() || failure()"}, "true/true/false/false"},
		{Condition{If: "!failure() && !cancelled()"}, "true/false/true/false"},
		{Condition{If: "always() && needs.build.result == 'Success'"}, "true/false/false/true"},
		{Condition{If: "needs.build.result == 'Success'"}, "true/false/false/false"}, // success() too
		{Condition{If: "${{ always() && contains(needs.*.result, 'skipped') }}"}, "false/false/true/false"},
		{Condition{If: "needs.build.outputs.changed == 'true'"}, "true/false/false/false"},
		{Condition{If: "always() && needs.build.outputs.changed == 'true'"}, "true/job-output/job-output/true"},
		{Condition{If: "always() && needs.build.outputs.b"}, "false/job-output/job-output/false"},
		{Condition{If: "always() && !needs.build.outputs.never_set"}, "true/job-output/job-output/true"},
		{Condition{If: "always() && fromJSON(needs.build.outputs.changed)"}, "true/job-output/job-output/true"},
		{Condition{If: "fromJSON(needs.build.outputs.b)"}, "json-invalid/false/false/false"},
		{Condition{If: "("}, "expression-malformed/expression-malformed/expression-malformed/expression-malformed"},
		{Condition{}, "expression-malformed/expression-malformed/expression-malformed/expression-malformed"},
	} {
		var got []string
		for _, f := range []Facts{passed, failed, skipped, stopped} {
			holds, why := tt.c.Holds(f)
			if len(why) > 0 {
				got = append(got, string(why[0].Reason))
			} else {
				got = append(got, strconv.FormatBool(holds))
			}
		}
		if strings.Join(got, "/") != tt.want {
			t.Errorf("%+v: %s, want %s", tt.c, got, tt.want)
		}
	}
}

// TestCheck is of what a plan's expression can't be, whoever wrote it.
func TestCheck(t *testing.T) {
	for _, tt := range []struct {
		c    Condition
		want string
	}{
		{Condition{When: WhenNotCancelled}, ""},
		{Condition{If: "!failure() && !cancelled()"}, ""},
		{Condition{If: "needs.Build.outputs.x == needs['lint'].result && contains(needs.*.result, 'x')"}, ""},
		{Condition{If: "needs.deploy.result == 'success'"}, "name-unknown"},
		{Condition{If: "always() || needs['deploy'].outputs.x"}, "name-unknown"},
		{Condition{If: "github.ref == 'x'"}, "context-unavailable"},
		{Condition{If: "hashFiles('x')"}, "function-unavailable"},
		{Condition{If: "always("}, "expression-malformed"},
		{Condition{If: "${{ always() }} "}, "if-mixed"},
		{Condition{}, "expression-malformed"},
	} {
		if got := strings.Join(reasons(tt.c.Check([]string{"build", "lint"})), " "); !strings.HasSuffix(got, tt.want) || tt.want == "" && got != "" {
			t.Errorf("%+v: %q, want %q", tt.c, got, tt.want)
		}
	}
}

// TestUntold: what nobody told of a job that is over matters while the condition may still
// read it, and not once that is settled.
func TestUntold(t *testing.T) {
	over := func(job, result string) Needed { return Needed{Job: job, Result: result} }
	going := Needed{Job: "lint", Outputs: map[string]string{}}
	passed := Facts{Open: true, Needs: []Needed{going, over("build", ResultSuccess)}}
	failed := Facts{Open: true, Failed: true, Unpassed: true, Needs: []Needed{going, over("build", ResultFailure)}}
	done := Facts{Needs: []Needed{over("build", ResultSuccess), {Job: "lint", Result: ResultSuccess, Outputs: map[string]string{}}}}
	stopped := done
	stopped.Cancelled = true
	for _, tt := range []struct {
		cond, want string // of passed, failed, done and stopped
	}{
		{"needs.build.outputs.x", "untold/-/untold/-"},
		{"always() && needs.build.outputs.x", "untold/untold/untold/untold"},
		{"always() && needs.lint.outputs.x", "-/-/-/-"}, // which can still be told
		{"always() && needs.build.result", "-/-/-/-"},
		{"always() && needs.build.result != 'success' && needs.build.outputs.x", "-/untold/-/-"},
		{"always() && needs.lint.result == 'failure' && needs.build.outputs.x", "untold/untold/-/-"},
		{"success() || needs.build.outputs.x", "untold/untold/untold/untold"}, // as a stop may come
		{"!cancelled() && needs.build.outputs.x", "untold/untold/untold/-"},
		{"!failure() && needs.build.outputs.x", "untold/-/untold/untold"},
		{"always() && contains(needs.*.outputs.x, 'y')", "untold/untold/untold/untold"},
		{"always() && contains(toJSON(needs), 'y')", "untold/untold/untold/untold"},
		{"always() && fromJSON(needs.lint.result)", "-/-/-/-"},
	} {
		got := make([]string, 0, 4)
		for _, f := range []Facts{passed, failed, done, stopped} {
			if why := (Condition{If: tt.cond}).Untold(f); len(why) == 0 {
				got = append(got, "-")
			} else if why[0].Reason == JobOutput && strings.Contains(why[0].Detail, "`build`") {
				got = append(got, "untold")
			}
		}
		if strings.Join(got, "/") != tt.want {
			t.Errorf("%s: %s, want %s", tt.cond, got, tt.want)
		}
	}
}

// TestWhatIsLeftIsTheSame: for each `if`, what the plan has holds when the whole expression
// does, whatever the jobs come to.
func TestWhatIsLeftIsTheSame(t *testing.T) { //nolint:gocognit // it goes through every combination
	atoms := []string{
		"success()", "failure()", "cancelled()", "always()", "needs.build.result == 'success'", "needs.deploy.result == 'skipped'",
		"contains(needs.*.result, 'failure')", "github.event_name == 'push'", "github.event.none", "needs.build.outputs.x == 'y'",
	}
	conds := make([]string, 0, 6*len(atoms)*len(atoms))
	for _, a := range atoms {
		for _, b := range atoms {
			for _, c := range []string{"success()", "github.ref == 'x'", "needs.build.result != 'cancelled'"} {
				conds = append(conds, a+" && !"+strings.Replace("("+b+")", "((", "(", 1)+" || "+c, "!("+a+" || "+b+") && "+c)
			}
		}
	}
	words := 0
	for _, needs := range []string{"build", "test, build", "build, deploy", "lint, build"} {
		p := newPlanner(pushed(t))
		p.plan(mustRead(t, after(needs, "")))
		github := p.context.github()
		for _, cond := range conds {
			own, why := condition(cond)
			if why != nil {
				t.Fatal(cond, why)
			}
			own = withStatus(own)
			list := strings.Split(needs, ", ")
			*p.spent = 0
			got, ok := p.condition("job", cond, list)
			if !ok {
				t.Fatalf("%s: %v", cond, p.refusals)
			}
			if got.When != "" {
				words++
			}
			for _, f := range p.states(list, 1000) {
				for i := range f.Needs {
					if f.Needs[i].Outputs = map[string]string{}; f.Needs[i].Job == "build" && f.Needs[i].Result == ResultSuccess {
						f.Needs[i].Outputs["x"] = "y"
					}
				}
				e := f.evaluator()
				e.contexts[ctxGitHub] = github
				want := e.eval(own, true)
				holds, why := got.Holds(f)
				if !want.known() || why != nil || holds != want.truthy() {
					t.Fatalf("%q, needing %s, is %+v: %v %v, want %s, with %+v", cond, needs, got, holds, why, want.is(), f)
				}
			}
		}
	}
	if words < 100 {
		t.Errorf("only %d of them have a word", words)
	}
}
