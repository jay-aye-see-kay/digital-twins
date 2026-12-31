package rest

import (
	"context"
	"errors"
	"fmt"
	"net/url"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
)

// labelObj is a label, as a repository's label list and an issue's or a pull
// request's labels send it (archived_at inside an issue or a pull request is
// an overlay field: overlay.txt).
func (x *exchange) labelObj(l prdb.Label) *obj {
	return newObj().set("id", l.ID).set("node_id", l.NodeID()).
		set("url", x.repoAPI(l.Repo)+"/labels/"+url.PathEscape(l.Name)).
		set("name", l.Name).set("description", optString(l.Description)).set("color", l.Color).
		set("default", l.Default).set("archived_at", labelArchivedAt(l)).set("archived_by", labelArchivedBy(l))
}

// IssuesListLabelsForRepo is GET /repos/{owner}/{repo}/labels: the
// repository's labels by name, ignoring case (captured: issues-rest 160 and
// 161, where the default labels and the capture's own interleave, as
// accessibility, bug, cap-a-a, cap-b-a, cap-new-a, ...; new-repos' lists of
// only the defaults agree). No Last-Modified.
func (s *service) IssuesListLabelsForRepo(ctx context.Context, params oas.IssuesListLabelsForRepoParams) (oas.IssuesListLabelsForRepoRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, err := s.pulls.RepoLabels(ctx, v, r.FullName(), prdb.LabelsByName, false, pg.args())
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
	path := fmt.Sprintf("/repositories/%d/labels", r.ID)
	return &oas.IssuesListLabelsForRepoOKHeaders{Link: optLink(x.link(path, pg, page.Total)), Response: items}, nil
}

// IssuesGetLabel is GET /repos/{owner}/{repo}/labels/{name}, by name ignoring
// case, with Last-Modified the label's updated_at (captured: issues-rest 156
// and 157). A deleted label is a 404 (captured).
func (s *service) IssuesGetLabel(ctx context.Context, params oas.IssuesGetLabelParams) (oas.IssuesGetLabelRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	l, err := s.pulls.RepoLabel(ctx, v, r.FullName(), params.Name)
	if errors.Is(err, prdb.ErrNotFound) {
		return nil, x.notFound()
	}
	if err != nil {
		return nil, fmt.Errorf("label: %w", err)
	}
	x.lastModified = l.UpdatedAt
	var out oas.Label
	if err := decodeInto(x.labelObj(l), &out); err != nil {
		return nil, err
	}
	return &out, nil
}
