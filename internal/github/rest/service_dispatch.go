package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"

	"github.com/go-faster/jx"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Dispatches (card 338, docs/actions.md#dispatches). Which refusals there are and their words
// are the domain's (prdomain.ErrDispatchRefused): nothing is captured.

// ActionsCreateWorkflowDispatch is POST
// /repos/{owner}/{repo}/actions/workflows/{workflow_id}/dispatches, by ID or file: 204, or
// 200 with the run if return_run_details asks, as 2026-03-10 always answers.
func (s *service) ActionsCreateWorkflowDispatch(ctx context.Context, req jx.Raw, p oas.ActionsCreateWorkflowDispatchParams) (oas.ActionsCreateWorkflowDispatchRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.actionsWriteRepo(ctx, x, v, p.Owner, p.Repo, func(orgdb.Repo) scopeCheck { return x.requireAccepted })
	if err != nil {
		return nil, err
	}
	if err := s.actionsOn(ctx, x, r); err != nil {
		return nil, err
	}
	w, err := s.workflow(ctx, x, v, r, p.WorkflowID)
	switch {
	case err != nil:
		return nil, err
	case w.DeletedAt != nil:
		return nil, x.notImplemented("dispatching " + w.Path + ", a workflow whose file has gone from the default branch (docs/actions.md, open question A31)")
	}
	var body struct {
		Ref              string                     `json:"ref"`
		Inputs           map[string]json.RawMessage `json:"inputs"`
		ReturnRunDetails bool                       `json:"return_run_details"`
	}
	if err := x.dispatchBody(req, &body, "ref"); err != nil {
		return nil, err
	}
	refs, err := s.gitRefs(ctx, x, v, r.FullName())
	if err != nil {
		return nil, err
	}
	dispatched := prdomain.WorkflowDispatched{
		Repo: r.FullName(), Path: w.Path, Ref: wholeRef(refs, body.Ref), ReturnRunDetails: body.ReturnRunDetails || x.version == Version20260310,
	}
	if len(body.Inputs) > 0 {
		dispatched.Inputs = make(map[string]string, len(body.Inputs))
	}
	for name, raw := range body.Inputs {
		text, ok := inputText(raw)
		if !ok {
			return nil, x.notImplemented(fmt.Sprintf("the input %q sent as %s, not as a text (docs/actions.md, open question A71)", name, raw))
		}
		dispatched.Inputs[name] = text
	}
	wr, err := s.commandWrite(x, v, dispatched, x.dispatchRefusals(x.needRepoAdmin))
	if err != nil {
		return nil, err
	}
	if !dispatched.ReturnRunDetails {
		return &oas.ActionsCreateWorkflowDispatchNoContent{}, nil
	}
	// The run is the next write, which the twin makes at once.
	suite, err := s.pulls.WorkflowRunSuite(ctx, v, r.ID, ids.Child(wr.Seq+1, 2))
	if err != nil {
		return nil, fmt.Errorf("dispatched run: %w", err)
	}
	run := suite.WorkflowRun.ID
	return represented[oas.WorkflowDispatchResponse](newObj().set("workflow_run_id", run).set("run_url", x.workflowRunURL(r.FullName(), run)).
		set("html_url", webURL+r.FullName()+"/actions/runs/"+strconv.FormatInt(run, 10)), nil)
}

// ReposCreateDispatchEvent is POST /repos/{owner}/{repo}/dispatches: 204, whether anything
// listens or not. Who can't write has the 404 that the description lists and no 403
// (believed).
func (s *service) ReposCreateDispatchEvent(ctx context.Context, req jx.Raw, p oas.ReposCreateDispatchEventParams) (oas.ReposCreateDispatchEventRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	r, err := s.repo(ctx, x, v, p.Owner, p.Repo)
	if err != nil {
		return nil, err
	}
	if x.cred.Installation == nil {
		if !r.Permission.AtLeast(orgdomain.Write) {
			return nil, x.notFound()
		}
		if err := x.requireAccepted(x.notFound); err != nil {
			return nil, err
		}
	}
	if r.Archived {
		return nil, x.fail(http.StatusForbidden, msgArchived)
	}
	var body struct {
		EventType     string                     `json:"event_type"`
		ClientPayload map[string]json.RawMessage `json:"client_payload"`
	}
	if err := x.dispatchBody(req, &body, "event_type"); err != nil {
		return nil, err
	}
	dispatched := prdomain.RepositoryDispatched{Repo: r.FullName(), Type: body.EventType}
	if body.ClientPayload != nil {
		var sent struct {
			ClientPayload json.RawMessage `json:"client_payload"`
		}
		var compact bytes.Buffer
		if err := json.Unmarshal(req, &sent); err != nil {
			return nil, fmt.Errorf("client_payload: %w", err)
		}
		if err := json.Compact(&compact, sent.ClientPayload); err != nil {
			return nil, fmt.Errorf("client_payload: %w", err)
		}
		dispatched.ClientPayload = compact.Bytes()
	}
	if err := s.command(x, v, dispatched, x.dispatchRefusals(x.notFound)); err != nil {
		return nil, err
	}
	return &oas.ReposCreateDispatchEventNoContent{}, nil
}

func (x *exchange) dispatchRefusals(forbidden func() error) refusals {
	return refusals{
		notAllowed: forbidden,
		reference:  x.notFound,
		cases: []refusalCase{
			{err: prdomain.ErrDispatchUnmodelled, detail: func(err error) error { return x.notImplemented(prdomain.DispatchCase(err)) }},
			{err: prdomain.ErrDispatchRefused, detail: func(err error) error {
				return x.fail(http.StatusUnprocessableEntity, prdomain.DispatchRefusal(err))
			}},
			{err: write.ErrInvalid, detail: func(err error) error { return x.notImplemented(err.Error()) }},
		},
	}
}

// dispatchBody reads a dispatch's body into a struct, and refuses one without the field that
// is required. A null isn't among what the descriptions allow, and its answer isn't known.
func (x *exchange) dispatchBody(raw jx.Raw, into any, required string) error {
	var fields map[string]json.RawMessage
	if msg := typeMismatch(json.RawMessage(raw), reflect.TypeOf(into), ""); msg != "" {
		return x.fail(http.StatusUnprocessableEntity, invalidRequest+msg)
	}
	if err := json.Unmarshal(raw, &fields); err != nil {
		return x.fail(http.StatusBadRequest, problemsParsingJSON)
	}
	for _, f := range reflect.VisibleFields(reflect.TypeOf(into).Elem()) {
		if name := f.Tag.Get("json"); isNull(fields[name]) {
			return x.notImplemented("GitHub's answer to a null for " + name)
		}
	}
	if _, ok := fields[required]; !ok {
		return x.fail(http.StatusUnprocessableEntity, fmt.Sprintf("%s%q wasn't supplied.", invalidRequest, required))
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("dispatch: %w", err)
	}
	return nil
}

func isNull(raw json.RawMessage) bool {
	var v any
	return len(raw) > 0 && json.Unmarshal(raw, &v) == nil && v == nil
}

// wholeRef is the full name of a branch or tag asked for by either name, a branch before a
// tag of the same name (believed). One there isn't stays as it was asked for.
func wholeRef(refs prdb.GitRefs, asked string) string {
	for _, name := range []string{asked, gitmodel.HeadsPrefix + asked, gitmodel.TagsPrefix + asked} {
		if slices.ContainsFunc(refs.Refs, func(g prdb.GitRef) bool { return g.Name == name }) {
			return name
		}
	}
	return asked
}

// inputText is an input's value as a text, which every one is to its workflow: what was sent
// as a text, a boolean or a number whose text is no question. A list, a map or null isn't.
func inputText(raw json.RawMessage) (string, bool) {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return "", false
	}
	switch v := v.(type) {
	case string:
		return v, true
	case bool:
		return strconv.FormatBool(v), true
	case float64:
		text := strconv.FormatFloat(v, 'f', -1, 64)
		return text, text == string(bytes.TrimSpace(raw))
	}
	return "", false
}
