package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/feed"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// The items of the events feed (docs/events-feed.md#an-item): GitHub's `event`
// schema, whose payloads aren't a webhook's, around the objects REST serves.

// FeedItems renders them: the feed.Renderer a twin is given.
type FeedItems struct{}

var _ feed.Renderer = FeedItems{}

// NewFeedItems returns the renderer.
func NewFeedItems() FeedItems { return FeedItems{} }

// feedOrigin stands for the origin of an item's API URLs until it is read
// (atOrigin), as an item is made before anyone asks for it. Its control
// characters are escaped in JSON, and nothing a user can type is written so: a
// backslash of theirs is doubled.
const (
	feedOrigin     = "\x00origin\x00"
	feedOriginJSON = `\u0000origin\u0000`
)

// atOrigin is an item's JSON with its API URLs at the origin.
func atOrigin(body json.RawMessage, api string) (json.RawMessage, error) {
	quoted, err := json.Marshal(api)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrRepresentation, err)
	}
	return bytes.ReplaceAll(body, []byte(feedOriginJSON), quoted[1:len(quoted)-1]), nil
}

// RenderItem implements feed.Renderer.
func (FeedItems) RenderItem(ctx context.Context, w webhook.World, e feed.Entry) (feed.Rendered, bool, error) {
	cred, err := w.Orgs.RepoOwnerCredential(ctx, e.Repo)
	if err != nil {
		return feed.Rendered{}, false, fmt.Errorf("the repository's owner: %w", err)
	}
	out := feed.Rendered{Bodies: map[string]json.RawMessage{}}
	x := &exchange{op: operation{id: "feed " + e.Type}, version: Version20221128, api: feedOrigin, viewer: cred.Viewer, cred: cred}
	ctx = context.WithValue(auth.WithCredential(ctx, cred), exchangeKey{}, x)
	// As for a webhook's payload, no writer and no random source.
	s := &service{reader: w.Orgs, pulls: w.Pulls, packages: w.Packages, clock: momentClock{e.Cause.At}}
	o, err := s.feedItem(ctx, x, e, &out)
	if errors.Is(err, ErrProblem) && x.problem.status == http.StatusNotImplemented {
		return feed.Rendered{}, false, nil
	}
	if errors.Is(err, ErrProblem) {
		return feed.Rendered{}, false, fmt.Errorf("%w: answered %d %s", ErrRepresentation, x.problem.status, x.problem.message)
	}
	if err != nil {
		return feed.Rendered{}, false, err
	}
	for _, version := range []Version{Version20221128, Version20260310} {
		if version == Version20260310 {
			toLatest(o)
		}
		body, err := json.Marshal(o)
		if err != nil {
			return feed.Rendered{}, false, fmt.Errorf("%w: %w", ErrRepresentation, err)
		}
		out.Bodies[string(version)] = body
	}
	return out, true, nil
}

// toLatest makes an item of the first version one of the latest, as making it is most of what a
// write costs: of all that an item has, only an issue's assignee went.
func toLatest(o *obj) {
	if payload, ok := o.vals["payload"].(*obj); ok {
		if issue, ok := payload.vals["issue"].(*obj); ok {
			issue.without("assignee")
		}
	}
}

// feedItem is the whole item, and notes in out whose and what it is.
func (s *service) feedItem(ctx context.Context, x *exchange, e feed.Entry, out *feed.Rendered) (*obj, error) {
	actor, err := s.feedActor(ctx, x, e.Cause.Actor)
	if err != nil {
		return nil, err
	}
	r, err := s.reader.RepoByID(ctx, x.viewer, e.Repo)
	if err != nil {
		return nil, fmt.Errorf("the item's repository: %w", err)
	}
	payload, err := s.feedPayload(ctx, x, e)
	if err != nil {
		return nil, err
	}
	out.Actor, out.ActorID, out.Public = actor.Login, actor.ID, !r.Private()
	who := newObj().set("id", actor.ID).set("login", actor.Login)
	// The login without [bot], for a bot, isn't in GitHub's description: left out
	// (open question E8).
	who.setIf(actor.Kind == orgproj.KindUser, "display_login", actor.Login)
	_, av := accountPage(actor)
	o := newObj().set("id", strconv.FormatInt(e.ID, 10)).set("type", e.Type).
		set("actor", who.set("gravatar_id", gravatarID).set("url", x.userAPI(actor)).set("avatar_url", av)).
		set("repo", newObj().set("id", r.ID).set("name", r.FullName()).set("url", x.repoAPI(r.FullName()))).
		set("payload", payload).set("public", out.Public).set("created_at", timestamp(e.Cause.At))
	if r.Owner.Kind == orgproj.KindOrganization {
		out.Org = r.Owner.ID
		// Its avatar has no version, in the description's examples.
		o.set("org", newObj().set("id", r.Owner.ID).set("login", r.Owner.Login).set("gravatar_id", gravatarID).
			set("url", x.orgAPI(r.Owner)).set("avatar_url", strings.TrimSuffix(avatar(r.Owner.ID), "v=4")))
	}
	return o, nil
}

// feedActor is who caused the event. The harness causes some, and is nobody on
// GitHub.
func (s *service) feedActor(ctx context.Context, x *exchange, login string) (orgproj.Actor, error) {
	read := s.reader.User
	if strings.HasSuffix(login, orgdomain.BotSuffix) {
		read = s.reader.Bot
	}
	a, err := read(ctx, login)
	if errors.Is(err, orgproj.ErrNotFound) {
		return orgproj.Actor{}, x.notImplemented("an event by " + login + ", who has no account")
	}
	if err != nil {
		return orgproj.Actor{}, fmt.Errorf("the item's actor: %w", err)
	}
	return a.Actor, nil
}

func (s *service) feedPayload(ctx context.Context, x *exchange, e feed.Entry) (*obj, error) {
	p := webhook.Payload{
		Event: e.Event, Action: e.Action, Seq: e.Cause.Seq, At: e.Cause.At, Sender: e.Cause.Actor,
		Credential: x.cred, Repo: e.Repo, About: e.About,
	}
	switch e.Type {
	case feed.Push:
		return feedPush(e)
	case feed.Create, feed.Delete:
		return feedRef(ctx, s, x, p)
	case feed.Watch:
		return newObj().set("action", e.Action), nil
	case feed.Public:
		return newObj(), nil
	case feed.Issues:
		return feedAction(ctx, s, x, p, issuesPayload)
	case feed.IssueComment:
		return feedAction(ctx, s, x, p, issueCommentPayload)
	case feed.CommitComment:
		return feedAction(ctx, s, x, p, commitCommentPayload)
	case feed.PullRequest:
		return s.feedPull(ctx, x, e)
	case feed.Release:
		return feedAction(ctx, s, x, p, releasePayload)
	}
	return nil, fmt.Errorf("%w: no payload of a %s", ErrRepresentation, e.Type)
}

// feedAction is a payload with the members a webhook's own has, after the action.
func feedAction(ctx context.Context, s *service, x *exchange, p webhook.Payload, build payloadBuilder) (*obj, error) {
	own, err := build(ctx, s, x, p)
	if err != nil {
		return nil, err
	}
	o := newObj().set("action", p.Action)
	for _, k := range own.keys {
		o.set(k, own.vals[k])
	}
	return o, nil
}

// feedPush is a push-event: no commits, which GitHub's description no longer has.
// push_id is the item's own ID (twin).
func feedPush(e feed.Entry) (*obj, error) {
	about, ok := e.About.(webhook.AboutPush)
	if !ok {
		return nil, fmt.Errorf("%w: a push about a %T", ErrRepresentation, e.About)
	}
	return newObj().set("repository_id", e.Repo).set("push_id", e.ID).
		set("ref", about.Ref).set("head", about.After).set("before", about.Before), nil
}

// feedRef is a create-event or a delete-event: the webhook's members, and the
// ref's full name.
func feedRef(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	own, err := refPayload(ctx, s, x, p)
	if err != nil {
		return nil, err
	}
	about, _ := p.About.(webhook.AboutRef) // refPayload has checked it
	full := "refs/heads/" + about.Name
	if about.Tag {
		full = "refs/tags/" + about.Name
	}
	o := newObj()
	for _, k := range own.keys {
		o.set(k, own.vals[k])
		o.setIf(k == "ref_type", "full_ref", full)
	}
	return o, nil
}

// feedPull is a pull-request-event, whose pull request is a pull-request-minimal.
func (s *service) feedPull(ctx context.Context, x *exchange, e feed.Entry) (*obj, error) {
	about, ok := e.About.(webhook.AboutPull)
	if !ok {
		return nil, fmt.Errorf("%w: a pull request event about a %T", ErrRepresentation, e.About)
	}
	p, err := s.pulls.PullByID(ctx, x.viewer, about.Pull)
	if err != nil {
		return nil, fmt.Errorf("the item's pull request: %w", err)
	}
	if p.MergedAt != nil {
		return nil, x.notImplemented("the event of a pull request merged (open question E4)")
	}
	if p.HeadRepository == nil {
		return nil, x.notImplemented("the event of a pull request whose fork is gone (open question E5)")
	}
	branch := func(ref, sha string, r orgproj.Repo) *obj {
		return newObj().set("ref", ref).set("sha", sha).
			set("repo", newObj().set("id", r.ID).set("url", x.repoAPI(r.FullName())).set("name", r.Name))
	}
	return newObj().set("action", e.Action).set("number", p.Number).
		set("pull_request", newObj().set("id", p.ID).set("number", p.Number).set("url", x.pullURLs(p.PullRef).self).
			set("head", branch(p.HeadBranch, p.HeadSHA, *p.HeadRepository)).
			set("base", branch(p.BaseBranch, p.BaseSHA, p.Repository))), nil
}
