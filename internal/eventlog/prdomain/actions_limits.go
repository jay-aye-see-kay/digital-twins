package prdomain

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// What time does to a workflow run nobody reports on (card 308,
// docs/actions.md#what-the-clock-does): each limit is a deadline of the log's
// (docs/event-log.md#a-deadline), so what it brings on is an event, at its own second
// however far the clock was moved. The limits are GitHub's, read from "Actions limits",
// "Workflow syntax" and "Workflow cancellation" on 2026-12-27.
const (
	// CancelTimeout is how long a runner has to end a job it was told to stop: "After
	// the 5 minute cancellation timeout period, the server will forcibly terminate".
	CancelTimeout = 5 * time.Minute
	// SelfHostedQueueTimeout is how long a job waits for a self-hosted runner: it is
	// then "automatically cancelled". There is no such limit for a hosted one, which
	// waits until its run ends.
	SelfHostedQueueTimeout = 24 * time.Hour
	// DefaultJobTimeout is how long a job runs that doesn't say timeout-minutes, on any
	// runner ("Default: 360").
	DefaultJobTimeout = 360 * time.Minute
	// HostedJobTimeout and SelfHostedJobTimeout are how long one runs at most, whatever
	// it says.
	HostedJobTimeout     = 6 * time.Hour
	SelfHostedJobTimeout = 5 * 24 * time.Hour
	// WorkflowRunTimeout is how long a run takes at most, its waiting too: it is then
	// "cancelled".
	WorkflowRunTimeout = 35 * 24 * time.Hour
	// WorkflowRerunWithin is how long after its request a run can be run again: "up to 30
	// days after its initial run".
	WorkflowRerunWithin = 30 * 24 * time.Hour
	// MaxReruns is how often: "a maximum of 50 times", of a part of its jobs too.
	MaxReruns = 50
)

// hosted says a job asks for a runner of GitHub's: one of its labels is of the shape of
// theirs (ubuntu-latest, windows-2025, macos-26-large) and none says self-hosted. A
// larger runner has the label its organisation chose, and can't be told from a
// self-hosted one's unless it is of that shape too (twin).
func (j PlannedJob) hosted() bool {
	theirs := func(label string) bool {
		system, version, _ := strings.Cut(strings.ToLower(label), "-")
		return version != "" && slices.Contains([]string{"ubuntu", "windows", "macos"}, system)
	}
	own := func(label string) bool { return strings.EqualFold(label, "self-hosted") }
	return slices.ContainsFunc(j.Labels, theirs) && !slices.ContainsFunc(j.Labels, own)
}

// timeout is how long the job runs before GitHub ends it: its timeout-minutes, "when
// the timeout exceeds the job execution time limit for the runner" that limit instead.
func (j PlannedJob) timeout() time.Duration {
	most := SelfHostedJobTimeout
	if j.hosted() {
		most = HostedJobTimeout
	}
	// In minutes, as a number of them can be too large for a Duration.
	return time.Duration(min(int(most/time.Minute), cmp.Or(j.TimeoutMinutes, int(DefaultJobTimeout/time.Minute)))) * time.Minute
}
