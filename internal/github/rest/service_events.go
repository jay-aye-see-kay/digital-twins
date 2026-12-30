package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/go-faster/jx"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/feed"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The events feed (card 265, docs/events-feed.md): a repository's, an
// organisation's, a user's and everyone's. Believed, from GitHub's description:
// no capture has one. The items are the twin's feed (internal/feed); here is who
// sees which. The bodies are written past the encoder
// (docs/rest-codegen.md#bodies-written-past-the-encoder).

const (
	// feedPollSeconds is the X-Poll-Interval of GitHub's docs of the events API,
	// from memory (open question E10).
	feedPollSeconds = 60
	// publicEventsPerPage is GET /events's own default page (GitHub's
	// description).
	publicEventsPerPage = "15"
)

// feedView is who a feed is for, and which it is. Of the public ones, what is private now is
// left out too.
type feedView struct {
	viewer auth.Viewer
	of     feed.Of
	repos  map[int64]*orgproj.Repo
	// flagged is whether each actor met is flagged, by login.
	flagged map[string]bool
}

func (s *service) newFeedView(x *exchange, of feed.Of) (feedView, error) {
	if s.feed == nil {
		return feedView{}, x.notImplemented("the events feed, as the twin was made without its renderer")
	}
	return feedView{viewer: x.viewer, of: of, repos: map[int64]*orgproj.Repo{}, flagged: map[string]bool{}}, nil
}

// repo is an item's repository as the viewer sees it, nil if they can't.
func (s *service) feedRepo(ctx context.Context, f feedView, id int64) (*orgproj.Repo, error) {
	if r, ok := f.repos[id]; ok {
		return r, nil
	}
	r, err := s.reader.RepoByID(ctx, f.viewer, id)
	switch {
	case errors.Is(err, orgproj.ErrNotFound):
		f.repos[id] = nil
	case err != nil:
		return nil, fmt.Errorf("an event's repository: %w", err)
	default:
		f.repos[id] = &r
	}
	return f.repos[id], nil
}

// shows reports whether the feed has the item for its viewer, who must be able to
// read its repository now.
func (s *service) shows(ctx context.Context, f feedView, i feed.Item) (bool, error) {
	r, err := s.feedRepo(ctx, f, i.Repo)
	if err != nil || r == nil || f.of.Public && r.Private() {
		return false, err
	}
	hidden, ok := f.flagged[i.Actor]
	if !ok {
		if hidden, err = s.reader.Flagged(ctx, i.Actor); err != nil {
			return false, fmt.Errorf("an event's actor: %w", err)
		}
		f.flagged[i.Actor] = hidden
	}
	return !hidden, nil // open question E12
}

// feedPage answers a page of the feed, whose own path is path.
func (s *service) feedPage(ctx context.Context, x *exchange, f feedView, path, perPage, page string) error {
	pg, err := x.paginate(perPage, page)
	if err != nil {
		return err
	}
	if pg.page-1 > (feed.Limit-1)/pg.perPage {
		return x.notImplemented(fmt.Sprintf("a page past the %d events a feed has at most (open question E9)", feed.Limit))
	}
	shown, err := s.feedItems(ctx, f)
	if err != nil {
		return err
	}
	args := pg.args()
	from := min(args.Offset, len(shown))
	made, err := s.feed.Bodies(ctx, shown[from:min(from+args.Size, len(shown))], string(x.version))
	if err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	bodies := []json.RawMessage{}
	for _, body := range made {
		if body, err = atOrigin(body, x.api); err != nil {
			return err
		}
		bodies = append(bodies, body)
	}
	x.pollInterval = feedPollSeconds
	return x.eventsJSON(bodies, x.link(path, pg, len(shown)))
}

// feedItems are the newest that the feed has for its viewer, as many as one has at most.
func (s *service) feedItems(ctx context.Context, f feedView) (shown []feed.Item, err error) {
	for before := int64(0); ; {
		more, err := s.feed.Seen(ctx, f.of, before)
		if err != nil {
			return nil, err //nolint:wrapcheck // it says what it is
		}
		for _, i := range more {
			show, err := s.shows(ctx, f, i)
			if err != nil {
				return nil, err
			}
			if show {
				shown = append(shown, i)
			}
			if len(shown) == feed.Limit {
				return shown, nil
			}
			before = i.ID
		}
		if len(more) < feed.Limit {
			return shown, nil
		}
	}
}

// ActivityListPublicEvents is GET /events: every public event.
func (s *service) ActivityListPublicEvents(ctx context.Context, params oas.ActivityListPublicEventsParams) (oas.ActivityListPublicEventsRes, error) {
	x := exchangeFrom(ctx)
	f, err := s.newFeedView(x, feed.Of{Public: true})
	if err != nil {
		return nil, err
	}
	perPage := params.PerPage.Value
	if n, ok := wholeNumber(perPage); !ok || n < 1 {
		perPage = publicEventsPerPage
	}
	return nil, s.feedPage(ctx, x, f, "/events", perPage, params.Page.Value)
}

// ActivityListRepoEvents is GET /repos/{owner}/{repo}/events: a repository's, for
// whoever can read it.
func (s *service) ActivityListRepoEvents(ctx context.Context, params oas.ActivityListRepoEventsParams) (jx.Raw, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	if r.Private() && x.cred.Installation != nil {
		return nil, x.notImplemented("a private repository's events for an App: which of them its permissions let it read isn't documented (open question E7)")
	}
	f, err := s.newFeedView(x, feed.Of{Repo: r.ID})
	if err != nil {
		return nil, err
	}
	if !r.Private() && !r.Permission.AtLeast(orgdomain.Triage) {
		if err := s.oncePrivate(ctx, x, r); err != nil {
			return nil, err
		}
	}
	return nil, s.feedPage(ctx, x, f, fmt.Sprintf("/repositories/%d/events", r.ID), params.PerPage.Value, params.Page.Value)
}

// oncePrivate refuses a reader of a public repository who may be here only
// because it was made public, if its feed goes back to before.
func (s *service) oncePrivate(ctx context.Context, x *exchange, r orgproj.Repo) error {
	for before := int64(0); ; {
		more, err := s.feed.Seen(ctx, feed.Of{Repo: r.ID}, before)
		if err != nil {
			return err //nolint:wrapcheck // it says what it is
		}
		if slices.ContainsFunc(more, func(i feed.Item) bool { return !i.Public }) {
			return x.notImplemented("the events of a repository from before it was made public: who sees them isn't documented (open question E6)")
		}
		if len(more) < feed.Limit {
			return nil
		}
		before = more[len(more)-1].ID
	}
}

// ActivityListPublicOrgEvents is GET /orgs/{org}/events: the public events of an
// organisation's repositories, whoever asks.
func (s *service) ActivityListPublicOrgEvents(ctx context.Context, params oas.ActivityListPublicOrgEventsParams) (jx.Raw, error) {
	x := exchangeFrom(ctx)
	o, err := s.org(ctx, x, auth.ViewerFrom(ctx), params.Org)
	if err != nil {
		return nil, err
	}
	f, err := s.newFeedView(x, feed.Of{Org: o.ID, Public: true})
	if err != nil {
		return nil, err
	}
	return nil, s.feedPage(ctx, x, f, orgPath(o, "/events"), params.PerPage.Value, params.Page.Value)
}

// ActivityListEventsForAuthenticatedUser is GET /users/{username}/events: what a
// user did, with what is private for that user alone.
func (s *service) ActivityListEventsForAuthenticatedUser(ctx context.Context, params oas.ActivityListEventsForAuthenticatedUserParams) (jx.Raw, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	public := !strings.EqualFold(string(v), params.Username)
	return nil, s.userEvents(ctx, x, params.Username, public, "", params.PerPage.Value, params.Page.Value)
}

// ActivityListPublicEventsForUser is GET /users/{username}/events/public: the
// public part of it, whoever asks.
func (s *service) ActivityListPublicEventsForUser(ctx context.Context, params oas.ActivityListPublicEventsForUserParams) (jx.Raw, error) {
	return nil, s.userEvents(ctx, exchangeFrom(ctx), params.Username, true, "/public", params.PerPage.Value, params.Page.Value)
}

func (s *service) userEvents(ctx context.Context, x *exchange, login string, public bool, tail, perPage, page string) error {
	const notAUser = "the events of an account that is no user's (open question E11)"
	if strings.HasSuffix(login, orgdomain.BotSuffix) {
		return x.notImplemented(notAUser)
	}
	a, err := s.reader.Owner(ctx, login)
	if errors.Is(err, orgproj.ErrNotFound) {
		return x.notFound()
	}
	if err != nil {
		return fmt.Errorf("the events' user: %w", err)
	}
	if a.Kind != orgproj.KindUser {
		return x.notImplemented(notAUser)
	}
	flagged, err := s.reader.Flagged(ctx, a.Login)
	if err != nil {
		return fmt.Errorf("the events' user: %w", err)
	}
	if flagged {
		return x.notImplemented("the events of a user GitHub has flagged (open question E12)")
	}
	f, err := s.newFeedView(x, feed.Of{Actor: a.ID, Public: public})
	if err != nil {
		return err
	}
	return s.feedPage(ctx, x, f, "/user/"+strconv.FormatInt(a.ID, 10)+"/events"+tail, perPage, page)
}
