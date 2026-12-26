// Package steps reads a pipeline's steps, from YAML or JSON, as Buildkite's
// control plane would, or says by name why it doesn't
// (docs/buildkite.md#reading-steps).
//
// It is a pure function of the text. It keeps no state, looks nothing up, and
// interpolates no variable: a `$` stays as written, since the agent replaces
// variables before it uploads.
package steps

import (
	"encoding/json"
	"slices"
)

// Pipeline is a document that was read whole.
type Pipeline struct {
	Steps []Step

	// Agents and Priority are the defaults of every command step that has none of
	// its own. They are left here for whoever makes the jobs to apply.
	Agents   []string // as a step's
	Priority *int

	// Kept is what only an agent reads: `env` and the like.
	Kept []Kept
	// Unused names the keys of the top level that mean nothing to Buildkite and
	// are there to hold YAML anchors, as `common` is in the documentation.
	Unused []string
}

// Kind is what sort of step it is.
type Kind string

// The kinds that are read. A trigger and a group are refused by name.
const (
	KindCommand Kind = "command"
	KindWait    Kind = "wait"
	KindBlock   Kind = "block"
	KindInput   Kind = "input"
)

// Step is one step. Of Command, Wait and Block, the one of its kind is set: Block
// for a block and for an input, which have the same attributes.
type Step struct {
	Kind  Kind
	Key   string // empty if it has none
	Label string // a block's and an input's is the text of `block` or `input`

	// DependsOn is nil if the step doesn't say, so waits and blocks order it, and
	// empty but not nil if it says that it depends on nothing.
	DependsOn              []Dependency
	AllowDependencyFailure bool

	Command *Command
	Wait    *Wait
	Block   *Block

	// Kept is what only an agent reads: `plugins`, `env` and the like, in the
	// document's order.
	Kept []Kept
}

// Dependency is a step that must be over first. Nothing here says that it exists:
// it may be in the build already, or never come.
type Dependency struct {
	Step         string
	AllowFailure *bool // nil if it doesn't say
}

// Kept is an attribute that isn't looked into, with its value as JSON. Its keys are
// in the document's order, as the order of plugins matters.
type Kept struct {
	Name  string // never an alias
	Value json.RawMessage
}

// Command is what a command step alone has.
type Command struct {
	Commands      []string // none if it has only plugins
	Agents        []string // `queue=deploy`; nil if it doesn't say
	ArtifactPaths []string // as written: one text may hold several, with semicolons
	SoftFail      SoftFail
	Retry         Retry
	Timeout       int  // in minutes; 0 if it doesn't say
	Priority      *int // nil if it doesn't say
	Skip          bool
	SkipReason    string
}

// SoftFail says which failures don't fail the build.
type SoftFail struct {
	Any          bool // every exit status but 0
	ExitStatuses []int
}

// Retry says which jobs are retried, and by whom.
type Retry struct {
	Automatic []RetryRule // in order: the first that matches is applied
	Manual    ManualRetry
}

// RetryRule is a rule for retrying a job without being asked. All three of its
// conditions must match, and nil matches as `*` does.
type RetryRule struct {
	ExitStatuses  []int    // nil: 1 to 255
	Signals       []string // lower case with no `sig`, or `none`; nil: any
	SignalReasons []string // nil: any
	Limit         int
	// TimedOut is that the rule names the reason cancel and says no exit status, not "*"
	// either: then it is for a job that timed out, whatever its status (believed; K53).
	TimedOut bool `json:",omitzero"`
}

// ManualRetry says whether somebody may retry the job.
type ManualRetry struct {
	Allowed        bool
	PermitOnPassed *bool // nil if it doesn't say: no page gives a default
	Reason         string
}

// Wait is what a wait step alone has.
type Wait struct {
	ContinueOnFailure bool
}

// Block is what a block or an input step has.
type Block struct {
	Prompt       string
	Submit       string // `Continue` if it doesn't say
	BlockedState string // empty if it doesn't say, which GitHub's statuses tell from `passed`
	Fields       []Field
}

// Field is something to fill in before a block is unblocked.
type Field struct {
	Key      string // of the build's meta-data
	Select   bool   // a choice of Options, and not a text
	Name     string // the text of `text` or `select`
	Hint     string
	Required bool
	Default  []string // nil if it has none; more than one only if Multiple
	Format   string   // a text's: a regular expression for the whole of it
	Multiple bool     // a choice's
	Options  []Option
}

// Option is one choice of a field.
type Option struct {
	Label string
	Value string
}

// Read reads a document: YAML, or the JSON that an agent uploads. It gives the
// pipeline, or every reason it can't be read, never both. Buildkite's own refusals
// come first, so the first one says whose the answer is. After that, those of the
// format are before those of what the steps say, each in the document's order.
func Read(text []byte) (Pipeline, []Refusal) {
	r := &reader{}
	root, ok := r.parse(text)
	var p Pipeline
	if ok {
		p = r.pipeline(root)
	}
	if len(r.refusals) > 0 {
		slices.SortStableFunc(r.refusals, func(a, b Refusal) int {
			return rank(a) - rank(b)
		})
		return Pipeline{}, r.refusals
	}
	return p, nil
}

func rank(r Refusal) int {
	if r.Reason.Whose() == Buildkite {
		return 0
	}
	return 1
}
