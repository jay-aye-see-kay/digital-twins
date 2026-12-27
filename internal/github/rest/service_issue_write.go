package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/blocks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pullwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// An issue's writes (card 091, docs/domain-issues.md#writes): a plain
// issue opened, edited, closed with a reason, reopened, given a type,
// locked and unlocked, and a pull request's issue facet updated, locked and
// unlocked, as command handlers (write.go). Captured in issues-rest (both
// versions), pr-bumps (issues/update's milestone, the locks) and new-repos
// (issues/create with labels).

// The issue writes' operation IDs, for the body rules (issueBodyRule).
const (
	opIssuesCreate = "issues/create"
	opIssuesUpdate = "issues/update"
	opIssuesLock   = "issues/lock"
)

// GitHub's messages for the issue writes.
const (
	// A body's state_reason outside the enum (captured: issues-rest 072).
	msgBadStateReason = "Please specify a valid state reason."
	// Opening or changing a plain issue in a repository with issues off
	// (believed: GitHub's docs on the 410 these operations document).
	msgIssuesDisabled = "Issues are disabled for this repo"
	// resourceIssue is the 422 errors' resource.
	resourceIssue = "Issue"
)

// lockReasons are lock_reason's values in GitHub's order, as its schema
// error lists them (captured: issues-rest 079).
var lockReasons = []string{"off-topic", "too heated", "resolved", "spam"} //nolint:gochecknoglobals // a constant list

// issueBodyRule is GitHub's answer to an issue write's body where it differs
// from what the generated decoder would do, applied to the raw body before
// it (rest.go's serve). It reports whether it answered, describing the
// answer on the exchange; it may rewrite the body.
//
//   - update: a state that isn't open or closed is ignored (captured:
//     issues-rest 049, {"state":"bogus"} answered 200 and changed nothing),
//     and a state_reason outside its enum is a 422 with its own message
//     (captured: 072);
//   - create and update: a title that is neither a string nor a number is
//     GitHub's schema error (captured: 026);
//   - lock: a lock_reason outside its enum is GitHub's schema error
//     (captured: 079).
func issueBodyRule(x *exchange, r *http.Request) bool {
	if r.Body == nil || (x.op.id != opIssuesCreate && x.op.id != opIssuesUpdate && x.op.id != opIssuesLock) {
		return false
	}
	raw, err := io.ReadAll(r.Body)
	_ = r.Body.Close()
	r.Body = io.NopCloser(bytes.NewReader(raw))
	var fields map[string]json.RawMessage
	if err != nil || json.Unmarshal(raw, &fields) != nil {
		return false // the decoder's own answer (badBody)
	}
	text := func(k string) (string, bool, bool) { // value, a string, present
		v, ok := fields[k]
		if !ok {
			return "", false, false
		}
		var s string
		return s, json.Unmarshal(v, &s) == nil, true
	}
	switch x.op.id {
	case opIssuesLock:
		if s, isString, ok := text("lock_reason"); ok && isString && !slices.Contains(lockReasons, s) {
			x.problem = &problem{status: http.StatusUnprocessableEntity, message: invalidRequest + s + " is not a member of " + rubyInspect(lockReasons) + ".", docs: x.op.docs}
			return true
		}
		return false
	case opIssuesUpdate:
		if s, isString, ok := text("state"); ok && isString && s != stateOpen && s != stateClosed {
			delete(fields, "state")
			b, err := json.Marshal(fields)
			if err != nil {
				return false
			}
			r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(b)), int64(len(b))
		}
		if s, isString, ok := text("state_reason"); ok && isString && !validStateReason(s) {
			x.problem = &problem{status: http.StatusUnprocessableEntity, message: msgBadStateReason, docs: x.op.docs}
			return true
		}
	}
	if v, ok := fields["title"]; ok && !titleShaped(v, x.op.id == opIssuesUpdate) {
		var val any
		_ = json.Unmarshal(v, &val)
		shown := rubyInspect(val)
		x.problem = &problem{status: http.StatusUnprocessableEntity, docs: x.op.docs, message: invalidRequest +
			"No subschema in \"anyOf\" matched.\nFor 'anyOf/0', " + shown + " is not a string.\nFor 'anyOf/1', " + shown + " is not an integer."}
		return true
	}
	return false
}

func validStateReason(s string) bool {
	switch prdomain.StateReason(s) {
	case prdomain.Completed, prdomain.NotPlanned, prdomain.Duplicate, prdomain.Reopened:
		return true
	}
	return false
}

// titleShaped reports whether a title is a string or a whole number (null
// too, where the operation's schema allows it).
func titleShaped(v json.RawMessage, nullable bool) bool {
	var val any
	if json.Unmarshal(v, &val) != nil {
		return false
	}
	switch t := val.(type) {
	case string:
		return true
	case float64:
		return t == float64(int64(t))
	case nil:
		return nullable
	}
	return false
}

// rubyInspect writes a JSON value as GitHub's schema errors show it, Ruby's
// inspect: ["a", "b"], {"k" => "v"}, nil (captured: issues-rest 026 and
// 148).
func rubyInspect(v any) string {
	switch t := v.(type) {
	case nil:
		return "nil"
	case string:
		return strconv.Quote(t) // believed: Ruby's escapes match Go's for what a title holds
	case []string:
		parts := make([]string, len(t))
		for i, s := range t {
			parts[i] = rubyInspect(s)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case []any:
		parts := make([]string, len(t))
		for i, e := range t {
			parts[i] = rubyInspect(e)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		slices.Sort(keys) // believed: Ruby keeps the sent order, which a Go map loses
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = rubyInspect(k) + " => " + rubyInspect(t[k])
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'g', -1, 64)
	}
	return fmt.Sprint(v)
}

// issueError is one entry of an issue write's 422 errors, with GitHub's
// keys in its order, which differs by case (captured: issues-rest 015, 024,
// 025, 040 and 050).
func issueError(message string, value any, withValue bool, field, code string) *obj {
	o := newObj().setIf(message != "", "message", message)
	if withValue {
		o.set("value", value)
	}
	return o.set("resource", resourceIssue).set("field", field).set("code", code)
}

// issueInvalid is the 422 "Validation Failed" with entries.
func (x *exchange) issueInvalid(entries ...*obj) error {
	x.problem = &problem{status: http.StatusUnprocessableEntity, message: msgValidationFailed, docs: x.op.docs, entries: entries}
	return ErrProblem
}

// needRepoAdmin is GitHub's 403 for an issue write the viewer may see but
// not make (captured: charlie retitling bravo's issue, issues-rest 047, and
// locking it, 088).
func (x *exchange) needRepoAdmin() error { return x.fail(http.StatusForbidden, msgNeedRepoAdmin) }

// unrecorded is the answer to a refusal no capture shows GitHub's answer
// to: not implemented, rather than a guess.
func (x *exchange) unrecorded(what string) func() error {
	return func() error { return x.notImplemented("GitHub's answer to " + what) }
}

// plainIssueWriteHidden is the 403 for an installation token without issues
// that writes a plain issue (review fixes for 091): issues/update, lock and
// unlock accept pull_requests=write (optable), which covers a pull request's
// issue facet but not a plain issue, as the reads' plainIssuesHidden, and nor
// does issues=read. Believed, from GitHub's docs on the two permissions (no
// capture has an installation token writing an issue); unreachable while the
// operations table has these writes unmodelled.
func (x *exchange) plainIssueWriteHidden(ctx context.Context, is prproj.Issue) error {
	g := auth.CredentialFrom(ctx).Installation
	if is.Pull == nil && g != nil && !issuesWrite.Permits(g.Permissions) {
		return x.bot()
	}
	return nil
}

// issuesWrite is what an installation token needs to write a plain issue.
var issuesWrite = auth.Permissions{{"issues": "write"}} //nolint:gochecknoglobals // a constant set

// issueWritable is the checks before an issue write on a repository: 410
// for a plain issue's write where issues are off (believed), 403 for an
// archived one (believed, as card 073's writes).
func (x *exchange) issueWritable(r orgproj.Repo, plain bool) error {
	switch {
	case plain && !r.HasIssues:
		return x.fail(http.StatusGone, msgIssuesDisabled)
	case r.Archived:
		return x.fail(http.StatusForbidden, msgArchived)
	}
	return nil
}

// labelNames are a body's labels by name, each once (in any case, the first
// spelling kept; believed), in the order sent. A label given as an object
// without a name is not implemented (GitHub's description has id too).
func labelNames[T any](x *exchange, items []T, name func(T) (string, bool)) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, it := range items {
		n, ok := name(it)
		if !ok {
			return nil, x.notImplemented("a label given without its name")
		}
		if !seen[orgdomain.Fold(n)] {
			seen[orgdomain.Fold(n)] = true
			out = append(out, n)
		}
	}
	return out, nil
}

// distinct is logins each once, in any case, in the order sent.
func distinct(logins []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, l := range logins {
		if !seen[orgdomain.Fold(l)] {
			seen[orgdomain.Fold(l)] = true
			out = append(out, l)
		}
	}
	return out
}

// newLabels are the causes that create the labels a body names that the
// repository doesn't have: GitHub makes them, grey and without a
// description (captured: issues-rest 015's "cap-new-a" is in the list at
// 162, colour ededed, though the create it came with was refused).
func (s *service) newLabels(ctx context.Context, x *exchange, v auth.Viewer, repo string, names []string) ([]cause, error) {
	var out []cause
	for _, n := range names {
		_, err := s.pulls.RepoLabel(ctx, v, repo, n)
		switch {
		case errors.Is(err, prproj.ErrNotFound):
			out = append(out, cause{
				payload:  prdomain.LabelCreated{Repo: repo, Name: n, Color: prdomain.DefaultLabelColor},
				refusals: refusals{invalid: x.unrecorded("a label name it refuses"), notAllowed: x.unrecorded("a label made by someone who can't create one")},
			})
		case err != nil:
			return nil, fmt.Errorf("label: %w", err)
		}
	}
	return out, nil
}

// milestoneNumber is a body's milestone as a number, false if it is a
// string that isn't one.
func milestoneNumber(isString bool, s string, n int) (int, bool) {
	if !isString {
		return n, true
	}
	m, ok := wholeNumber(s)
	return int(m), ok
}

// checkMilestone is GitHub's 422 for a milestone number the repository
// doesn't have (captured: issues-rest 025 and 051).
func (s *service) checkMilestone(ctx context.Context, x *exchange, v auth.Viewer, repo string, number int, ok bool, sent any) error {
	if ok {
		found, err := s.pulls.HasMilestone(ctx, v, repo, int64(number))
		if err != nil {
			return fmt.Errorf("milestone: %w", err)
		}
		if found {
			return nil
		}
	}
	return x.issueInvalid(issueError("", sent, true, "milestone", codeInvalid))
}

// IssuesCreate is POST /repos/{owner}/{repo}/issues: anyone who can read the
// repository opens a plain issue (captured: bravo, charlie, admin), and
// someone with triage may give it labels (made on the fly where the
// repository lacks one), assignees, a milestone and a type, which GitHub
// drops for anyone else (captured: charlie's had none; triage believed, as
// docs/domain-issues.md). It answers 201 with the issue and its Location.
func (s *service) IssuesCreate(ctx context.Context, req *oas.IssuesCreateReq, params oas.IssuesCreateParams) (oas.IssuesCreateRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	if err := x.issueWritable(r, true); err != nil {
		return nil, err
	}
	for _, f := range sent(sentIf("status", req.Status.Set), sentIf("issue_field_values", len(req.IssueFieldValues) > 0),
		sentIf("parent_issue_id", req.ParentIssueID.Set), sentIf("assignee in "+string(Version20260310), x.version != Version20221128 && req.Assignee.Set)) {
		return nil, x.notImplemented(f)
	}
	title := req.Title.String
	if req.Title.Type == oas.IntIssuesCreateReqTitle {
		title = strconv.Itoa(req.Title.Int)
	}
	if title == "" {
		return nil, x.issueInvalid(issueError("title can't be blank", nil, true, "title", codeInvalid))
	}
	open := prdomain.IssueOpened{Repo: r.FullName(), Title: title, Body: req.Body.Or("")}
	causes := make([]cause, 0, 1)
	if r.Permission.AtLeast(orgdomain.Triage) {
		if causes, err = s.createFacets(ctx, x, v, r, req, &open); err != nil {
			return nil, err
		}
	}
	// The new labels are made with the issue, and kept when the assignees
	// refuse it (captured: issues-rest 015).
	if err := s.checkAssignees(ctx, x, r, open.Assignees, true); err != nil {
		if _, werr := s.commandAll(x, v, causes); werr != nil {
			return nil, werr
		}
		return nil, err
	}
	if err := s.mayAssign(ctx, x, v, r, open.Assignees); err != nil {
		return nil, err
	}
	causes = append(causes, cause{payload: open, refusals: refusals{
		notAllowed: x.needRepoAdmin,
		invalid:    x.unrecorded("an issue it refuses"),
		reference:  x.unrecorded("an issue type, label or assignee it doesn't have"),
		// The repository's owner blocked the viewer (review fixes for 091;
		// no capture blocked anyone).
		blocked: x.unrecorded("a blocked user opening an issue"),
	}})
	evs, err := s.commandAll(x, v, causes)
	if err != nil {
		return nil, err
	}
	return s.newIssue(ctx, x, v, evs[len(evs)-1].Seq)
}

// newIssue is the 201 of the issue the event seq opened: it, and its Location.
func (s *service) newIssue(ctx context.Context, x *exchange, v auth.Viewer, seq int64) (*oas.IssueHeaders, error) {
	is, err := s.pulls.IssueByID(ctx, v, ids.Child(seq, 1))
	if err != nil {
		return nil, fmt.Errorf("the new issue: %w", err)
	}
	o, err := s.issueObj(ctx, x, v, is)
	if err != nil {
		return nil, err
	}
	out := oas.IssueHeaders{Location: oas.NewOptString(x.issueAPI(is.IssueRef))}
	if err := decodeInto(o, &out.Response); err != nil {
		return nil, err
	}
	return &out, nil
}

// createFacets puts a create body's labels, assignees, milestone and type
// in the event, and returns the causes that make its new labels.
func (s *service) createFacets(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, req *oas.IssuesCreateReq, open *prdomain.IssueOpened) ([]cause, error) {
	labels, err := labelNames(x, req.Labels, func(l oas.IssuesCreateReqLabelsItem) (string, bool) {
		if l.Type == oas.StringIssuesCreateReqLabelsItem {
			return l.String, true
		}
		return l.IssuesCreateReqLabelsItem1.Name.Get()
	})
	if err != nil {
		return nil, err
	}
	open.Labels = labels
	assignees := req.Assignees
	if a, ok := req.Assignee.Get(); ok && a != "" && len(assignees) == 0 {
		assignees = []string{a}
	}
	open.Assignees = distinct(assignees)
	if m, ok := req.Milestone.Get(); ok {
		n, isNumber := milestoneNumber(m.Type == oas.StringIssuesCreateReqMilestone, m.String, m.Int)
		var shown any = m.Int
		if m.Type == oas.StringIssuesCreateReqMilestone {
			shown = m.String
		}
		if err := s.checkMilestone(ctx, x, v, r.FullName(), n, isNumber, shown); err != nil {
			return nil, err
		}
		open.Milestone = n
	}
	if t, ok := req.Type.Get(); ok {
		open.Type = t
	}
	return s.newLabels(ctx, x, v, r.FullName(), labels)
}

// checkAssignees is GitHub's 422 for assignees who can't be assigned
// (prdomain's rule, read from the projection: Reader.Unassignable). A
// create names them in a message, with the list as the value (captured:
// issues-rest 015); an update gives the first login alone as the value
// (captured: 040).
func (s *service) checkAssignees(ctx context.Context, x *exchange, r orgproj.Repo, logins []string, create bool) error {
	if len(logins) == 0 {
		return nil
	}
	bad, err := s.pulls.Unassignable(ctx, r.ID, logins)
	if err != nil {
		return fmt.Errorf("assignable: %w", err)
	}
	switch {
	case len(bad) == 0:
		return nil
	case create:
		return x.issueInvalid(issueError("assignees "+strings.Join(bad, ", ")+" cannot be assigned to this issue", bad, true, "assignees", codeInvalid))
	}
	return x.issueInvalid(issueError("", bad[0], true, "assignees", codeInvalid))
}

// issueUpdate is a PATCH body as the causes it makes, worked out against
// the issue as it is: a field at its current value causes nothing, so a
// client restating the issue appends nothing and bumps nothing (captured:
// issues-rest 036, the same body again, and 049). GitHub's one PATCH is one
// event per cause in the twin, appended together: edit, type, milestone,
// labels, assignees, then the state. causes are a plain issue's, and a pull
// request's facets alone (pullwrite.Update makes the rest).
type issueUpdate struct {
	s      *service
	x      *exchange
	v      auth.Viewer
	is     prproj.Issue
	req    oas.IssuesUpdateReq
	causes []cause
}

func (u *issueUpdate) add(p eventlog.Payload, r refusals) {
	u.causes = append(u.causes, cause{payload: p, refusals: r})
}

func (u *issueUpdate) plain() bool { return u.is.Pull == nil }

func (u *issueUpdate) repo() string { return u.is.Repository.FullName() }

// IssuesUpdate is PATCH /repos/{owner}/{repo}/issues/{issue_number}: a plain
// issue's or a pull request's title, body, state, labels, assignees,
// milestone and (a plain issue's) type. The author, or someone with write,
// edits; the author or triage closes and reopens; triage sets the facets,
// which GitHub drops for anyone else (its docs; captured for the 403s:
// issues-rest 047). It answers 200 with the issue.
func (s *service) IssuesUpdate(ctx context.Context, req oas.OptIssuesUpdateReq, params oas.IssuesUpdateParams) (oas.IssuesUpdateRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	is, err := s.issue(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
	if err != nil {
		return nil, err
	}
	u := &issueUpdate{s: s, x: x, v: v, is: is, req: req.Value}
	if err := x.issueWritable(is.Repository, u.plain()); err != nil {
		return nil, err
	}
	if err := x.plainIssueWriteHidden(ctx, is); err != nil {
		return nil, err
	}
	b := u.req
	if err := s.mayUpdate(ctx, x, v, is.Repository, is.Author.Login, b.Title.Set || b.Body.Set, blocks.Issue(is)); err != nil {
		return nil, err
	}
	for _, f := range sent(sentIf("status", b.Status.Set), sentIf("issue_field_values", len(b.IssueFieldValues) > 0),
		sentIf("duplicate_issue_id", b.DuplicateIssueID.Set), sentIf("title: null", b.Title.Set && b.Title.Null),
		sentIf("assignee in "+string(Version20260310), x.version != Version20221128 && b.Assignee.Set)) {
		return nil, x.notImplemented(f)
	}
	title, err := u.title()
	if err != nil {
		return nil, err
	}
	write := u.updateIssue
	if !u.plain() {
		write = u.updatePull
	}
	evs, err := write(ctx, title)
	if err != nil {
		return nil, err
	}
	if len(evs) > 0 {
		if is, err = s.issue(ctx, x, v, params.Owner, params.Repo, params.IssueNumber); err != nil {
			return nil, err
		}
	}
	o, err := s.issueObj(ctx, x, v, is)
	if err != nil {
		return nil, err
	}
	var out oas.IssuesUpdateOK
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// mayUpdate refuses an update of an issue or a pull request by someone blocked, where it is
// theirs or they have a role to update it with (notBlocked): anyone else is refused, or
// ignored, as they are without a block. writer wrote it, and edits says the update is of
// what they wrote, which an author's block is about too.
func (s *service) mayUpdate(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, writer string, edits bool, author blocks.Blocker) error {
	perm := r.Permission
	if !strings.EqualFold(writer, string(v)) && !perm.AtLeast(orgdomain.Triage) {
		return nil
	}
	if !edits || !perm.AtLeast(orgdomain.Write) {
		author = blocks.Blocker{}
	}
	return s.notBlocked(ctx, x, v, r, author)
}

// mayAssign refuses to assign logins, none of them assigned now, by someone one of them has
// blocked (notBlocked), before anything of the write is appended. The viewer has the role to.
func (s *service) mayAssign(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, logins []string) error {
	if len(logins) == 0 {
		return nil
	}
	accounts, err := s.byUserID(ctx, logins)
	if err != nil {
		return err
	}
	by := make([]blocks.Blocker, len(accounts))
	for i, a := range accounts {
		by[i] = blocks.Assignee(a)
	}
	return s.notBlocked(ctx, x, v, r, by...)
}

// title is the title asked for, nil for none. An empty one is GitHub's 422 (captured:
// issues-rest 050).
func (u *issueUpdate) title() (*string, error) {
	t, ok := u.req.Title.Get()
	if !ok {
		return nil, nil //nolint:nilnil // no title asked for
	}
	s := t.String
	if t.Type == oas.IntIssuesUpdateReqTitle {
		s = strconv.Itoa(t.Int)
	}
	if s == "" {
		return nil, u.x.issueInvalid(issueError("", nil, false, "title", "missing_field"))
	}
	return &s, nil
}

// updateIssue updates a plain issue.
func (u *issueUpdate) updateIssue(ctx context.Context, title *string) ([]eventlog.Event, error) {
	u.edit(title)
	if err := u.facets(ctx); err != nil {
		return nil, err
	}
	u.state()
	return u.s.commandAll(u.x, u.v, u.causes)
}

// updatePull updates a pull request (pullwrite.Update, as pulls/update). Its state_reason
// is ignored (believed).
func (u *issueUpdate) updatePull(ctx context.Context, title *string) ([]eventlog.Event, error) {
	ask := pullwrite.PullUpdate{Title: title, Facets: func() ([]eventlog.Payload, error) {
		err := u.facets(ctx)
		ps := make([]eventlog.Payload, len(u.causes))
		for i, c := range u.causes {
			ps[i] = c.payload
		}
		return ps, err
	}}
	if u.req.Body.Set {
		ask.Body = &u.req.Body.Value // "" for null
	}
	if st, ok := u.req.State.Get(); ok {
		ask.State = prdomain.State(st)
	}
	out, err := pullwrite.Update(*u.is.Pull, ask, u.s.appender(u.x, u.v))
	if err != nil || out.Result == pullwrite.Updated {
		return out.Events, err //nolint:wrapcheck // the append function's answer, or a facet's
	}
	return nil, u.pullRefusal(out)
}

// pullRefusal is the answer to an update of a pull request that wasn't made.
func (u *issueUpdate) pullRefusal(out pullwrite.UpdateOutcome) error {
	var rf refusals
	switch out.Result {
	case pullwrite.UpdateEditRefused:
		rf = u.editRefusals()
	case pullwrite.UpdateFacetRefused:
		rf = u.causes[out.Facet].refusals
	case pullwrite.UpdateCloseRefused:
		rf = u.stateRefusals()
	case pullwrite.UpdateReopenRefused:
		rf = u.stateRefusals()
		rf.notAllowed = u.x.unrecorded("reopening a pull request it can't reopen")
		rf.invalid = u.x.unrecorded(pullwrite.ReopenInvalid)
		rf.exists = u.x.unrecorded("reopening a pull request another open one duplicates")
	case pullwrite.Updated, pullwrite.UpdateBaseUnsupported, pullwrite.UpdateMaintainersUnsupported, pullwrite.UpdateBaseRefused: // it asks for neither
	}
	return u.x.domainRefused(rf, out.Refusal)
}

// edit is a plain issue's title and body: issue_edited.
func (u *issueUpdate) edit(title *string) {
	b, is := u.req, u.is
	if title != nil && *title == is.Title {
		title = nil
	}
	var body *string
	if b.Body.Set {
		s := b.Body.Value // "" for null
		if cur := deref(is.Body); s != cur {
			body = &s
		}
	}
	if title != nil || body != nil {
		u.add(prdomain.IssueEdited{Repo: u.repo(), Number: is.Number, Title: title, Body: body}, u.editRefusals())
	}
}

func (u *issueUpdate) editRefusals() refusals {
	return refusals{notAllowed: u.x.needRepoAdmin, invalid: u.x.unrecorded("an edit it refuses")}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// facets are the type, milestone, labels and assignees, which GitHub drops for a viewer
// without triage.
func (u *issueUpdate) facets(ctx context.Context) error {
	if !u.is.Repository.Permission.AtLeast(orgdomain.Triage) {
		return nil
	}
	if err := u.issueType(ctx); err != nil {
		return err
	}
	if err := u.milestone(ctx); err != nil {
		return err
	}
	if err := u.labels(ctx); err != nil {
		return err
	}
	return u.assignees(ctx)
}

// issueType is the type, by name or null (captured: issues-rest 259 and
// 263); an object's value is the same. A pull request has none (believed),
// and a name the owner has no enabled type of is not implemented (GitHub's
// answer wasn't recorded).
func (u *issueUpdate) issueType(ctx context.Context) error {
	t, ok := u.req.Type.Get()
	if !u.req.Type.Set {
		return nil
	}
	name := ""
	if ok {
		name = t.String
		if t.Type != oas.StringIssuesUpdateReqType {
			name = t.IssuesUpdateReqType1.Value.Or("")
			if t.IssuesUpdateReqType1.Suggest.Or(false) {
				return u.x.notImplemented("a suggested type")
			}
		}
	}
	if !u.plain() {
		if name == "" {
			return nil
		}
		return u.x.notImplemented("an issue type on a pull request")
	}
	current := ""
	if u.is.TypeID != 0 {
		cur, err := u.s.reader.IssueTypeByID(ctx, u.is.Repository.Owner.ID, u.is.TypeID)
		if err != nil {
			return fmt.Errorf("issue type: %w", err)
		}
		current = cur.Name
	}
	if orgdomain.Fold(name) == orgdomain.Fold(current) {
		return nil
	}
	u.add(prdomain.IssueTypeChanged{Repo: u.repo(), Number: u.is.Number, Type: name}, refusals{
		reference: u.x.unrecorded("an issue type the owner doesn't have"),
		invalid:   u.x.unrecorded("a disabled issue type"),
	})
	return nil
}

// milestone is the milestone by number, or null to take it out (captured:
// issues-rest 042 and 044, pr-bumps 069 and 077); a number the repository
// has no milestone of is a 422 (captured: 051).
func (u *issueUpdate) milestone(ctx context.Context) error {
	m := u.req.Milestone
	if !m.Set {
		return nil
	}
	if m.Null {
		if u.is.Milestone != nil {
			u.add(prdomain.IssueDemilestoned{Repo: u.repo(), Number: u.is.Number}, refusals{})
		}
		return nil
	}
	isString := m.Value.Type == oas.StringIssuesUpdateReqMilestone
	n, ok := milestoneNumber(isString, m.Value.String, m.Value.Int)
	var shown any = m.Value.Int
	if isString {
		shown = m.Value.String
	}
	if err := u.s.checkMilestone(ctx, u.x, u.v, u.repo(), n, ok, shown); err != nil {
		return err
	}
	if u.is.Milestone != nil && u.is.Milestone.Number == n {
		return nil
	}
	u.add(prdomain.IssueMilestoned{Repo: u.repo(), Number: u.is.Number, Milestone: n}, refusals{})
	return nil
}

// labels replaces the issue's labels with the body's, making those the
// repository lacks (as a create does; believed for an update): the ones
// taken off, then the ones put on (captured: issues-rest 038).
func (u *issueUpdate) labels(ctx context.Context) error {
	if u.req.Labels == nil {
		return nil
	}
	want, err := labelNames(u.x, u.req.Labels, func(l oas.IssuesUpdateReqLabelsItem) (string, bool) {
		if l.Type == oas.StringIssuesUpdateReqLabelsItem {
			return l.String, true
		}
		if l.IssuesUpdateReqLabelsItem1.Suggest.Or(false) {
			return "", false
		}
		return l.IssuesUpdateReqLabelsItem1.Name.Get()
	})
	if err != nil {
		return err
	}
	page, err := u.s.pulls.Labels(ctx, u.v, u.is.ID, prproj.LabelsByCreated, false, childPage())
	if err != nil {
		return fmt.Errorf("labels: %w", err)
	}
	have := map[string]bool{}
	for _, l := range page.Items {
		have[orgdomain.Fold(l.Name)] = true
	}
	wanted := map[string]bool{}
	for _, n := range want {
		wanted[orgdomain.Fold(n)] = true
	}
	for _, l := range page.Items {
		if !wanted[orgdomain.Fold(l.Name)] {
			u.add(prdomain.IssueUnlabeled{Repo: u.repo(), Number: u.is.Number, Label: l.Name}, refusals{})
		}
	}
	made, err := u.s.newLabels(ctx, u.x, u.v, u.repo(), want)
	if err != nil {
		return err
	}
	u.causes = append(u.causes, made...)
	for _, n := range want {
		if !have[orgdomain.Fold(n)] {
			u.add(prdomain.IssueLabeled{Repo: u.repo(), Number: u.is.Number, Label: n}, refusals{})
		}
	}
	return nil
}

// assignees replaces the issue's assignees with the body's (or, in
// 2022-11-28, the deprecated assignee's one, or none for null): each must be
// assignable, or the PATCH is a 422 (captured: issues-rest 040).
func (u *issueUpdate) assignees(ctx context.Context) error {
	want, ok, err := u.wantedAssignees()
	if err != nil || !ok {
		return err
	}
	page, err := u.s.pulls.Assignees(ctx, u.v, u.is.ID, childPage())
	if err != nil {
		return fmt.Errorf("assignees: %w", err)
	}
	have := map[string]bool{}
	for _, a := range page.Items {
		have[orgdomain.Fold(a.Login)] = true
	}
	var added []string
	for _, l := range want {
		if !have[orgdomain.Fold(l)] {
			added = append(added, l)
		}
	}
	if err := u.s.checkAssignees(ctx, u.x, u.is.Repository, added, false); err != nil {
		return err
	}
	if err := u.s.mayAssign(ctx, u.x, u.v, u.is.Repository, added); err != nil {
		return err
	}
	wanted := map[string]bool{}
	for _, l := range want {
		wanted[orgdomain.Fold(l)] = true
	}
	for _, a := range page.Items {
		if !wanted[orgdomain.Fold(a.Login)] {
			u.add(prdomain.IssueUnassigned{Repo: u.repo(), Number: u.is.Number, User: a.Login}, refusals{})
		}
	}
	for _, l := range added {
		u.add(prdomain.IssueAssigned{Repo: u.repo(), Number: u.is.Number, User: l}, refusals{})
	}
	return nil
}

// wantedAssignees are the assignees the body asks for, each once, and
// whether it asks at all.
func (u *issueUpdate) wantedAssignees() ([]string, bool, error) {
	b := u.req
	if b.Assignees == nil {
		if !b.Assignee.Set {
			return nil, false, nil
		}
		if a := b.Assignee.Value; !b.Assignee.Null && a != "" {
			return []string{a}, true, nil
		}
		return []string{}, true, nil
	}
	want := []string{}
	for _, a := range b.Assignees {
		login := a.String
		if a.Type != oas.StringIssuesUpdateReqAssigneesItem {
			if a.IssuesUpdateReqAssigneesItem1.Suggest.Or(false) {
				return nil, false, u.x.notImplemented("a suggested assignee")
			}
			var ok bool
			if login, ok = a.IssuesUpdateReqAssigneesItem1.Login.Get(); !ok {
				return nil, false, u.x.notImplemented("an assignee given without a login")
			}
		}
		want = append(want, login)
	}
	if d := distinct(want); d != nil {
		want = d
	}
	return want, true, nil
}

// state closes or reopens a plain issue, with its state_reason (completed
// when none is given, captured: issues-rest 054). Closing a closed one with
// another reason changes the reason (captured: 063); state_reason without
// state changes nothing (GitHub's description: "Ignored unless state is
// changed").
func (u *issueUpdate) state() {
	st, ok := u.req.State.Get()
	if !ok {
		return
	}
	is, r := u.is, u.stateRefusals()
	var reason prdomain.StateReason
	if r, ok := u.req.StateReason.Get(); ok {
		reason = prdomain.StateReason(r)
	}
	switch {
	case st == oas.IssuesUpdateReqStateClosed && is.State == prdomain.Open:
		u.add(prdomain.IssueClosed{Repo: u.repo(), Number: is.Number, Reason: reason}, r)
	case st == oas.IssuesUpdateReqStateClosed && reason != "" && reason != is.StateReason:
		u.add(prdomain.IssueReasonChanged{Repo: u.repo(), Number: is.Number, Reason: reason}, r)
	case st == oas.IssuesUpdateReqStateOpen && is.State == prdomain.Closed:
		u.add(prdomain.IssueReopened{Repo: u.repo(), Number: is.Number}, r)
	}
}

func (u *issueUpdate) stateRefusals() refusals {
	return refusals{
		notAllowed: u.x.needRepoAdmin,
		invalid:    func() error { return u.x.fail(http.StatusUnprocessableEntity, msgBadStateReason) },
		reference:  u.x.unrecorded("a duplicate it can't find"),
	}
}

// IssuesLock is PUT /repos/{owner}/{repo}/issues/{issue_number}/lock, for
// someone with write (captured: admin and bravo; charlie's 403, issues-rest
// 088), with or without a reason. A locked conversation stays locked with
// its first reason, and the answer is still 204 (captured: 080). It works on
// a pull request too (captured: pr-bumps 133).
func (s *service) IssuesLock(ctx context.Context, req oas.OptNilIssuesLockReq, params oas.IssuesLockParams) (oas.IssuesLockRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	is, err := s.lockable(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
	if err != nil || is.Locked {
		return &oas.IssuesLockNoContent{}, err
	}
	var reason prdomain.LockReason
	if r, ok := req.Value.LockReason.Get(); ok && req.Set && !req.Null {
		reason = prdomain.LockReason(r)
	}
	err = s.command(x, v, prdomain.IssueLocked{Repo: is.Repository.FullName(), Number: is.Number, Reason: reason},
		refusals{notAllowed: x.needRepoAdmin, invalid: x.unrecorded("a lock it refuses")})
	if err != nil {
		return nil, err
	}
	return &oas.IssuesLockNoContent{}, nil
}

// IssuesUnlock is DELETE /repos/{owner}/{repo}/issues/{issue_number}/lock:
// 204, also when it isn't locked (captured: issues-rest 084).
func (s *service) IssuesUnlock(ctx context.Context, params oas.IssuesUnlockParams) (oas.IssuesUnlockRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	is, err := s.lockable(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
	if err != nil || !is.Locked {
		return &oas.IssuesUnlockNoContent{}, err
	}
	err = s.command(x, v, prdomain.IssueUnlocked{Repo: is.Repository.FullName(), Number: is.Number},
		refusals{notAllowed: x.needRepoAdmin, invalid: x.unrecorded("an unlock it refuses")})
	if err != nil {
		return nil, err
	}
	return &oas.IssuesUnlockNoContent{}, nil
}

// lockable is the issue a lock or unlock names, for someone with write:
// 404 for one the viewer can't see (captured: issues-rest 090), 403 for one
// they may see but not lock (captured: 088), before whether it is locked.
func (s *service) lockable(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string, number int) (prproj.Issue, error) {
	is, err := s.issue(ctx, x, v, owner, repo, number)
	if err != nil {
		return prproj.Issue{}, err
	}
	if err := x.issueWritable(is.Repository, is.Pull == nil); err != nil {
		return prproj.Issue{}, err
	}
	if err := x.plainIssueWriteHidden(ctx, is); err != nil {
		return prproj.Issue{}, err
	}
	if !is.Repository.Permission.AtLeast(orgdomain.Write) {
		return prproj.Issue{}, x.needRepoAdmin()
	}
	return is, nil
}
