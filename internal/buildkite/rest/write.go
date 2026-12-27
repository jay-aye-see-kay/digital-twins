package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/refusal"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// ErrUnanswered means that a domain refused a write for a reason that no answer is known
// for: a bug in the twin.
var ErrUnanswered = errors.New("a refusal that the API has no answer for")

// answer is what a kind of refusal is answered with.
type answer struct {
	status int
	// words are Buildkite's, where the domain's own aren't.
	words string
	// code is why a build wasn't made.
	code string
}

// answers are those of each kind that is about a whole write. How sure each is:
// docs/buildkite.md, by its operation.
func answers() map[refusal.Kind]answer {
	return map[refusal.Kind]answer{
		pipedomain.NoCluster:       {status: http.StatusNotFound, words: msgNoCluster},
		pipedomain.NoQueue:         {status: http.StatusNotFound, words: msgNoQueue},
		pipedomain.NoPipeline:      {status: http.StatusNotFound, words: msgNoPipeline},
		pipedomain.QueuePaused:     {status: http.StatusUnprocessableEntity, words: "Cluster queue is already paused"},
		pipedomain.QueueNotPaused:  {status: http.StatusUnprocessableEntity, words: "Cluster queue is not paused"},
		pipedomain.AlreadyArchived: {status: http.StatusUnprocessableEntity, words: "Pipeline could not be archived."}, // when is believed
		pipedomain.NotArchived:     {status: http.StatusUnprocessableEntity, words: "Pipeline could not be unarchived."},

		builddomain.NoBuild:    {status: http.StatusNotFound, words: msgNoBuild},
		builddomain.NoJob:      {status: http.StatusNotFound, words: msgNoJob},
		builddomain.NoArtifact: {status: http.StatusNotFound, words: msgNoArtifact},

		// The codes are the page's, and the words the twin's.
		builddomain.MessageSkips:     {status: http.StatusUnprocessableEntity, code: "ci_skip", words: "The commit message asks for no build"},
		builddomain.BranchesDisabled: {status: http.StatusUnprocessableEntity, code: "branches_disabled", words: "Branch builds are turned off for this pipeline"},
		builddomain.BranchMismatch:   {status: http.StatusUnprocessableEntity, code: "branch_mismatch", words: "The branch doesn't match the pipeline's branch filtering"},
		builddomain.BuildOver:        {status: http.StatusUnprocessableEntity, words: "Only scheduled, running and failing builds can be canceled"}, // the page has no words for it

		builddomain.NotRetriable:   {status: http.StatusBadRequest},
		builddomain.RetryPast:      {status: http.StatusBadRequest},
		builddomain.RetryCanceled:  {status: http.StatusUnprocessableEntity},
		builddomain.RetriedAlready: {status: http.StatusBadRequest},
		builddomain.RetryDisabled:  {status: http.StatusBadRequest},
		builddomain.JobQuota:       {status: http.StatusUnprocessableEntity},

		builddomain.NotABlock:        {status: http.StatusBadRequest},
		builddomain.UnblockPast:      {status: http.StatusBadRequest},
		builddomain.UnblockCanceled:  {status: http.StatusUnprocessableEntity},
		builddomain.UnblockedAlready: {status: http.StatusUnprocessableEntity},
		builddomain.UnblockEarly:     {status: http.StatusUnprocessableEntity},

		builddomain.CancelNoCommand:  {status: http.StatusUnprocessableEntity},
		builddomain.CancelingAlready: {status: http.StatusUnprocessableEntity},
		builddomain.NothingToCancel:  {status: http.StatusUnprocessableEntity},

		builddomain.AgentHeld:      {status: http.StatusUnprocessableEntity, words: "Agent is already paused"},
		builddomain.AgentNotPaused: {status: http.StatusUnprocessableEntity, words: "Agent is not paused"},

		hookdomain.NoService: {status: http.StatusNotFound, words: msgNoService},
	}
}

// The operations whose answers differ, and the fields that name something.
const (
	opRetryFailed = "builds/retry-failed-jobs-for-build"
	opPauseAgent  = "agents/pause-agent"
	opStopAgent   = "agents/stop-agent"

	fieldCluster = "cluster_id"
	fieldQueues  = "settings.cluster_queue_ids"
	fieldScope   = "scope_uuids"
)

// answersOf are those of an operation that differ, or that it alone gives.
func answersOf(operation string) map[refusal.Kind]answer {
	switch operation {
	case opRetryFailed:
		return map[refusal.Kind]answer{builddomain.RetryPast: {status: http.StatusUnprocessableEntity}}
	case opPauseAgent:
		gone := answer{status: http.StatusUnprocessableEntity, words: "Only connected agents may be paused"}
		return map[refusal.Kind]answer{builddomain.NoAgent: gone, builddomain.AgentLeaving: gone}
	case "agents/resume-agent":
		return map[refusal.Kind]answer{builddomain.NoAgent: {status: http.StatusUnprocessableEntity, words: "Agent is not paused"}}
	case opStopAgent:
		gone := answer{status: http.StatusBadRequest, words: "Can only stop connected agents"}
		return map[refusal.Kind]answer{builddomain.NoAgent: gone, builddomain.AgentLeaving: gone}
	}
	return nil
}

// wordsOfMissing are what a field says that names something which isn't there.
func wordsOfMissing(field string) string {
	switch field {
	case fieldCluster:
		return "is not a cluster of this organization"
	case fieldQueues:
		return "must be of queues in the organization"
	case fieldScope:
		return "must be of the organization, and of what the scope is about"
	}
	return ""
}

// wrong is what only a request says and an event can't: a field that the twin doesn't
// model, a value that no event has. It is told with what the domain finds wrong with the
// event, in the order of a body's faults.
type wrong struct{ before, after []fault }

// append records an event by the token's user, or answers why it can't be. The domain
// alone judges it, and refused has the answer.
func (s *service) append(ctx context.Context, p eventlog.Payload) (eventlog.Event, error) {
	ev, err := s.record(ctx, p)
	return ev, exchangeFrom(ctx).refused(err, wrong{})
}

// record is append for an operation that a refusal of some kind isn't the end of: the error
// is the domain's, for refusal.Has, and what isn't expected is refused's.
//
// Every write is through here, so an operation whose page has no body is held to that here.
func (s *service) record(ctx context.Context, p eventlog.Payload) (eventlog.Event, error) {
	x := exchangeFrom(ctx)
	if err := x.noBody(); err != nil {
		return eventlog.Event{}, err
	}
	return s.Writer.Append(x.token.User.Email, p) //nolint:wrapcheck // refused does
}

// appendUnless is append unless the request itself is wrong. What the domain says of the
// event is then told too, and nothing is recorded.
func (s *service) appendUnless(ctx context.Context, own wrong, p eventlog.Payload) (eventlog.Event, error) {
	if len(own.before)+len(own.after) == 0 {
		return s.append(ctx, p)
	}
	return eventlog.Event{}, exchangeFrom(ctx).refused(s.judge(ctx, p), own)
}

// judge is what record would say, and records nothing.
func (s *service) judge(ctx context.Context, p eventlog.Payload) error {
	return s.Writer.Judge(exchangeFrom(ctx).token.User.Email, p) //nolint:wrapcheck // as above
}

// stands answers why no write of a kind can be made of something as it stands, before its
// body is read: p is the event with nothing of the body in it, and what the domain finds
// wrong with a field of it is left for when there is one.
func (s *service) stands(ctx context.Context, p eventlog.Payload) error {
	err := s.judge(ctx, p)
	if reasons := refusal.Of(err); len(reasons) > 0 && reasons[0].Field != "" {
		return nil
	}
	return exchangeFrom(ctx).refused(err, wrong{})
}

// refused answers a domain's refusal of a write: the one place that does. A reason about
// the whole write is the answer by itself, and those about fields are the body's faults.
func (x *exchange) refused(err error, own wrong) error {
	if errors.Is(err, ErrProblem) { // it is answered already
		return err
	}
	reasons := refusal.Of(err)
	if err != nil && len(reasons) == 0 {
		return fmt.Errorf("append: %w", err)
	}
	faults := own.before
	for _, r := range reasons {
		if r.Field == "" {
			return x.refusedWhole(r)
		}
		f := fault{r.Field, r.Words, r.Twin}
		if r.Kind != refusal.Value {
			if f.Words = wordsOfMissing(r.Field); f.Words == "" {
				return fmt.Errorf("%w: %s, of %s", ErrUnanswered, r.Kind, r.Field)
			}
		}
		faults = append(faults, f)
	}
	if faults = append(faults, own.after...); len(faults) == 0 {
		return nil
	}
	return x.refuse(faults)
}

func (x *exchange) refusedWhole(r refusal.Reason) error {
	a, ok := answersOf(x.op.id)[r.Kind]
	if !ok {
		a, ok = answers()[r.Kind]
	}
	switch {
	case r.Twin:
		return x.notImplemented(r.Words)
	case !ok:
		return fmt.Errorf("%w: %s: %s", ErrUnanswered, r.Kind, r.Words)
	case a.words == "":
		a.words = r.Words
	}
	x.problem = problem{a.status, problemBody{Message: a.words, Code: a.code}}
	return ErrProblem
}
