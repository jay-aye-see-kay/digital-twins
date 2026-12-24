package rest

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// The payloads of issues, labels and milestones (docs/webhooks.md#payloads).

// issuesPayload is a plain issue as GET /issues/{n} answers it, and what the
// action adds.
func issuesPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, ok := p.About.(webhook.AboutIssue)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	is, err := s.pulls.IssueByID(ctx, x.viewer, about.Issue)
	if err != nil {
		return nil, fmt.Errorf("payload issue: %w", err)
	}
	issue, err := s.issueObj(ctx, x, x.viewer, is)
	if err != nil {
		return nil, err
	}
	o := newObj().set("issue", issue)
	switch {
	case p.Action == actionEdited:
		o.set("changes", wasObj("title", about.Title, "body", about.Body))
	case about.Label != "":
		l, err := s.pulls.RepoLabel(ctx, x.viewer, is.Repo, about.Label)
		if err != nil {
			return nil, fmt.Errorf("payload label: %w", err)
		}
		o.set("label", x.labelObj(l))
	case about.Assignee != "":
		a, err := s.reader.User(ctx, about.Assignee)
		if err != nil {
			return nil, fmt.Errorf("payload assignee: %w", err)
		}
		o.set("assignee", x.simpleUser(a.Actor))
	case about.Milestone != 0:
		m, err := s.pulls.RepoMilestone(ctx, x.viewer, is.Repo, int64(about.Milestone))
		if err != nil {
			return nil, fmt.Errorf("payload milestone: %w", err)
		}
		o.set("milestone", x.milestone(m))
	case about.Type != 0:
		t, err := s.reader.IssueTypeByID(ctx, is.Repository.Owner.ID, about.Type)
		if err != nil {
			return nil, fmt.Errorf("payload type: %w", err)
		}
		ot := issueTypeObj(t)
		o.set("type", &ot)
	}
	return o, nil
}

// wasObj is an edit's changes: each field that has an old value, from pairs of
// a field and its old value.
func wasObj(pairs ...any) *obj {
	o := newObj()
	for i := 0; i+1 < len(pairs); i += 2 {
		field, _ := pairs[i].(string)
		if old, _ := pairs[i+1].(*string); old != nil {
			o.set(field, newObj().set("from", *old))
		}
	}
	return o
}

// labelPayload is a label as GET /labels/{name} answers it.
func labelPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, ok := p.About.(webhook.AboutLabel)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	repo, err := s.reader.RepoByID(ctx, x.viewer, p.Repo)
	if err != nil {
		return nil, fmt.Errorf("payload label: %w", err)
	}
	l, err := s.pulls.RepoLabelByID(ctx, x.viewer, repo.FullName(), about.ID)
	if err != nil {
		return nil, fmt.Errorf("payload label: %w", err)
	}
	return newObj().set("label", x.labelObj(l)).
		setIf(p.Action == actionEdited, "changes", wasObj("name", about.Name, "color", about.Color, "description", about.Description)), nil
}

// milestonePayload is a milestone as GET /milestones/{n} answers it.
func milestonePayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, ok := p.About.(webhook.AboutMilestone)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	repo, err := s.reader.RepoByID(ctx, x.viewer, p.Repo)
	if err != nil {
		return nil, fmt.Errorf("payload milestone: %w", err)
	}
	m, err := s.pulls.RepoMilestoneByID(ctx, x.viewer, repo.FullName(), about.ID)
	if err != nil {
		return nil, fmt.Errorf("payload milestone: %w", err)
	}
	var due *string
	if about.DueOn != nil {
		at := timestamp(*about.DueOn)
		due = &at
	}
	return newObj().set("milestone", x.milestone(m)).
		setIf(p.Action == actionEdited, "changes", wasObj("title", about.Title, "description", about.Description, "due_on", due)), nil
}
