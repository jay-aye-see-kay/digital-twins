package scope

import "strings"

func commitPath(s string) string {
	return repoPath("object(oid: $sha) { ... on Commit { " + s + " } }")
}
func pullPath(s string) string { return repoPath("pullRequest(number: $num) { " + s + " }") }
func refPath(s string) string  { return repoPath("ref(qualifiedName: $ref) { " + s + " }") }

func childPath(parent pathFn, field string) pathFn {
	return func(s string) string { return parent(field + " { " + s + " }") }
}

// checkPathFor starts at one commit, its pull request, or the base branch.
// Walk several suites and runs: the run with an annotation or a step need
// not be first. The paths don't decide scope; FieldQueries only emits types
// from the milestone's in-scope coordinates.
func checkPathFor(typ string) pathFn {
	rollup := childPath(commitPath, "statusCheckRollup")
	contexts := childPath(rollup, "contexts(first: 10)")
	suites := childPath(commitPath, "checkSuites(first: 3)")
	suite := childPath(suites, "nodes")
	runs := childPath(suite, "checkRuns(first: 10)")
	run := childPath(runs, "nodes")
	annotations := childPath(run, "annotations(first: 2)")
	annotation := childPath(annotations, "nodes")
	span := childPath(annotation, "location")
	steps := childPath(run, "steps(first: 5)")
	status := childPath(commitPath, "status")
	workflowRun := childPath(suite, "workflowRun")
	workflow := childPath(workflowRun, "workflow")
	rule := childPath(refPath, "branchProtectionRule")
	connections := map[string]pathFn{
		"BranchProtectionRule":     childPath(repoPath, "branchProtectionRules(first: 5)"),
		"CheckAnnotation":          annotations,
		"CheckRun":                 runs,
		"CheckStep":                steps,
		"CheckSuite":               suites,
		"StatusCheckRollupContext": contexts,
	}
	if base, ok := strings.CutSuffix(typ, "Connection"); ok {
		return connections[base]
	}
	if base, ok := strings.CutSuffix(typ, "Edge"); ok {
		if p := connections[base]; p != nil {
			return childPath(p, "edges")
		}
	}
	return map[string]pathFn{
		"BranchProtectionRule":           rule,
		"CheckAnnotation":                annotation,
		"CheckAnnotationPosition":        childPath(span, "start"),
		"CheckAnnotationSpan":            span,
		"CheckRun":                       run,
		"CheckRunStateCount":             childPath(contexts, "checkRunCountsByState"),
		"CheckStep":                      childPath(steps, "nodes"),
		"CheckSuite":                     suite,
		"Commit":                         commitPath,
		"PullRequest":                    pullPath,
		"Ref":                            refPath,
		repositoryType:                   repoPath,
		"RequiredStatusCheckDescription": childPath(rule, "requiredStatusChecks"),
		"Status":                         status,
		"StatusCheckRollup":              rollup,
		"StatusContext":                  childPath(status, "contexts"),
		"StatusContextStateCount":        childPath(contexts, "statusContextCountsByState"),
		"Workflow":                       workflow,
		"WorkflowRun":                    workflowRun,
	}[typ]
}
