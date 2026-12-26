package workflowplan

import (
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
)

// Reason is why a file can't be planned, by name. Whose it is means what it means for a
// file that isn't read (workflowfile.Party).
type Reason string

// GitHub's own refusals: a page says it refuses this, or that it can't be.
const (
	ContextUnavailable  Reason = "context-unavailable"
	FunctionUnavailable Reason = "function-unavailable"
	DoubleQuotes        Reason = "double-quotes"
	MatrixTooBig        Reason = "matrix-too-big"
)

// The twin's.
const (
	// JobOutput and the three after it are of what is known only later, or to somebody else.
	JobOutput    Reason = "job-output"
	JobResult    Reason = "job-result"
	RunnerOnly   Reason = "runner-only"
	ValueUnknown Reason = "value-unknown"

	// ExpressionMalformed and those after it are of what no page settles.
	ExpressionMalformed Reason = "expression-malformed"
	NameUnknown         Reason = "name-unknown"
	ArgumentsWrong      Reason = "arguments-wrong"
	CastUnclear         Reason = "cast-unclear"
	JSONInvalid         Reason = "json-invalid"
	IfMixed             Reason = "if-mixed"
	ValueUnusable       Reason = "value-unusable"
	MatchUnclear        Reason = "match-unclear"
	ExcludeUnknown      Reason = "exclude-unknown"
	MatrixEmpty         Reason = "matrix-empty"
	NameUnclear         Reason = "name-unclear"
	TooMuch             Reason = "too-much"

	// ConcurrencyUnplanned and those after it are of what a run can't be told yet.
	ConcurrencyUnplanned Reason = "unplanned-concurrency"
	EnvironmentUnplanned Reason = "unplanned-environment"
	MaxParallelUnplanned Reason = "unplanned-parallel"
	RunnerGroupUnplanned Reason = "unplanned-group"
	CallUnplanned        Reason = "unplanned-call"
)

func githubs() []Reason {
	return []Reason{ContextUnavailable, FunctionUnavailable, DoubleQuotes, MatrixTooBig}
}

// Reasons are all of them, GitHub's first.
func Reasons() []Reason {
	return append(githubs(),
		JobOutput, JobResult, RunnerOnly, ValueUnknown,
		ExpressionMalformed, NameUnknown, ArgumentsWrong, CastUnclear, JSONInvalid, IfMixed, ValueUnusable,
		MatchUnclear, ExcludeUnknown, MatrixEmpty, NameUnclear, TooMuch,
		ConcurrencyUnplanned, EnvironmentUnplanned, MaxParallelUnplanned, RunnerGroupUnplanned, CallUnplanned,
	)
}

// Whose refusal it is.
func (r Reason) Whose() workflowfile.Party {
	if slices.Contains(githubs(), r) {
		return workflowfile.GitHub
	}
	return workflowfile.Twin
}

// Refusal is one reason, and where in the file. Its words are the twin's own.
type Refusal struct {
	Reason Reason
	At     string // such as `jobs.test.if`
	Detail string
}

// String is the refusal for a person.
func (r Refusal) String() string {
	if r.At == "" {
		return fmt.Sprintf("%s: %s", r.Reason, r.Detail)
	}
	return fmt.Sprintf("%s: %s: %s", r.At, r.Reason, r.Detail)
}
