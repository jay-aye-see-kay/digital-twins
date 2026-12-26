package steps

import "slices"

// use is what becomes of an attribute. Each is on the list the docs show
// (docs/buildkite.md#what-becomes-of-each-attribute), which a test compares.
type use string

const (
	useRead  use = "read"
	useKept  use = "kept"
	useWaits use = "waits"
	useAgent use = "agent" // applied by the agent, so refused by Buildkite
)

// attribute is a key that a page documents.
type attribute struct {
	name    string
	aliases []string
	use     use
}

// shape names a map with attributes: the document, a step, or a map inside one.
type shape string

const (
	shapePipeline   shape = "the top level"
	shapeCommand    shape = "a command step"
	shapeWait       shape = "a wait step"
	shapeBlock      shape = "a block step"
	shapeInput      shape = "an input step"
	shapeDependency shape = "`depends_on`"
	shapeSoftFail   shape = "`soft_fail`"
	shapeRetry      shape = "`retry`"
	shapeAutomatic  shape = "`retry.automatic`"
	shapeManual     shape = "`retry.manual`"
	shapeText       shape = "a `text` field"
	shapeSelect     shape = "a `select` field"
	shapeOption     shape = "an option"
)

func shapes() []shape {
	return []shape{
		shapePipeline, shapeCommand, shapeWait, shapeBlock, shapeInput, shapeDependency, shapeSoftFail,
		shapeRetry, shapeAutomatic, shapeManual, shapeText, shapeSelect, shapeOption,
	}
}

// attributes are all those the pages have for a shape.
func attributes(s shape) []attribute {
	switch s {
	case shapePipeline:
		return slices.Concat(
			as(useRead, "steps", "agents", "priority"),
			as(useKept, "env", "image", "secrets", "checkout", "cache"),
			as(useWaits, "notify"),
		)
	case shapeCommand:
		return slices.Concat(
			anyStep(),
			[]attribute{
				{name: string(KindCommand), aliases: []string{"commands"}, use: useRead},
				{name: "label", aliases: []string{"name"}, use: useRead},
				{name: "agents", aliases: []string{"agent_query_rules"}, use: useRead},
				{name: "artifact_paths", aliases: []string{"artifacts"}, use: useRead},
				{name: "timeout_in_minutes", aliases: []string{"timeout"}, use: useRead},
			},
			as(useRead, "soft_fail", "retry", "priority", "skip"),
			as(useKept, "plugins", "plugin", "env", "image", "secrets", "checkout", "cache"),
			as(useWaits, "matrix", "parallelism", "concurrency", "concurrency_group", "concurrency_method",
				"cancel_on_build_failing", "notify", "signature"),
			as(useAgent, "if_changed"),
		)
	case shapeWait:
		return slices.Concat(anyStep(), as(useRead, "wait", "continue_on_failure"))
	case shapeBlock:
		return slices.Concat(anyStep(), unblockable(), as(useRead, "block"))
	case shapeInput:
		return slices.Concat(anyStep(), unblockable(), as(useRead, "input"))
	case shapeDependency:
		return as(useRead, "step", "allow_failure")
	case shapeSoftFail:
		return as(useRead, "exit_status")
	case shapeRetry:
		return as(useRead, "automatic", "manual")
	case shapeAutomatic:
		return as(useRead, "exit_status", "signal", "signal_reason", "limit")
	case shapeManual:
		return as(useRead, "allowed", "permit_on_passed", "reason")
	case shapeText:
		return as(useRead, "text", "key", "hint", "required", "default", "format")
	case shapeSelect:
		return as(useRead, "select", "key", "hint", "required", "default", "multiple", "options")
	case shapeOption:
		return as(useRead, "label", "value")
	}
	return nil
}

// anyStep are the attributes of every kind of step.
func anyStep() []attribute {
	return slices.Concat(
		[]attribute{{name: "key", aliases: []string{"identifier", "id"}, use: useRead}},
		as(useRead, "depends_on", "allow_dependency_failure"),
		as(useWaits, "if", "branches"),
	)
}

// unblockable are those that a block and an input share. `submit` is in the table of
// the block's page alone, but both pages say the two have the same.
func unblockable() []attribute {
	return slices.Concat(
		as(useRead, "prompt", "submit", "fields", "blocked_state"),
		as(useWaits, "allowed_teams"),
	)
}

func as(u use, names ...string) []attribute {
	list := make([]attribute, len(names))
	for i, name := range names {
		list[i] = attribute{name: name, use: u}
	}
	return list
}

// waitsFor says what an attribute or a step waits for: a slice of docs/buildkite.md.
func waitsFor(name string) string {
	switch name {
	case "allowed_teams":
		return "who may do what (slice 2)"
	case "notify":
		return "notifications from a pipeline (slice 2)"
	case "signature":
		return "signed pipelines (slice 2)"
	default:
		return "flow control (slice 2)"
	}
}
