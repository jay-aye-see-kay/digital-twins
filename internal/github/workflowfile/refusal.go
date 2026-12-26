package workflowfile

import (
	"fmt"
	"slices"
	"strings"
)

// Party is whose refusal it is.
type Party string

const (
	// GitHub refuses it too: a page of its documentation says that it does, or that the
	// thing can't be.
	GitHub Party = "GitHub"
	// Twin alone refuses it, as no page says what GitHub does.
	Twin Party = "twin"
)

// Reason is why a file isn't read, by name.
type Reason string

// GitHub's own refusals.
const (
	Malformed        Reason = "malformed"
	FileTooBig       Reason = "file-too-big"
	ExclamationMark  Reason = "exclamation-mark"
	ComponentMissing Reason = "component-missing"
	JobIDInvalid     Reason = "job-id-invalid"
	JobIDTaken       Reason = "job-id-taken"
	FiltersTogether  Reason = "filters-together"
	FiltersNegative  Reason = "filters-negative"
	CronInvalid      Reason = "cron-invalid"
	InputInvalid     Reason = "input-invalid"
	AccessInvalid    Reason = "access-invalid"
	QueueAndCancel   Reason = "queue-and-cancel"
	CallInvalid      Reason = "call-invalid"
	StepInvalid      Reason = "step-invalid"
)

// The twin's.
const (
	AttributeUnknown   Reason = "attribute-unknown"
	AttributeMissing   Reason = "attribute-missing"
	EventUnknown       Reason = "event-unknown"
	ValueShape         Reason = "value-shape"
	ValueNotDocumented Reason = "value-not-documented"
	NumberUnclear      Reason = "number-unclear"
	KeyTwice           Reason = "key-twice"
	KeyNotText         Reason = "key-not-text"
	Merged             Reason = "merged"
	Tagged             Reason = "tagged"
	SeveralDocuments   Reason = "several-documents"
	ExcessiveAliasing  Reason = "excessive-aliasing"
	NeedsUnknown       Reason = "needs-unknown"
	NeedsCycle         Reason = "needs-cycle"
	StepTypeUnclear    Reason = "step-type-unclear"
)

func githubs() []Reason {
	return []Reason{
		Malformed, FileTooBig, ExclamationMark, ComponentMissing, JobIDInvalid, JobIDTaken, FiltersTogether,
		FiltersNegative, CronInvalid, InputInvalid, AccessInvalid, QueueAndCancel, CallInvalid, StepInvalid,
	}
}

// Reasons are all of them, GitHub's first.
func Reasons() []Reason {
	return append(githubs(),
		AttributeUnknown, AttributeMissing, EventUnknown, ValueShape, ValueNotDocumented, NumberUnclear, KeyTwice,
		KeyNotText, Merged, Tagged, SeveralDocuments, ExcessiveAliasing, NeedsUnknown, NeedsCycle, StepTypeUnclear,
	)
}

// Whose refusal it is.
func (r Reason) Whose() Party {
	if slices.Contains(githubs(), r) {
		return GitHub
	}
	return Twin
}

// Refusal is one reason, and where. Its words are the twin's own: no page quotes
// GitHub's.
type Refusal struct {
	Reason Reason
	At     string // such as `jobs.test.strategy.matrix.os[1]`; empty for the whole file
	Line   int    // from 1; 0 if it isn't known
	Detail string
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
