package rest

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// The payloads of sub_issues and issue_dependencies (docs/webhooks.md#payloads):
// both issues with their IDs, and the repository of the one that isn't in the
// envelope's.

// subIssuesPayload is a sub-issue and its parent.
func subIssuesPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	return s.issueLink(ctx, x, p, "sub_issue", "parent_issue", strings.HasPrefix(p.Action, "sub_issue"))
}

// issueDependenciesPayload is a blocked issue and the one that blocks it.
func issueDependenciesPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	r, err := s.reader.RepoByID(ctx, x.viewer, p.Repo)
	if err != nil {
		return nil, fmt.Errorf("payload repository: %w", err)
	}
	if r.Owner.Kind != orgproj.KindOrganization {
		return nil, x.notImplemented("a dependency in a user's repository: the schema requires an organization, and what is sent without one isn't documented (open question W183)")
	}
	return s.issueLink(ctx, x, p, "blocked_issue", "blocking_issue", strings.HasPrefix(p.Action, "blocking"))
}

// issueLink is the two issues of a link, under and over it, each as its own GET
// has it, with the repository of the other issue than the one p's action is
// about: the one under where otherUnder.
func (s *service) issueLink(ctx context.Context, x *exchange, p webhook.Payload, under, over string, otherUnder bool) (*obj, error) {
	about, ok := p.About.(webhook.AboutIssueLink)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	o := newObj()
	for _, end := range []struct {
		name  string
		id    int64
		other bool
	}{{under, about.Under, otherUnder}, {over, about.Over, !otherUnder}} {
		is, err := s.pulls.IssueByID(ctx, x.viewer, end.id)
		if errors.Is(err, prproj.ErrNotFound) {
			return nil, x.notImplemented("a link to an issue the installation can't read: what is sent of it isn't documented (open question W182)")
		}
		if err != nil {
			return nil, fmt.Errorf("payload %s: %w", end.name, err)
		}
		issue, err := s.issueObj(ctx, x, x.viewer, is)
		if err != nil {
			return nil, err
		}
		o.set(end.name+"_id", is.ID).set(end.name, issue)
		if !end.other {
			continue
		}
		repo, err := s.repoObj(ctx, x, x.viewer, is.Repository)
		if err != nil {
			return nil, err
		}
		repo.without("permissions") // as the envelope's
		o.set(end.name+"_repo", repo)
	}
	return o, nil
}
