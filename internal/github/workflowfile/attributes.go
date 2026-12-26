package workflowfile

import "slices"

// use is what becomes of an attribute. Each is on the list the docs show
// (docs/actions.md#what-becomes-of-each-attribute), which a test compares.
type use string

const (
	useRead use = "read"
	useKept use = "kept" // only a runner reads it: named in Kept, and not looked into
)

type attribute struct {
	name string
	use  use
}

// shape names a map with attributes: the file, a job, or a map inside one.
type shape string

const (
	shapeWorkflow    shape = "the top level"
	shapeJob         shape = "a job"
	shapeCall        shape = "a job that calls a workflow"
	shapeStep        shape = "a step"
	shapeStrategy    shape = "`strategy`"
	shapeRunsOn      shape = "`runs-on`"
	shapeConcurrency shape = "`concurrency`"
	shapeEnvironment shape = "`environment`"
	shapeSchedule    shape = "`on.schedule`"
	shapeInput       shape = "an input"
	shapeSecret      shape = "a secret of `workflow_call`"
	shapeOutput      shape = "an output of `workflow_call`"
)

func shapes() []shape {
	return []shape{
		shapeWorkflow, shapeJob, shapeCall, shapeStep, shapeStrategy, shapeRunsOn, shapeConcurrency,
		shapeEnvironment, shapeSchedule, shapeInput, shapeSecret, shapeOutput,
	}
}

// Attributes that more than one place names.
const (
	keyJobs        = "jobs"
	keyName        = "name"
	keyDescription = "description"
	keyRequired    = "required"
	keyConcurrency = "concurrency"
	keyPermissions = "permissions"
	keyTimeout     = "timeout-minutes"
	keySteps       = "steps"
	keyIf          = "if"
	keyWait        = "wait"
	keyWaitAll     = "wait-all"
	keyCancel      = "cancel"
	keyParallel    = "parallel"
)

// attributes are all those the pages have for a shape.
func attributes(s shape) []attribute {
	switch s {
	case shapeWorkflow:
		return slices.Concat(
			as(useRead, keyName, "run-name", "on", keyPermissions, keyConcurrency, keyJobs),
			as(useKept, "env", "defaults", "cache-mode"),
		)
	case shapeJob:
		return slices.Concat(
			as(useRead, keyName, "needs", keyIf, "runs-on", "strategy", "continue-on-error", keyTimeout, keyPermissions,
				keyConcurrency, "environment"),
			as(useKept, keySteps, "env", "defaults", "container", "services", "outputs", "snapshot", "cache-mode"),
		)
	case shapeCall:
		return slices.Concat(
			as(useRead, keyName, "needs", keyIf, "uses", "with", "secrets", "strategy", keyPermissions, keyConcurrency),
			as(useKept, "cache-mode"),
		)
	case shapeStep:
		return as(useKept, "id", keyName, keyIf, "uses", "run", "with", "env", "shell", "working-directory",
			"continue-on-error", keyTimeout, "background", keyWait, keyWaitAll, keyCancel, keyParallel)
	case shapeStrategy:
		return as(useRead, "matrix", "fail-fast", "max-parallel")
	case shapeRunsOn:
		return as(useRead, "group", "labels")
	case shapeConcurrency:
		return as(useRead, "group", "cancel-in-progress", "queue")
	case shapeEnvironment:
		return as(useRead, keyName, "url", "deployment")
	case shapeSchedule:
		return as(useRead, "cron", "timezone")
	case shapeInput:
		return as(useRead, "type", keyDescription, keyRequired, "default", "options")
	case shapeSecret:
		return as(useRead, keyDescription, keyRequired)
	case shapeOutput:
		return as(useRead, keyDescription, "value")
	}
	return nil
}

func as(u use, names ...string) []attribute {
	list := make([]attribute, len(names))
	for i, name := range names {
		list[i] = attribute{name: name, use: u}
	}
	return list
}

// An event's filters, and what else it takes.
const (
	onTypes          = "types"
	onBranches       = "branches"
	onBranchesIgnore = "branches-ignore"
	onTags           = "tags"
	onTagsIgnore     = "tags-ignore"
	onPaths          = "paths"
	onPathsIgnore    = "paths-ignore"
	onWorkflows      = "workflows"
	onInputs         = "inputs"
	onSecrets        = "secrets"
	onOutputs        = "outputs"
	onNames          = "names"
	onVersions       = "versions"
)

const (
	eventDispatch     = "workflow_dispatch"
	eventCall         = "workflow_call"
	eventRepoDispatch = "repository_dispatch"
	eventSchedule     = "schedule"
	eventPull         = "pull_request"
	eventPullTarget   = "pull_request_target"
)

// event is one that starts workflows, as the page on them has it.
type event struct {
	name  string
	takes []string // what may be said of it: nothing for most
	types []string // of activity, that `types` may name; any for a repository_dispatch
}

// Types of activity that many events have.
const (
	created = "created"
	edited  = "edited"
	deleted = "deleted"
)

func events() []event {
	branches := []string{onBranches, onBranchesIgnore}
	paths := []string{onPaths, onPathsIgnore}
	typed := func(name string, types ...string) event {
		return event{name: name, takes: []string{onTypes}, types: types}
	}
	pull := func(name string) event {
		return event{name: name, takes: slices.Concat([]string{onTypes}, branches, paths), types: []string{
			"assigned", "unassigned", "labeled", "unlabeled", "opened", edited, "closed", "reopened", "synchronize",
			"converted_to_draft", "locked", "unlocked", "enqueued", "dequeued", "milestoned", "demilestoned",
			"ready_for_review", "review_requested", "review_request_removed", "auto_merge_enabled", "auto_merge_disabled",
		}}
	}
	return []event{
		typed("branch_protection_rule", created, edited, deleted),
		typed("check_run", created, "rerequested", "completed", "requested_action"),
		typed("check_suite", "completed"),
		{name: "create"},
		{name: "delete"},
		{name: "deployment"},
		{name: "deployment_status"},
		typed("discussion", created, edited, deleted, "transferred", "pinned", "unpinned", "labeled", "unlabeled",
			"locked", "unlocked", "category_changed", "answered", "unanswered"),
		typed("discussion_comment", created, edited, deleted),
		{name: "fork"},
		{name: "gollum"},
		{name: "image_version", takes: []string{onNames, onVersions}},
		typed("issue_comment", created, edited, deleted),
		typed("issues", "opened", edited, deleted, "transferred", "pinned", "unpinned", "closed", "reopened", "assigned",
			"unassigned", "labeled", "unlabeled", "locked", "unlocked", "milestoned", "demilestoned", "typed", "untyped",
			"field_added", "field_removed", "status_changed"),
		typed("label", created, edited, deleted),
		{name: "merge_group", takes: slices.Concat([]string{onTypes}, branches), types: []string{"checks_requested"}},
		typed("milestone", created, "closed", "opened", edited, deleted),
		{name: "page_build"},
		{name: "public"},
		pull(eventPull),
		typed("pull_request_review", "submitted", edited, "dismissed"),
		typed("pull_request_review_comment", created, edited, deleted),
		pull(eventPullTarget),
		{name: "push", takes: slices.Concat(branches, []string{onTags, onTagsIgnore}, paths)},
		typed("registry_package", "published", "updated"),
		typed("release", "published", "unpublished", created, edited, deleted, "prereleased", "released"),
		typed(eventRepoDispatch),
		{name: eventSchedule}, // a list, of shapeSchedule
		{name: "status"},
		typed("watch", "started"),
		{name: eventCall, takes: []string{onInputs, onOutputs, onSecrets}},
		{name: eventDispatch, takes: []string{onInputs}},
		{name: "workflow_run", takes: slices.Concat([]string{onTypes, onWorkflows}, branches), types: []string{"completed", "requested", "in_progress"}},
	}
}

// scopes are the permissions of a job's token, each with the access it may have.
func scopes() map[string][]string {
	const read, write, none = "read", "write", "none"
	out := map[string][]string{
		"copilot-requests":     {write, none},
		"id-token":             {write, none},
		"vulnerability-alerts": {read, none},
	}
	for _, name := range []string{
		"actions", "artifact-metadata", "attestations", "checks", "code-quality", "contents", "deployments", "discussions",
		"issues", "packages", "pages", "pull-requests", "security-events", "statuses",
	} {
		out[name] = []string{read, write, none}
	}
	return out
}
