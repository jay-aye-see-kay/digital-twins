package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ogen-go/ogen/ogenerrors"
	"github.com/ogen-go/ogen/validate"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/blocks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pullwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// A write operation is a command handler (docs/event-log.md#writes, card
// 072). Every one has the same shape, and these are its pieces:
//
//	func (s *service) ReposDelete(ctx, params) (oas.ReposDeleteRes, error) {
//		x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
//		// 1. authenticate: s.writeGate (anonymous 401; an App: auth.MayWrite)
//		// 2. permission, against the projection, with GitHub's answers:
//		//    404 for what the viewer can't see (s.repo), 403 for what it
//		//    sees but may not change, x.requireAccepted for the token
//		// 3. validate the body: x.validationFailed (422 errors[]), or
//		//    x.notImplemented for what the twin doesn't model
//		// 4. append one event, the domain's refusals mapped to GitHub's
//		//    answers: s.command(x, v, payload, refusals{...})
//		// 5. answer from the projection: read it back as a read would
//		//    (s.repo, s.fullRepoObj), x.repoAPI for a 201's Location
//	}
//
// The domain's check is the rule (a seed doing the same is refused the same
// way): what an operation checks before appending is only what GitHub
// answers differently (a 404 before a 403, a scope, a body), and a rule the
// domain owns (who may create in an organisation, a name taken) comes back
// as the append's refusal, which refusals maps to GitHub's status and
// message. A refusal an operation doesn't map is a twin bug, a 500, never a
// guess. A refused write appends nothing and leaves the clock where it was.

// refusals map the domain's refusal of a write (orgdomain.RefusalOf's
// kinds) to the operation's GitHub answer. Each returns the operation's
// error (an exchange.fail and the like); a nil one leaves that refusal
// unmapped.
type refusals struct {
	notAllowed func() error // eventlog.ErrNotAllowed: a rule says no
	exists     func() error // eventlog.ErrExists: the name or thing is taken
	invalid    func() error // eventlog.ErrInvalid: a value the domain refuses
	reference  func() error // eventlog.ErrReference: something named isn't there
	// blocked is orgdomain.ErrBlocked, a refusal because of a block (card
	// 078); nil leaves it to invalid, which it is wrapped beside.
	blocked func() error
	// flagged is orgdomain.ErrFlagged, a refusal because the account is
	// flagged; nil leaves it to notAllowed, which it is wrapped beside.
	flagged func() error
	// cases are answers to particular refusals, by sentinel, ahead of the
	// kinds above: the first whose error the refusal wraps answers it (card
	// 107: a ref's "Update is not a fast forward" and "Object is not a
	// commit" are both a domain's ErrInvalid or ErrNotAllowed).
	cases []refusalCase
}

// refusalCase answers a refusal that wraps err.
type refusalCase struct {
	err    error
	answer func() error
	// detail is used instead of answer when the domain's reason is needed
	// to form the response.
	detail func(error) error
}

// answerTo is the operation's answer to the refusal err, of kind k: a case
// it wraps, else the kind's.
func (r refusals) answerTo(err error, k orgdomain.Refusal) func() error {
	for _, c := range r.cases {
		if errors.Is(err, c.err) {
			if c.detail != nil {
				return func() error { return c.detail(err) }
			}
			return c.answer
		}
	}
	return r.answer(k)
}

// answer is the operation's answer to a refusal of kind k, or nil if it
// maps none.
func (r refusals) answer(k orgdomain.Refusal) func() error {
	switch k {
	case orgdomain.RefusedBlocked:
		if r.blocked != nil {
			return r.blocked
		}
		return r.invalid
	case orgdomain.RefusedFlagged:
		if r.flagged != nil {
			return r.flagged
		}
		return r.notAllowed
	case orgdomain.RefusedNotAllowed:
		return r.notAllowed
	case orgdomain.RefusedExists:
		return r.exists
	case orgdomain.RefusedInvalid:
		return r.invalid
	case orgdomain.RefusedReference:
		return r.reference
	case orgdomain.NotRefused:
	}
	return nil
}

// errUnmapped means the domain refused a write in a way its operation has no
// GitHub answer for: the operation should have checked first, or mapped it.
var errUnmapped = errors.New("the domain refused a write its operation doesn't map")

// errUngated means an operation appended without passing writeGate first: a
// twin bug, so no write can skip who-may-write.
var errUngated = errors.New("a write appended without its write gate")

// writeGate is every write operation's first step: 401 for an anonymous
// caller, then auth.MayWrite, the one rule for who may write (card 081): an
// installation token without the operation's permission, or on a user's own
// write, gets GitHub's integration 403 (believed: no installation token has
// written in a capture), and one GitHub would let write where the twin doesn't
// model a bot's write is not implemented. How each write treats an App is in
// its row of the operations table (optable). command refuses to append for an
// operation that didn't pass it.
func (s *service) writeGate(x *exchange, v auth.Viewer) error {
	if err := x.requireAuth(v, genericDocs); err != nil {
		return err
	}
	switch err := auth.MayWrite(x.cred, botWrite(s.table[x.op.id].App), x.needs); {
	case errors.Is(err, auth.ErrIntegration):
		return x.bot()
	case errors.Is(err, auth.ErrBotUnmodelled):
		return x.notImplemented("a write by an App's installation token")
	case err != nil:
		return fmt.Errorf("write gate: %w", err)
	}
	x.writeGated = true
	return nil
}

// notBlocked refuses, by name, a write to an issue or a pull request of r by someone r's
// owner or author has blocked (blocks.Refused). The viewer has been found to see r.
func (s *service) notBlocked(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, others ...blocks.Blocker) error {
	who, err := blocks.Refused(ctx, s.reader, v, r.Owner, others...)
	if err != nil {
		return fmt.Errorf("write: %w", err)
	}
	if who != "" {
		return x.notImplemented("a write by " + who)
	}
	return nil
}

// command appends a write's one event, caused by the viewer and stamped with
// the clock's now, through the one append function (Writer). The domain
// checks it, and the projection has applied it when command returns, so the
// operation answers with a read. A refusal is answered through r.
func (s *service) command(x *exchange, v auth.Viewer, p eventlog.Payload, r refusals) error {
	_, err := s.commandEvent(x, v, p, r)
	return err
}

// commandEvent is command, with the event appended: for a write whose
// answer reads back what the event made by its ID (a key's is the event's).
func (s *service) commandEvent(x *exchange, v auth.Viewer, p eventlog.Payload, r refusals) (eventlog.Event, error) {
	if !x.writeGated {
		return eventlog.Event{}, fmt.Errorf("%w: %s", errUngated, x.op.id)
	}
	if x.appUnrenderable {
		return eventlog.Event{}, x.notImplemented(unrenderableApp) // before appending what no read could serve
	}
	c := x.cred // the event names the token's installation (Writer)
	if c.Viewer != v {
		c = auth.Credential{Viewer: v}
	}
	ev, err := s.writer.Append(c, p)
	if err == nil {
		return ev, nil
	}
	if errors.Is(err, orgdomain.ErrAppPermission) {
		return eventlog.Event{}, x.bot() // whatever the operation says of a person
	}
	if errors.Is(err, prdomain.ErrOwnersUnmodelled) {
		return eventlog.Event{}, x.notImplemented(prdomain.OwnersCase(err)) // whatever the operation
	}
	if errors.Is(err, prdomain.ErrQueueUnmodelled) {
		return eventlog.Event{}, x.notImplemented(prdomain.QueueCase(err))
	}
	k := orgdomain.RefusalOf(err)
	if k == orgdomain.NotRefused {
		return eventlog.Event{}, fmt.Errorf("write: %w", err)
	}
	if answer := r.answerTo(err, k); answer != nil {
		return eventlog.Event{}, answer()
	}
	return eventlog.Event{}, fmt.Errorf("%w: %s: %w", errUnmapped, x.op.id, err)
}

// cause is one event of a write that appends several, with the operation's
// answers to the domain refusing it (card 091).
type cause struct {
	payload  eventlog.Payload
	refusals refusals
}

// commandAll is command for a write GitHub makes in one request and the twin
// keeps as several causes (an issue PATCH: docs/domain-issues.md): it
// appends them all or none (Writer.AppendAll), in order, and a refusal is
// answered through the refused cause's refusals. No causes appends nothing.
func (s *service) commandAll(x *exchange, v auth.Viewer, causes []cause) ([]eventlog.Event, error) {
	if len(causes) == 0 {
		return nil, nil
	}
	ps := make([]eventlog.Payload, len(causes))
	for i, k := range causes {
		ps[i] = k.payload
	}
	evs, failed, err := s.appender(x, v)(ps...)
	if err == nil || failed < 0 {
		return evs, err
	}
	return nil, x.domainRefused(causes[failed].refusals, err)
}

// domainRefused is the operation's answer to err, the domain's refusal of an event of a batch
// (commandAll's, or a shared command's).
func (x *exchange) domainRefused(r refusals, err error) error {
	if answer := r.answerTo(err, orgdomain.RefusalOf(err)); answer != nil {
		return answer()
	}
	return fmt.Errorf("%w: %s: %w", errUnmapped, x.op.id, err)
}

// appender is the one append function for a write that passed its gate, all
// or none (Writer.AppendAll): commandAll's, and a shared command's
// (pullwrite.AppendAll says what failed and err are).
func (s *service) appender(x *exchange, v auth.Viewer) pullwrite.AppendAll {
	return func(ps ...eventlog.Payload) ([]eventlog.Event, int, error) {
		if !x.writeGated {
			return nil, -1, fmt.Errorf("%w: %s", errUngated, x.op.id)
		}
		if x.appUnrenderable {
			return nil, -1, x.notImplemented(unrenderableApp) // as commandEvent
		}
		c := x.cred
		if c.Viewer != v {
			c = auth.Credential{Viewer: v}
		}
		evs, failed, err := s.writer.AppendAll(c, ps...)
		switch {
		case err == nil:
			return evs, -1, nil
		case len(evs) > 0:
			// Part of the batch was appended after its rehearsal passed (review
			// fixes for 091): not a refusal, which would say nothing happened.
			return evs, -1, fmt.Errorf("write: %d of %d causes appended: %w", len(evs), len(ps), err)
		case errors.Is(err, orgdomain.ErrAppPermission):
			return nil, -1, x.bot()
		case errors.Is(err, prdomain.ErrOwnersUnmodelled):
			return nil, -1, x.notImplemented(prdomain.OwnersCase(err)) // as commandEvent
		case errors.Is(err, prdomain.ErrQueueUnmodelled):
			return nil, -1, x.notImplemented(prdomain.QueueCase(err))
		case orgdomain.RefusalOf(err) == orgdomain.NotRefused || failed < 0 || failed >= len(ps):
			return nil, -1, fmt.Errorf("write: %w", err)
		}
		return nil, failed, err //nolint:wrapcheck // the domain's refusal, for the caller to map
	}
}

// errNoAcceptedScopes means an operation asked for the scopes its row in the
// operations table accepts, and the row names none: a twin bug, never a
// guess (TestScopeChecksAgreeWithTheTable refuses it first).
var errNoAcceptedScopes = errors.New("the operations table names no scope for an operation that checks them")

// scopeCheck is an operation's check of the caller's classic token, for a
// helper several operations share: requireAccepted for a write whose rule is
// its row's scopes, scoped for one that names its own.
type scopeCheck func(answer func() error) error

// requireAccepted is requireScope with the scopes the operation's row in the
// operations table accepts (X-Accepted-OAuth-Scopes: any one of them, never
// a 404's): the check of every write for which the header is the whole rule,
// so that the check and the header can't drift. The operation says only
// where among its checks it comes and with what answer. A write the header
// doesn't decide names its scopes itself (requireScope, scoped), and is
// listed with its reason in TestScopeChecksAgreeWithTheTable.
func (x *exchange) requireAccepted(answer func() error) error {
	if len(x.accepts) == 0 {
		return fmt.Errorf("%w: %s", errNoAcceptedScopes, x.op.id)
	}
	return x.requireScope(answer, x.accepts...)
}

// scoped is requireScope as a scopeCheck: the scopes an operation names
// itself.
func (x *exchange) scoped(scopes ...orgdomain.Scope) scopeCheck {
	return func(answer func() error) error { return x.requireScope(answer, scopes...) }
}

// requireScope is GitHub's answer when the caller's classic token lacks a
// scope the operation needs: one of scopes (a scope that includes one counts,
// orgdomain.Grants). answer is the operation's (GitHub differs by
// operation). An App's token has permissions, not scopes, and isn't asked.
func (x *exchange) requireScope(answer func() error, scopes ...orgdomain.Scope) error {
	if !x.cred.OAuth {
		return nil
	}
	if slices.ContainsFunc(scopes, func(s orgdomain.Scope) bool { return orgdomain.Grants(x.cred.Scopes, s) }) {
		return nil
	}
	return answer()
}

// fieldError is one entry of a write's 422 errors list, in GitHub's key
// order: resource, code, field, and a message for code "custom" (GitHub's
// codes: missing, missing_field, invalid, already_exists, unprocessable,
// custom; https://docs.github.com/rest/using-the-rest-api/troubleshooting-the-rest-api).
type fieldError struct {
	Resource string `json:"resource"`
	Code     string `json:"code"`
	Field    string `json:"field"`
	Message  string `json:"message,omitempty"`
}

// validationFailed is GitHub's 422 for a write's body or the state it meets:
// message is the operation's ("Validation Failed", or its own, such as
// "Repository creation failed."), with the operation's documentation_url.
func (x *exchange) validationFailed(message string, errs ...fieldError) error {
	x.problem = &problem{status: http.StatusUnprocessableEntity, message: message, docs: x.op.docs, fields: errs}
	return ErrProblem
}

// jsonBody makes a write's body JSON for the generated decoder: GitHub reads
// the body as JSON whatever its Content-Type says (believed: curl's -d sends
// application/x-www-form-urlencoded, and GitHub's docs' curl examples work),
// where ogen would refuse anything else.
func jsonBody(r *http.Request) {
	// A DELETE may have a body too (DELETE /user/social_accounts, card
	// 080); one whose operation takes none ignores the type.
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return
	}
	if ct, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err == nil && ct == "application/json" {
		return
	}
	r.Header.Set("Content-Type", "application/json")
}

// Body fields the refusals below name.
const (
	fieldName        = "name"
	fieldApprovals   = "required_approving_review_count"
	fieldPermissions = "permissions"
	fieldRole        = "role"
)

// The answers to a body the generated decoder can't take.
const (
	problemsParsingJSON = "Problems parsing JSON" // believed: GitHub's 400 for a body that isn't JSON
	invalidRequest      = "Invalid request.\n\n"  // believed: GitHub's 422 for a body that fails its schema
)

// enumRefusal is GitHub's answer, by operation and field, to a value
// outside the field's enum: its own words, with no "Invalid request."
// before them; "" for none.
func enumRefusal(op, field string) string {
	return map[[2]string]string{
		// captured: org-writes 012, {"role":"owner"}
		{opOrgsSetMembership, fieldRole}: "User must have a valid role.",
		// captured: org-writes 026, {"state":"bogus"}
		{opUpdateOwnMembership, "state"}: "You can only update an organization membership's state to 'active'.",
		// captured: org-writes 058, {"visibility":"nope"}
		{opCreateInOrg, "visibility"}: "Invalid visibility. Valid visibilities are: public, private, internal",
	}[[2]string{op, field}]
}

// enumMembers are, by operation and field, the enums whose refusal GitHub
// words as its schema check does, listing the members in the spec's order;
// nil for the others.
func enumMembers(op, field string) []string {
	return map[string]map[string][]string{
		opOrgsUpdate: {"default_repository_permission": members(oas.OrgsUpdateReqDefaultRepositoryPermission("").AllValues())},
		// captured: org-writes-profile-1 010, {"visibility":"bogus"}
		// captured: merge-gate 043 and 152, {"merge_method":"nope"}
		opPullsMerge: {fieldMergeMethod: members(oas.PullsMergeReqMergeMethod("").AllValues())},
		// believed: merge-async's enums as merge's (card 121, not captured)
		opPullsMergeAsync: {
			fieldMergeMethod: members(oas.PullsMergeAsyncReqMergeMethod("").AllValues()),
			"merge_action":   members(oas.PullsMergeAsyncReqMergeAction("").AllValues()),
		},
		opSetEmailVisibility: {
			"visibility": members(oas.UsersSetPrimaryEmailVisibilityForAuthenticatedUserReqVisibility("").AllValues()),
		},
	}[op][field]
}

func members[T ~string](values []T) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = string(v)
	}
	return out
}

// badBody describes, on the exchange, GitHub's answer to a write's body that
// the generated decoder refused, and reports whether err was that:
//
//   - not JSON, or no body where one is needed: 400 "Problems parsing JSON";
//   - a required field missing: 422 "Invalid request." naming it, as GitHub
//     words it ("name" wasn't supplied.);
//   - a value that isn't a date-time where one is wanted: 422 "Invalid request."
//     naming it (captured: a milestone's due_on);
//   - a value of the wrong type in branch protection's bodies: 422 (wrongType);
//   - anything else (a value of the wrong type, one outside an enum): 501,
//     because GitHub's wording for those wasn't captured.
//
// All believed, but for the bodies captured, which are answered as GitHub
// answered them.
func (x *exchange) badBody(err error) bool {
	var dre *ogenerrors.DecodeRequestError
	if !errors.As(err, &dre) {
		return false
	}
	var body *ogenerrors.DecodeBodyError
	var invalid *validate.Error
	var badTime *time.ParseError
	switch {
	case x.op.id == opCreateInvitation && errors.As(err, &invalid) && len(invalid.Fields) > 0 && invalid.Fields[0].Name == fieldRole:
		// captured: org-writes 033, {"role":"bogus"}: GraphQL's wording
		// shows through.
		x.problem = &problem{status: http.StatusUnprocessableEntity, message: msgValidationFailed, docs: x.op.docs, fields: []fieldError{{
			Resource: "OrganizationInvitation", Code: codeUnprocessable, Field: fieldRole,
			Message: "Variable $role of type OrganizationInvitationRole was provided invalid value",
		}}}
	case errors.As(err, &invalid) && len(invalid.Fields) > 0 && enumMembers(x.op.id, invalid.Fields[0].Name) != nil:
		// GitHub's schema check's wording (captured: org-writes 046,
		// {"default_repository_permission":"bogus"}).
		f := invalid.Fields[0]
		quoted := make([]string, 0, 8)
		for _, m := range enumMembers(x.op.id, f.Name) {
			quoted = append(quoted, strconv.Quote(m))
		}
		value := strings.TrimPrefix(f.Error.Error(), "invalid value: ")
		if x.op.id == opOrgsUpdate {
			repo := string(scopeRepo) // captured: org-writes 046's 422 named repo alone
			x.acceptedScopes = &repo
		}
		x.problem = &problem{
			status:  http.StatusUnprocessableEntity,
			message: invalidRequest + value + " is not a member of [" + strings.Join(quoted, ", ") + "].",
			docs:    x.op.docs,
		}
	case errors.As(err, &invalid) && len(invalid.Fields) > 0 && x.op.id == opUpdateRepoInvitation && invalid.Fields[0].Name == fieldPermissions:
		// captured: org-writes-repo-1 050, {"permissions":"bogus"}
		x.problem = &problem{
			status: http.StatusUnprocessableEntity, message: msgValidationFailed, docs: x.op.docs,
			errorText: "Invalid permission " + strings.TrimPrefix(invalid.Fields[0].Error.Error(), "invalid value: "),
		}
	case errors.As(err, &invalid) && len(invalid.Fields) > 0 && enumRefusal(x.op.id, invalid.Fields[0].Name) != "":
		x.problem = &problem{status: http.StatusUnprocessableEntity, message: enumRefusal(x.op.id, invalid.Fields[0].Name), docs: x.op.docs}
	case errors.As(err, &badTime):
		// A date that isn't one (captured: issues-rest 274, a milestone's
		// due_on of "bogus"), in GitHub's schema check's wording.
		x.problem = &problem{status: http.StatusUnprocessableEntity, message: invalidRequest + badTime.Value + " is not a valid date-time.", docs: x.op.docs}
	case errors.Is(err, validate.ErrBodyRequired),
		errors.As(err, &body) && !json.Valid(body.Body):
		x.problem = &problem{status: http.StatusBadRequest, message: problemsParsingJSON, docs: x.op.docs}
	case errors.As(err, &invalid) && len(invalid.Fields) > 0 && errors.Is(invalid.Fields[0].Error, validate.ErrFieldRequired) &&
		invalid.Fields[0].Name == fieldName && (x.op.id == opCreateInOrg || x.op.id == opCreateForUser):
		// A repository with no name is one with an empty name (captured:
		// org-writes 057).
		x.problem = &problem{status: http.StatusUnprocessableEntity, message: msgNameBlank, docs: x.op.docs, fields: blankRepoName()}
	case errors.As(err, &invalid) && len(invalid.Fields) > 0 && errors.Is(invalid.Fields[0].Error, validate.ErrFieldRequired):
		msg := fmt.Sprintf("%q wasn't supplied.", invalid.Fields[0].Name)
		if issueTypeBodyOp(x.op.id) { // card 090: GitHub's schema wording
			msg = missingKey(invalid.Fields[0].Name)
		}
		x.problem = &problem{status: http.StatusUnprocessableEntity, message: invalidRequest + msg, docs: x.op.docs}
	case errors.As(err, &body) && x.wrongType(body.Body):
	default:
		x.problem = &problem{status: http.StatusNotImplemented, message: "not implemented: GitHub's answer to this body (" + dre.Err.Error() + ")", docs: x.op.docs}
	}
	return true
}
