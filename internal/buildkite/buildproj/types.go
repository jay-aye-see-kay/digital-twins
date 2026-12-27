package buildproj

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// derives is the table of the twin's event types, each with whether what a build and its
// jobs are doing is worked out again after one. The twin doesn't start with a type that
// isn't here (projection.System.Runs), and one that is true needs its case in deriveStates.
func derives() map[eventlog.Type]bool {
	all := map[eventlog.Type]bool{
		builddomain.TypeBuildCreated:         true,
		builddomain.TypeBuildCanceled:        true,
		builddomain.TypeBuildLifetimeReached: true,
		builddomain.TypeJobUnblocked:         true,
		builddomain.TypeJobRetried:           true,
		builddomain.TypeJobsRetried:          true,
		builddomain.TypeJobCanceled:          true,
		builddomain.TypeJobTimedOut:          true,
		builddomain.TypeJobExpired:           true,
		builddomain.TypeJobAccepted:          true,
		builddomain.TypeJobStarted:           true,
		builddomain.TypeStepsUploaded:        true,
		builddomain.TypeJobFinished:          true,
		builddomain.TypeAgentLost:            true,
		builddomain.TypeAgentStopping:        true,

		// What is said of a job or an agent and changes no state of theirs.
		builddomain.TypeTimeoutsSet:       false,
		builddomain.TypeJobLogWritten:     false,
		builddomain.TypeArtifactUploaded:  false,
		builddomain.TypeArtifactDeleted:   false,
		builddomain.TypeAgentConnected:    false,
		builddomain.TypeAgentDisconnected: false,
		builddomain.TypeAgentPaused:       false,
		builddomain.TypeAgentResumed:      false,

		// A build keeps what it was made of, and a deleted pipeline takes its builds with it.
		orgdomain.TypeUserCreated:           false,
		orgdomain.TypeOrganizationCreated:   false,
		orgdomain.TypeMemberAdded:           false,
		orgdomain.TypeAPITokenIssued:        false,
		orgdomain.TypeAPITokenRevoked:       false,
		orgdomain.TypeRateLimitsSet:         false,
		pipedomain.TypeClusterCreated:       false,
		pipedomain.TypeClusterUpdated:       false,
		pipedomain.TypeQueueCreated:         false,
		pipedomain.TypeQueueDispatchPaused:  false,
		pipedomain.TypeQueueDispatchResumed: false,
		pipedomain.TypePipelineCreated:      false,
		pipedomain.TypePipelineUpdated:      false,
		pipedomain.TypePipelineArchived:     false,
		pipedomain.TypePipelineUnarchived:   false,
		pipedomain.TypePipelineDeleted:      false,

		hookdomain.TypeServiceCreated:    false,
		hookdomain.TypeServiceUpdated:    false,
		hookdomain.TypeServiceEnabled:    false,
		hookdomain.TypeServiceDisabled:   false,
		hookdomain.TypeServiceDeleted:    false,
		hookdomain.TypeDeliveryAttempted: false,
	}
	for _, typ := range runners.Types() {
		all[typ] = false // what a rule does is events of its own
	}
	return all
}
