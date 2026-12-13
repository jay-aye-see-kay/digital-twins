package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-faster/jx"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// A repository's labels made, changed and deleted, and an issue's labels
// added, set, removed and cleared (card 095, docs/domain-issues.md#labels-and-milestones),
// on a plain issue or a pull request, as command handlers (write.go).
// Captured in issues-rest (both versions: 007 and 008, 136 to 166), pr-bumps
// and new-repos.

const (
	resourceLabel = "Label"
	// codeAlreadyExists is the 422 error code for a name that is taken.
	codeAlreadyExists = "already_exists"
	// msgNoSuchLabel is the 404 for taking a label off an issue that
	// doesn't have it (captured: issues-rest 141, for a label the repository
	// doesn't have either).
	msgNoSuchLabel = "Label does not exist"
)

// labelInvalid is GitHub's 422 for a label's field (captured: a colour that
// isn't hex, and a name that is taken).
func (x *exchange) labelInvalid(code, field string) error {
	return x.validationFailed(msgValidationFailed, fieldError{Resource: resourceLabel, Code: code, Field: field})
}

// labelRepo is the repository a label or milestone write is on, for a viewer
// who may change what the repository defines: someone with triage. A viewer
// who can see the repository but may not is refused with the same 404 as for
// none (captured: charlie, outside, on a public repository, on both
// resources' creates; the other writes are believed the same). An archived
// repository is read-only (believed, as card 073's writes).
func (s *service) labelRepo(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string) (orgproj.Repo, error) {
	if err := s.writeGate(x, v); err != nil {
		return orgproj.Repo{}, err
	}
	r, err := s.repo(ctx, x, v, owner, repo)
	if err != nil {
		return orgproj.Repo{}, err
	}
	if !r.Permission.AtLeast(orgdomain.Triage) {
		return orgproj.Repo{}, x.notFound()
	}
	if r.Archived {
		return orgproj.Repo{}, x.fail(http.StatusForbidden, msgArchived)
	}
	return r, nil
}

// labelRead is a label as the viewer sees it, for the answer to a write.
func (s *service) labelRead(ctx context.Context, x *exchange, v auth.Viewer, repo, name string) (oas.Label, error) {
	l, err := s.pulls.RepoLabel(ctx, v, repo, name)
	if err != nil {
		return oas.Label{}, fmt.Errorf("the written label: %w", err)
	}
	var out oas.Label
	return out, decodeInto(x.labelObj(l), &out)
}

// IssuesCreateLabel is POST /repos/{owner}/{repo}/labels: someone with
// triage (charlie, a reader, 404). 201 with the label and its Location; a
// name that is taken (in any case) is 422 already_exists on name, a colour
// that isn't six hex digits 422 invalid on color (captured). A label with no
// colour is not implemented: every recorded create sent one, and GitHub's
// default for none wasn't captured.
func (s *service) IssuesCreateLabel(ctx context.Context, req *oas.IssuesCreateLabelReq, params oas.IssuesCreateLabelParams) (oas.IssuesCreateLabelRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.labelRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	color, ok := req.Color.Get()
	if !ok {
		return nil, x.notImplemented("a label created without a colour")
	}
	if !prdomain.ValidLabelColor(color) {
		return nil, x.labelInvalid(codeInvalid, "color")
	}
	err = s.command(x, v, prdomain.LabelCreated{Repo: r.FullName(), Name: req.Name, Color: color, Description: req.Description.Or("")}, refusals{
		notAllowed: x.notFound,
		exists:     func() error { return x.labelInvalid(codeAlreadyExists, "name") },
		invalid:    x.unrecorded("a label name or description it refuses"),
	})
	if err != nil {
		return nil, err
	}
	out, err := s.labelRead(ctx, x, v, r.FullName(), req.Name)
	if err != nil {
		return nil, err
	}
	return &oas.LabelHeaders{Location: oas.NewOptString(x.repoAPI(r.FullName()) + "/labels/" + url.PathEscape(out.Name)), Response: out}, nil
}

// labelOf is the label a write names, in the repository the viewer may
// change: 404 for none.
func (s *service) labelOf(ctx context.Context, x *exchange, v auth.Viewer, repo, name string) (prproj.Label, error) {
	l, err := s.pulls.RepoLabel(ctx, v, repo, name)
	if errors.Is(err, prproj.ErrNotFound) {
		return prproj.Label{}, x.notFound()
	}
	if err != nil {
		return prproj.Label{}, fmt.Errorf("label: %w", err)
	}
	return l, nil
}

// labelChange is what an update body changes in a label: only a field that
// differs, so a client restating the label appends nothing and bumps
// nothing (as an issue's PATCH). The event is nil when nothing differs.
func labelChange(repo string, cur prproj.Label, req oas.IssuesUpdateLabelReq) *prdomain.LabelChanged {
	ch := prdomain.LabelChanged{Repo: repo, Label: cur.Name}
	if n, ok := req.NewName.Get(); ok && n != cur.Name {
		ch.Name = &n
	}
	if c, ok := req.Color.Get(); ok && !strings.EqualFold(c, cur.Color) {
		ch.Color = &c
	}
	if d, ok := req.Description.Get(); ok && d != deref(cur.Description) {
		ch.Description = &d
	}
	if ch.Name == nil && ch.Color == nil && ch.Description == nil {
		return nil
	}
	return &ch
}

// IssuesUpdateLabel is PATCH /repos/{owner}/{repo}/labels/{name}: a new
// name, colour or description (captured: all three at once, 200 with the
// label under its new name). A new name that is taken is 422 already_exists
// (believed, as the create's), and archiving a label is not implemented.
func (s *service) IssuesUpdateLabel(ctx context.Context, req oas.OptIssuesUpdateLabelReq, params oas.IssuesUpdateLabelParams) (*oas.Label, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.labelRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	cur, err := s.labelOf(ctx, x, v, r.FullName(), params.Name)
	if err != nil {
		return nil, err
	}
	if req.Value.Archived.Or(false) {
		return nil, x.notImplemented("archiving a label")
	}
	if c, ok := req.Value.Color.Get(); ok && !prdomain.ValidLabelColor(c) {
		return nil, x.labelInvalid(codeInvalid, "color")
	}
	name := cur.Name
	if ch := labelChange(r.FullName(), cur, req.Value); ch != nil {
		err = s.command(x, v, *ch, refusals{
			notAllowed: x.notFound,
			exists:     func() error { return x.labelInvalid(codeAlreadyExists, "name") },
			invalid:    x.unrecorded("a label name or description it refuses"),
			reference:  x.notFound,
		})
		if err != nil {
			return nil, err
		}
		if ch.Name != nil {
			name = *ch.Name
		}
	}
	out, err := s.labelRead(ctx, x, v, r.FullName(), name)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// IssuesDeleteLabel is DELETE /repos/{owner}/{repo}/labels/{name}: 204, and
// 404 once it is gone (captured). Every issue and pull request that carried
// it loses it.
func (s *service) IssuesDeleteLabel(ctx context.Context, params oas.IssuesDeleteLabelParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.labelRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return err
	}
	cur, err := s.labelOf(ctx, x, v, r.FullName(), params.Name)
	if err != nil {
		return err
	}
	return s.command(x, v, prdomain.LabelDeleted{Repo: r.FullName(), Label: cur.Name}, refusals{notAllowed: x.notFound, reference: x.notFound})
}

// labelTarget is the issue (or pull request) a label write is on, for a
// viewer with triage: 404 for one who can't see it, 403 "Must have admin
// rights to Repository." for one who can and may not (captured: charlie, 403,
// on a public repository's issue).
func (s *service) labelTarget(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string, number int) (prproj.Issue, error) {
	if err := s.writeGate(x, v); err != nil {
		return prproj.Issue{}, err
	}
	is, err := s.issue(ctx, x, v, owner, repo, number)
	if err != nil {
		return prproj.Issue{}, err
	}
	if !is.Repository.Permission.AtLeast(orgdomain.Triage) {
		return prproj.Issue{}, x.needRepoAdmin()
	}
	if err := x.issueWritable(is.Repository, is.Pull == nil); err != nil {
		return prproj.Issue{}, err
	}
	return is, nil
}

// issueLabelsOf are the names of the labels an issue carries, in order.
func (s *service) issueLabelsOf(ctx context.Context, v auth.Viewer, is prproj.Issue) ([]prproj.Label, error) {
	page, err := s.pulls.Labels(ctx, v, is.ID, prproj.LabelsByCreated, false, childPage())
	if err != nil {
		return nil, fmt.Errorf("labels: %w", err)
	}
	return page.Items, nil
}

// labelsAnswer is an issue's labels as the answer to a write.
func (s *service) labelsAnswer(ctx context.Context, x *exchange, v auth.Viewer, is prproj.Issue) ([]oas.Label, error) {
	objs, err := s.labels(ctx, x, v, is.ID)
	if err != nil {
		return nil, err
	}
	return decodeAll[oas.Label](objs)
}

// msgLabelsNotArray is GitHub's 422 for a body whose labels is a string
// (captured: issues-rest 148 and 487, add-labels): its schema check's
// wording, with the value Ruby-printed.
func msgLabelsNotArray(value string) string {
	return fmt.Sprintf("Invalid request.\n\nNo subschema in \"anyOf\" matched.\n"+
		"For 'anyOf/0', {\"labels\" => %[1]q} is not an array.\n"+
		"For 'anyOf/1', {\"labels\" => %[1]q} is not an array.\n"+
		"For 'properties/labels', %[1]q is not an array.", value)
}

// labelBody reads the label names of an add or set body, which GitHub takes
// in several shapes: {"labels": [...]}, the list itself, and (set only) one
// name; each item a name or {"name": ...}. A body of another shape is not
// implemented, but for a string as labels, whose 422 was captured. Set takes
// an empty list, which clears the labels (its description says so); add
// refuses one (its schema says minItems 1, and no capture sent it).
func (x *exchange) labelBody(raw jx.Raw, set bool) ([]string, error) {
	var body any
	if len(raw) == 0 || json.Unmarshal(raw, &body) != nil {
		return nil, x.notImplemented("GitHub's answer to a body that isn't JSON")
	}
	var list []any
	switch b := body.(type) {
	case []any:
		list = b
	case string:
		if !set {
			return nil, x.notImplemented("GitHub's answer to a bare string of labels")
		}
		list = []any{b}
	case map[string]any:
		switch l := b["labels"].(type) {
		case []any:
			list = l
		case string:
			if set {
				return nil, x.notImplemented("GitHub's answer to a string as labels in a set")
			}
			return nil, x.fail(http.StatusUnprocessableEntity, msgLabelsNotArray(l))
		default:
			return nil, x.notImplemented("GitHub's answer to a body without a list of labels")
		}
	default:
		return nil, x.notImplemented("GitHub's answer to a body of this shape")
	}
	if len(list) == 0 && !set {
		return nil, x.notImplemented("GitHub's answer to an empty list of labels")
	}
	return x.labelNamesOf(list)
}

// labelNamesOf are the names in a list of names and {"name": ...} objects,
// each once (in any case).
func (x *exchange) labelNamesOf(list []any) ([]string, error) {
	return labelNames(x, list, func(item any) (string, bool) {
		switch it := item.(type) {
		case string:
			return it, true
		case map[string]any:
			n, ok := it["name"].(string)
			return n, ok
		}
		return "", false
	})
}

// labelingCauses are the events that give the issue exactly the labels in
// want, in the order set does them (captured: issues-rest 138): the labels
// taken off, those the repository lacks made, then those put on. add leaves
// the issue's other labels alone.
func (s *service) labelingCauses(ctx context.Context, x *exchange, v auth.Viewer, is prproj.Issue, want []string, replace bool) ([]cause, error) {
	cur, err := s.issueLabelsOf(ctx, v, is)
	if err != nil {
		return nil, err
	}
	have, wanted := map[string]bool{}, map[string]bool{}
	for _, n := range want {
		wanted[orgdomain.Fold(n)] = true
	}
	var causes []cause
	for _, l := range cur {
		have[orgdomain.Fold(l.Name)] = true
		if replace && !wanted[orgdomain.Fold(l.Name)] {
			causes = append(causes, cause{payload: prdomain.IssueUnlabeled{Repo: is.Repo, Number: is.Number, Label: l.Name}, refusals: refusals{}})
		}
	}
	made, err := s.newLabels(ctx, x, v, is.Repo, want)
	if err != nil {
		return nil, err
	}
	causes = append(causes, made...)
	for _, n := range want {
		if !have[orgdomain.Fold(n)] {
			causes = append(causes, cause{payload: prdomain.IssueLabeled{Repo: is.Repo, Number: is.Number, Label: n}, refusals: refusals{
				reference: x.unrecorded("a label it refuses"),
			}})
		}
	}
	return causes, nil
}

// writeLabels is add and set: the body's labels, the events that give the
// issue them (labelingCauses), and the issue's labels after.
func (s *service) writeLabels(ctx context.Context, owner, repo string, number int, body jx.Raw, replace bool) ([]oas.Label, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	is, err := s.labelTarget(ctx, x, v, owner, repo, number)
	if err != nil {
		return nil, err
	}
	names, err := x.labelBody(body, replace)
	if err != nil {
		return nil, err
	}
	causes, err := s.labelingCauses(ctx, x, v, is, names, replace)
	if err != nil {
		return nil, err
	}
	if _, err := s.commandAll(x, v, causes); err != nil {
		return nil, err
	}
	return s.labelsAnswer(ctx, x, v, is)
}

// IssuesAddLabels is POST /repos/{owner}/{repo}/issues/{issue_number}/labels:
// someone with triage adds labels (made, grey, where the repository lacks
// them: as an issue's create does) to a plain issue or pull request and
// gets all of its labels back, 200 (captured). A label it already has
// changes nothing.
func (s *service) IssuesAddLabels(ctx context.Context, req jx.Raw, params oas.IssuesAddLabelsParams) (oas.IssuesAddLabelsRes, error) {
	out, err := s.writeLabels(ctx, params.Owner, params.Repo, params.IssueNumber, req, false)
	if err != nil {
		return nil, err
	}
	res := oas.IssuesAddLabelsOKApplicationJSON(out)
	return &res, nil
}

// IssuesSetLabels is PUT /repos/{owner}/{repo}/issues/{issue_number}/labels:
// the issue's labels become exactly these, an empty list clearing them.
func (s *service) IssuesSetLabels(ctx context.Context, req jx.Raw, params oas.IssuesSetLabelsParams) (oas.IssuesSetLabelsRes, error) {
	out, err := s.writeLabels(ctx, params.Owner, params.Repo, params.IssueNumber, req, true)
	if err != nil {
		return nil, err
	}
	res := oas.IssuesSetLabelsOKApplicationJSON(out)
	return &res, nil
}

// IssuesRemoveLabel is DELETE /repos/{owner}/{repo}/issues/{issue_number}/labels/{name}:
// 200 with the labels left (captured), and 404 "Label does not exist" for a
// label the issue doesn't have (captured for one the repository lacks too).
func (s *service) IssuesRemoveLabel(ctx context.Context, params oas.IssuesRemoveLabelParams) (oas.IssuesRemoveLabelRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	is, err := s.labelTarget(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
	if err != nil {
		return nil, err
	}
	cur, err := s.issueLabelsOf(ctx, v, is)
	if err != nil {
		return nil, err
	}
	var found *prproj.Label
	for i := range cur {
		if strings.EqualFold(cur[i].Name, params.Name) {
			found = &cur[i]
		}
	}
	if found == nil {
		return nil, x.fail(http.StatusNotFound, msgNoSuchLabel)
	}
	err = s.command(x, v, prdomain.IssueUnlabeled{Repo: is.Repo, Number: is.Number, Label: found.Name}, refusals{reference: x.notFound})
	if err != nil {
		return nil, err
	}
	out, err := s.labelsAnswer(ctx, x, v, is)
	if err != nil {
		return nil, err
	}
	res := oas.IssuesRemoveLabelOKApplicationJSON(out)
	return &res, nil
}

// IssuesRemoveAllLabels is DELETE /repos/{owner}/{repo}/issues/{issue_number}/labels:
// 204 (captured), whether or not it had any.
func (s *service) IssuesRemoveAllLabels(ctx context.Context, params oas.IssuesRemoveAllLabelsParams) (oas.IssuesRemoveAllLabelsRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	is, err := s.labelTarget(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
	if err != nil {
		return nil, err
	}
	causes, err := s.labelingCauses(ctx, x, v, is, nil, true)
	if err != nil {
		return nil, err
	}
	if _, err := s.commandAll(x, v, causes); err != nil {
		return nil, err
	}
	return &oas.IssuesRemoveAllLabelsNoContent{}, nil
}

// IssuesListLabelsOnIssue is GET /repos/{owner}/{repo}/issues/{issue_number}/labels:
// the issue's labels, with Last-Modified the issue's updated_at (believed:
// issues-rest 143's is the time of the label write before it). An anonymous caller gets a 422 from GitHub's own
// lookup, which fails to resolve the issue's node for them, on a public
// repository too (captured: issues-rest 144 and 484).
func (s *service) IssuesListLabelsOnIssue(ctx context.Context, params oas.IssuesListLabelsOnIssueParams) (oas.IssuesListLabelsOnIssueRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	is, err := s.issue(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
	if err != nil {
		return nil, err
	}
	if v == "" {
		return nil, x.validationFailed(msgValidationFailed, fieldError{
			Resource: resourceIssue, Code: codeUnprocessable, Field: invitationData,
			Message: fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", is.NodeID()),
		})
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	x.lastModified = is.UpdatedAt
	page, err := s.pulls.Labels(ctx, v, is.ID, prproj.LabelsByCreated, false, pg.args())
	if err != nil {
		return nil, fmt.Errorf("labels: %w", err)
	}
	objs := make([]*obj, len(page.Items))
	for i, l := range page.Items {
		objs[i] = x.labelObj(l)
	}
	items, err := decodeAll[oas.Label](objs)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repositories/%d/issues/%d/labels", is.RepoID, is.Number)
	return &oas.IssuesListLabelsOnIssueOKHeaders{Link: optLink(x.link(path, pg, page.Total)), Response: items}, nil
}
