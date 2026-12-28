package rest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// A repository's milestones (card 095, docs/domain-issues.md#labels-and-milestones):
// listed, read, made, changed and deleted, and the labels of the issues in
// one. Captured in issues-rest (both versions: 009, 010, 166 to 283), pr-bumps
// (the create, the cleanup's delete) and issues-graphql (the create).

const (
	resourceMilestone = "Milestone"
	stateAll          = "all"
	sortDue           = "due_on"
	sortCompleteness  = "completeness"
	directionDesc     = "desc"
)

// milestoneRead is a milestone as the viewer sees it, for an answer.
func (s *service) milestoneRead(ctx context.Context, x *exchange, v auth.Viewer, repo string, number int64) (oas.Milestone, error) {
	m, err := s.pulls.RepoMilestone(ctx, v, repo, number)
	if err != nil {
		return oas.Milestone{}, fmt.Errorf("the written milestone: %w", err)
	}
	var out oas.Milestone
	return out, decodeInto(x.milestone(m), &out)
}

// milestoneOf is the repository's milestone of that number, 404 for none.
func (s *service) milestoneOf(ctx context.Context, x *exchange, v auth.Viewer, repo string, number int) (prproj.Milestone, error) {
	m, err := s.pulls.RepoMilestone(ctx, v, repo, int64(number))
	if errors.Is(err, prproj.ErrNotFound) {
		return prproj.Milestone{}, x.notFound()
	}
	if err != nil {
		return prproj.Milestone{}, fmt.Errorf("milestone: %w", err)
	}
	return m, nil
}

// milestoneQuery reads a list's state, sort and direction. GitHub's
// defaults are open, due_on and asc; a value outside the three's is not
// implemented (no capture sent one).
func (x *exchange) milestoneQuery(state, sort, direction string) (prproj.MilestoneQuery, error) {
	q := prproj.MilestoneQuery{Open: true, Sort: prproj.MilestonesByDue}
	switch state {
	case "", "open":
	case "closed":
		q.Open, q.Closed = false, true
	case stateAll:
		q.Closed = true
	default:
		return q, x.notImplemented("a milestone state other than open, closed or all")
	}
	switch sort {
	case "", sortDue:
	case sortCompleteness:
		q.Sort = prproj.MilestonesByCompleteness
	default:
		return q, x.notImplemented("a milestone sort other than due_on or completeness")
	}
	switch direction {
	case "", ascending:
	case directionDesc:
		q.Descending = true
	default:
		return q, x.notImplemented("a milestone direction other than asc or desc")
	}
	return q, nil
}

// IssuesListMilestones is GET /repos/{owner}/{repo}/milestones: the open
// ones by default, by due date ascending with the undated first, and by
// number among equals (captured: 267 to 269).
func (s *service) IssuesListMilestones(ctx context.Context, params oas.IssuesListMilestonesParams) (oas.IssuesListMilestonesRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	q, err := x.milestoneQuery(params.State.Value, params.Sort.Value, params.Direction.Value)
	if err != nil {
		return nil, err
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, err := s.pulls.RepoMilestones(ctx, v, r.FullName(), q, pg.args())
	if err != nil {
		return nil, fmt.Errorf("milestones: %w", err)
	}
	objs := make([]*obj, len(page.Items))
	for i, m := range page.Items {
		objs[i] = x.milestone(m)
	}
	items, err := decodeAll[oas.Milestone](objs)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repositories/%d/milestones", r.ID)
	return &oas.IssuesListMilestonesOKHeaders{Link: optLink(x.link(path, pg, page.Total)), Response: items}, nil
}

// IssuesGetMilestone is GET /repos/{owner}/{repo}/milestones/{milestone_number},
// with Last-Modified its updated_at (captured: issues-rest 270 and 271; the
// list has none).
func (s *service) IssuesGetMilestone(ctx context.Context, params oas.IssuesGetMilestoneParams) (oas.IssuesGetMilestoneRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	m, err := s.milestoneOf(ctx, x, v, r.FullName(), params.MilestoneNumber)
	if err != nil {
		return nil, err
	}
	x.lastModified = m.UpdatedAt
	var out oas.Milestone
	if err := decodeInto(x.milestone(m), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// IssuesListLabelsForMilestone is GET /repos/{owner}/{repo}/milestones/{milestone_number}/labels:
// the labels of the issues and pull requests in the milestone (captured:
// empty, with a 200). A milestone the repository lacks is 404 (believed).
func (s *service) IssuesListLabelsForMilestone(ctx context.Context, params oas.IssuesListLabelsForMilestoneParams) (*oas.IssuesListLabelsForMilestoneOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	m, err := s.milestoneOf(ctx, x, v, r.FullName(), params.MilestoneNumber)
	if err != nil {
		return nil, err
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, err := s.pulls.MilestoneLabels(ctx, v, r.FullName(), int64(m.Number), pg.args())
	if err != nil {
		return nil, fmt.Errorf("milestone labels: %w", err)
	}
	objs := make([]*obj, len(page.Items))
	for i, l := range page.Items {
		objs[i] = x.labelObj(l)
	}
	items, err := decodeAll[oas.Label](objs)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repositories/%d/milestones/%d/labels", r.ID, m.Number)
	return &oas.IssuesListLabelsForMilestoneOKHeaders{Link: optLink(x.link(path, pg, page.Total)), Response: items}, nil
}

// createdDue is the due date GitHub stores for one a create is given: the
// date it falls on in the creator's time zone (believed to be Pacific, at its
// winter offset), at midnight UTC. Captured: 2027-01-31T00:00:00Z was stored
// as 2027-01-30T00:00:00Z in both versions (issues-rest 009 and 349), where
// an update's 2027-02-28T00:00:00Z was kept (276, 606): only the one
// offset fits, and which zone it is isn't known.
func createdDue(t time.Time) time.Time {
	d := t.UTC().Add(-8 * time.Hour)
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
}

// milestoneTaken is GitHub's 422 for a title the repository has (captured:
// 273).
func (x *exchange) milestoneTaken() error {
	return x.validationFailed(msgValidationFailed, fieldError{Resource: resourceMilestone, Code: codeAlreadyExists, Field: fieldTitle})
}

// IssuesCreateMilestone is POST /repos/{owner}/{repo}/milestones: someone
// with triage (404 for a reader, captured). 201 with the milestone and its
// Location; a title the repository has is 422 already_exists (captured). A
// milestone made closed is made, then closed.
func (s *service) IssuesCreateMilestone(ctx context.Context, req *oas.IssuesCreateMilestoneReq, params oas.IssuesCreateMilestoneParams) (oas.IssuesCreateMilestoneRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.labelRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	create := prdomain.MilestoneCreated{Repo: r.FullName(), Title: req.Title, Description: req.Description.Or("")}
	if d, ok := req.DueOn.Get(); ok {
		due := createdDue(d)
		create.DueOn = &due
	}
	ev, err := s.commandEvent(x, v, create, refusals{
		notAllowed: x.notFound,
		exists:     x.milestoneTaken,
		invalid:    x.unrecorded("a milestone title or due date it refuses"),
	})
	if err != nil {
		return nil, err
	}
	made, err := s.pulls.RepoMilestoneByID(ctx, v, r.FullName(), ev.Seq)
	if err != nil {
		return nil, fmt.Errorf("the new milestone: %w", err)
	}
	if req.State.Or(oas.IssuesCreateMilestoneReqStateOpen) == oas.IssuesCreateMilestoneReqStateClosed {
		closed := prdomain.MilestoneClosed
		err = s.command(x, v, prdomain.MilestoneChanged{Repo: r.FullName(), Number: made.Number, State: &closed}, refusals{})
		if err != nil {
			return nil, err
		}
	}
	out, err := s.milestoneRead(ctx, x, v, r.FullName(), int64(made.Number))
	if err != nil {
		return nil, err
	}
	return &oas.MilestoneHeaders{Location: oas.NewOptString(out.URL), Response: out}, nil
}

// milestoneChange is what an update body changes in a milestone: only a field
// that differs, and nil when none does.
func milestoneChange(repo string, cur prproj.Milestone, req oas.IssuesUpdateMilestoneReq) *prdomain.MilestoneChanged {
	ch := prdomain.MilestoneChanged{Repo: repo, Number: cur.Number}
	if t, ok := req.Title.Get(); ok && t != cur.Title {
		ch.Title = &t
	}
	if d, ok := req.Description.Get(); ok && d != deref(cur.Description) {
		ch.Description = &d
	}
	if d, ok := req.DueOn.Get(); ok && (cur.DueOn == nil || !d.Equal(*cur.DueOn)) {
		ch.DueOn = &d
	}
	if st, ok := req.State.Get(); ok && (string(st) == stateClosed) != cur.Closed {
		state := prdomain.MilestoneState(st)
		ch.State = &state
	}
	if ch.Title == nil && ch.Description == nil && ch.DueOn == nil && ch.State == nil {
		return nil
	}
	return &ch
}

// IssuesUpdateMilestone is PATCH /repos/{owner}/{repo}/milestones/{milestone_number}:
// the title, description, due date and state (captured: all four at once,
// closing it, and opening it again). A due date is kept as sent (captured:
// 2027-02-28T00:00:00Z), unlike a create's.
func (s *service) IssuesUpdateMilestone(ctx context.Context, req oas.OptIssuesUpdateMilestoneReq, params oas.IssuesUpdateMilestoneParams) (*oas.Milestone, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.labelRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	cur, err := s.milestoneOf(ctx, x, v, r.FullName(), params.MilestoneNumber)
	if err != nil {
		return nil, err
	}
	if ch := milestoneChange(r.FullName(), cur, req.Value); ch != nil {
		err = s.command(x, v, *ch, refusals{
			notAllowed: x.notFound,
			exists:     x.milestoneTaken,
			invalid:    x.unrecorded("a milestone title or due date it refuses"),
			reference:  x.notFound,
		})
		if err != nil {
			return nil, err
		}
	}
	out, err := s.milestoneRead(ctx, x, v, r.FullName(), int64(cur.Number))
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// IssuesDeleteMilestone is DELETE /repos/{owner}/{repo}/milestones/{milestone_number}:
// 204, then 404 (captured). The issues and pull requests in it leave it.
func (s *service) IssuesDeleteMilestone(ctx context.Context, params oas.IssuesDeleteMilestoneParams) (oas.IssuesDeleteMilestoneRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.labelRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	m, err := s.milestoneOf(ctx, x, v, r.FullName(), params.MilestoneNumber)
	if err != nil {
		return nil, err
	}
	err = s.command(x, v, prdomain.MilestoneDeleted{Repo: r.FullName(), Number: m.Number}, refusals{notAllowed: x.notFound, reference: x.notFound})
	if err != nil {
		return nil, err
	}
	return &oas.IssuesDeleteMilestoneNoContent{}, nil
}

// fieldTitle is the field of a milestone that its name is.
const fieldTitle = "title"
