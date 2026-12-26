package steps

import (
	"fmt"
	"slices"
	"strings"
)

// Party is whose refusal it is.
type Party string

const (
	// Buildkite refuses it too: a page says that it does, or that the thing can't
	// be. The twin answers as Buildkite would.
	Buildkite Party = "Buildkite"
	// Twin alone refuses it: it isn't built, or no page says what Buildkite does.
	// The twin answers "not implemented".
	Twin Party = "twin"
)

// Reason is why a document isn't read, by name.
type Reason string

// Buildkite's own refusals.
const (
	Blank             Reason = "blank"
	Malformed         Reason = "malformed"
	ExcessiveAliasing Reason = "excessive-aliasing"
	StepKeyTaken      Reason = "step-key-taken"
	StepKeyUUID       Reason = "step-key-uuid"
	FieldKeyInvalid   Reason = "field-key-invalid"
	NestedGroup       Reason = "nested-group"
	PluginAndPlugins  Reason = "plugin-and-plugins"
	AgentApplied      Reason = "agent-applied"
)

// The twin's.
const (
	StepWaits            Reason = "step-waits"
	AttributeWaits       Reason = "attribute-waits"
	AttributeUnknown     Reason = "attribute-unknown"
	AttributeTwice       Reason = "attribute-twice"
	AttributeMissing     Reason = "attribute-missing"
	StepTypeUnclear      Reason = "step-type-unclear"
	StepsMissing         Reason = "steps-missing"
	ValueShape           Reason = "value-shape"
	ValueNotDocumented   Reason = "value-not-documented"
	ValueAmbiguous       Reason = "value-ambiguous"
	KeyTwice             Reason = "key-twice"
	KeyNotText           Reason = "key-not-text"
	MergeNotMap          Reason = "merge-not-map"
	Tagged               Reason = "tagged"
	SeveralDocuments     Reason = "several-documents"
	StepKeyNotDocumented Reason = "step-key-not-documented"
)

func buildkites() []Reason {
	return []Reason{
		Blank, Malformed, ExcessiveAliasing, StepKeyTaken, StepKeyUUID, FieldKeyInvalid, NestedGroup,
		PluginAndPlugins, AgentApplied,
	}
}

// Reasons are all of them, Buildkite's first.
func Reasons() []Reason {
	return append(buildkites(),
		StepWaits, AttributeWaits, AttributeUnknown, AttributeTwice, AttributeMissing, StepTypeUnclear,
		StepsMissing, ValueShape, ValueNotDocumented, ValueAmbiguous, KeyTwice, KeyNotText, MergeNotMap,
		Tagged, SeveralDocuments, StepKeyNotDocumented,
	)
}

// Whose refusal it is.
func (r Reason) Whose() Party {
	if slices.Contains(buildkites(), r) {
		return Buildkite
	}
	return Twin
}

// Refusal is one reason, and where.
type Refusal struct {
	Reason Reason
	At     string // such as `steps[2].retry.automatic[0].limit`; empty for the whole document
	Line   int    // of YAML, from 1; 0 if it isn't known
	Detail string // in words. The twin's own, but for Quoted
	Quoted bool   // Detail is what Buildkite says, word for word
}

// String is the refusal for a person: the place, the name and the words.
func (r Refusal) String() string {
	var b strings.Builder
	if r.At != "" {
		b.WriteString(r.At)
		if r.Line > 0 {
			fmt.Fprintf(&b, " (line %d)", r.Line)
		}
		b.WriteString(": ")
	}
	fmt.Fprintf(&b, "%s: %s", r.Reason, r.Detail)
	return b.String()
}
