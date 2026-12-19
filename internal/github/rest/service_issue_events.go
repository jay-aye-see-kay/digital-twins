package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// An issue's events and timeline, and a repository's events (card 099,
// docs/domain-issues.md#events-and-the-timeline), over the events the
// projection writes for each cause. Captured in issues-rest, both versions
// (207 to 220 and 545 to 556), merge-ok and new-repos:
//
//   - an issue's events are oldest first, a repository's newest first, each
//     page with a Link header, over the repository's ID;
//   - a single event is 404 to an anonymous caller, though the repository is
//     public (209), and to anyone for an ID that isn't one (210);
//   - the timeline is the events and the issue's comments in the order they
//     happened, without the assigner of an assignment, and an anonymous
//     caller can read it (217);
//   - an issue that doesn't exist, or number 0, is 404 (215, 219, 220).
//
// The bodies are written past the encoder, as any JSON: the description's
// anyOf of some thirty event shapes has fields it lacks (docs/rest-codegen.md).
// Not implemented: an anonymous caller's lists of events (no capture), an
// App that can't read issues, the timeline of a pull request (its commits,
// reviews and line comments aren't served as items yet), a timeline of an
// issue that another's text refers to (a cross-referenced item), and a
// transferred event.

// eventsJSON writes a body past the encoder with the page's Link.
func (x *exchange) eventsJSON(body any, link string) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrRepresentation, err)
	}
	x.text = &textBody{contentType: jsonContentType, body: string(raw), link: link}
	return errTextBody
}

// eventsReadable is what the lists of events need of the caller beyond
// reading the repository.
func (x *exchange) eventsReadable(ctx context.Context, v auth.Viewer, issue bool) error {
	if v == "" {
		return x.notImplemented("GitHub's answer to an anonymous caller's list of events (only a single event's 404 and the timeline were captured)")
	}
	if issue && plainIssuesHidden(ctx) {
		return x.fail(http.StatusForbidden, msgIntegration)
	}
	return nil
}

// IssuesListEvents is GET /repos/{owner}/{repo}/issues/{issue_number}/events:
// the issue's events, oldest first.
func (s *service) IssuesListEvents(ctx context.Context, params oas.IssuesListEventsParams) (oas.IssuesListEventsRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	is, err := s.issue(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
	if err != nil {
		return nil, err
	}
	if err := x.eventsReadable(ctx, v, !is.IsPull()); err != nil {
		return nil, err
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, err := s.pulls.IssueEvents(ctx, v, is.ID, pg.args())
	if err != nil {
		return nil, fmt.Errorf("issue events: %w", err)
	}
	items := make([]*obj, len(page.Items))
	for i, ev := range page.Items {
		if items[i], err = s.eventObj(ctx, x, ev, false); err != nil {
			return nil, err
		}
	}
	path := fmt.Sprintf("/repositories/%d/issues/%d/events", is.RepoID, is.Number)
	return nil, x.eventsJSON(items, x.link(path, pg, page.Total))
}

// IssuesListEventsForRepo is GET /repos/{owner}/{repo}/issues/events: every
// issue's and pull request's events, newest first, each with its issue.
func (s *service) IssuesListEventsForRepo(ctx context.Context, params oas.IssuesListEventsForRepoParams) (oas.IssuesListEventsForRepoRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	if err := x.eventsReadable(ctx, v, false); err != nil {
		return nil, err
	}
	if plainIssuesHidden(ctx) {
		return nil, x.notImplemented("an App without issues permission's list of a repository's events")
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, err := s.pulls.RepoIssueEvents(ctx, v, r.FullName(), pg.args())
	if err != nil {
		return nil, fmt.Errorf("repository's issue events: %w", err)
	}
	items := make([]*obj, len(page.Items))
	issues := map[int64]*obj{}
	for i, ev := range page.Items {
		if items[i], err = s.eventWithIssue(ctx, x, v, ev, issues); err != nil {
			return nil, err
		}
	}
	path := fmt.Sprintf("/repositories/%d/issues/events", r.ID)
	return nil, x.eventsJSON(items, x.link(path, pg, page.Total))
}

// IssuesGetEvent is GET /repos/{owner}/{repo}/issues/events/{event_id}: one
// event with its issue, Last-Modified its time (believed: the captured one
// is also its issue's update time). An anonymous caller gets 404 (captured).
func (s *service) IssuesGetEvent(ctx context.Context, params oas.IssuesGetEventParams) (oas.IssuesGetEventRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if _, err := s.repo(ctx, x, v, params.Owner, params.Repo); err != nil {
		return nil, err
	}
	if v == "" {
		return nil, x.notFound()
	}
	ev, err := s.pulls.IssueEventByID(ctx, v, params.Owner+"/"+params.Repo, int64(params.EventID))
	if errors.Is(err, prproj.ErrNotFound) {
		return nil, x.notFound()
	}
	if err != nil {
		return nil, fmt.Errorf("issue event: %w", err)
	}
	if !ev.Issue.IsPull() && plainIssuesHidden(ctx) {
		return nil, x.fail(http.StatusForbidden, msgIntegration)
	}
	o, err := s.eventWithIssue(ctx, x, v, ev, map[int64]*obj{})
	if err != nil {
		return nil, err
	}
	x.lastModified = ev.At
	return nil, x.eventsJSON(o, "")
}

// IssuesListEventsForTimeline is GET /repos/{owner}/{repo}/issues/{issue_number}/timeline:
// the issue's events and comments in the order they happened, and a pull
// request's submitted reviews ("reviewed") and commits ("committed") among
// them (card 128, believed: where they sit is GraphQL's timelineItems'),
// with its review threads as "line-commented" items and the viewer's own
// pending review (card 128b, believed, as GraphQL's).
func (s *service) IssuesListEventsForTimeline(ctx context.Context, params oas.IssuesListEventsForTimelineParams) (oas.IssuesListEventsForTimelineRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	is, err := s.issue(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
	if err != nil {
		return nil, err
	}
	if !is.IsPull() && plainIssuesHidden(ctx) {
		return nil, x.fail(http.StatusForbidden, msgIntegration)
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, err := s.pulls.IssueTimeline(ctx, v, is.ID, pg.args())
	if errors.Is(err, prproj.ErrUnmodelled) {
		return nil, x.notImplemented("this pull request's timeline: " + err.Error())
	}
	if err != nil {
		return nil, fmt.Errorf("timeline: %w", err)
	}
	items := make([]*obj, len(page.Items))
	var git *prproj.GitObjects
	for i, it := range page.Items {
		if it.Commit != nil && git == nil {
			g, err := s.gitObjects(ctx, x, v, is.Repository.FullName())
			if err != nil {
				return nil, err
			}
			git = &g
		}
		if items[i], err = s.timelineObj(ctx, x, v, git, it); err != nil {
			return nil, err
		}
	}
	path := fmt.Sprintf("/repositories/%d/issues/%d/timeline", is.RepoID, is.Number)
	return nil, x.eventsJSON(items, x.link(path, pg, page.Total))
}

// timelineObj is one item of a timeline: an event, a comment as a
// "commented" item (its fields, with who wrote it as the actor), or a pull
// request's review or commit (git holds the pull request's repository's
// objects).
func (s *service) timelineObj(ctx context.Context, x *exchange, v auth.Viewer, git *prproj.GitObjects, it prproj.TimelineItem) (*obj, error) {
	switch {
	case it.Event != nil:
		return s.eventObj(ctx, x, *it.Event, true)
	case it.Review != nil:
		return x.reviewedItem(*it.Review), nil
	case it.Commit != nil:
		return x.committedItem(git, *it.Commit)
	case it.Thread != nil:
		return s.lineCommentedItem(ctx, x, v, *it.Thread)
	}
	o, err := s.issueComment(ctx, x, v, *it.Comment)
	if err != nil {
		return nil, err
	}
	return o.set("actor", x.simpleUser(it.Comment.Author.Actor)).set("event", "commented"), nil
}

// reviewedItem is a submitted review as a "reviewed" item: the review's
// fields with the event's name first (timeline-reviewed-event; believed,
// none captured). The spec has no is_copilot_code_review or
// copilot_code_review_effort here, so they are left out; its optional
// updated_at, body_html and body_text are left out as pulls/list-reviews
// leaves them out.
func (x *exchange) reviewedItem(r prproj.Review) *obj {
	o := newObj().set("event", "reviewed")
	rv := x.review(r)
	rv.without("is_copilot_code_review", "copilot_code_review_effort")
	for _, k := range rv.keys {
		o.set(k, rv.vals[k])
	}
	// The state is upper case, as pulls/list-reviews' is (believed: the
	// spec's example is "CHANGES_REQUESTED"; it may be lower case on GitHub,
	// a capture task in tasks/backlog/).
	return o
}

// errMissingObject is a commit a pull request has that its repository's
// git database doesn't.
var errMissingObject = errors.New("a pull request's commit is missing from git")

// committedItem is a commit as a "committed" item: the Git Data API's commit
// with the event's name (timeline-committed-event; believed, none
// captured), its node ID the one the pull request's commits give it.
func (x *exchange) committedItem(git *prproj.GitObjects, c prproj.PullCommit) (*obj, error) {
	o, ok := git.Store.Object(c.Commit.SHA)
	if !ok {
		return nil, fmt.Errorf("%w: commit %s of a pull request's timeline", errMissingObject, c.Commit.SHA)
	}
	nodeRepo := c.Commit.NodeRepoID
	if nodeRepo == 0 {
		nodeRepo = c.Commit.RepoID
	}
	g, err := x.gitCommit(c.Repo, nodeRepo, o)
	if err != nil {
		return nil, err
	}
	person := func(name, email string, at time.Time) *obj {
		return newObj().set("name", name).set("email", email).set("date", timestamp(at))
	}
	parents := make([]*obj, len(g.Parents))
	for i, p := range g.Parents {
		parents[i] = newObj().set("sha", p.Sha).set("url", p.URL).set("html_url", p.HTMLURL)
	}
	nilStr := func(s oas.NilString) any {
		if s.Null {
			return nil
		}
		return s.Value
	}
	ver := g.Verification
	return newObj().
		set("sha", g.Sha).set("node_id", g.NodeID).set("url", g.URL).set("html_url", g.HTMLURL).
		set("author", person(g.Author.Name, g.Author.Email, g.Author.Date)).
		set("committer", person(g.Committer.Name, g.Committer.Email, g.Committer.Date)).
		set("tree", newObj().set("sha", g.Tree.Sha).set("url", g.Tree.URL)).
		set("message", g.Message).set("parents", parents).
		set("verification", newObj().set("verified", ver.Verified).set("reason", ver.Reason).
			set("signature", nilStr(ver.Signature)).set("payload", nilStr(ver.Payload)).set("verified_at", nilStr(ver.VerifiedAt))).
		set("event", "committed"), nil
}

// lineCommentedItem is a review thread as a "line-commented" item
// (timeline-line-commented-event; card 128b, believed, none captured): the
// event's name, the thread's node ID, and its comments the viewer can read
// as pulls/list-review-comments gives them, oldest first.
func (s *service) lineCommentedItem(ctx context.Context, x *exchange, v auth.Viewer, t prproj.Thread) (*obj, error) {
	comments := []*obj{}
	page := projection.PageArgs{Size: 100}
	for {
		got, err := s.pulls.ThreadComments(ctx, v, t.ID, page)
		if err != nil {
			return nil, fmt.Errorf("a thread's comments: %w", err)
		}
		for _, c := range got.Items {
			o, err := s.reviewComment(ctx, x, v, c, true)
			if err != nil {
				return nil, err
			}
			comments = append(comments, o)
		}
		if !got.HasNext {
			break
		}
		page.After = got.EndCursor
	}
	return newObj().set("event", "line-commented").set("node_id", t.NodeID()).set("comments", comments), nil
}
