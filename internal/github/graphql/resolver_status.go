package graphql

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/emoji"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// A user's status (card 080): User.status, Organization.memberStatuses and
// the UserStatus they hold, set by changeUserStatus (mutation_profile.go).
// Believed from the schema's descriptions, none recorded: a status limited
// to an organisation is its members' to see (and the user's), one past its
// expiresAt is no one's, and memberStatuses holds the public statuses and
// this organisation's of the members the viewer sees, newest first.
// emojiHTML is null without an emoji, and the emoji in a div with one
// (EmojiHTML).

// UserStatus implements exec.ResolverRoot.
func (r *Resolver) UserStatus() exec.UserStatusResolver { return userStatusResolver{r: r} }

type userStatusResolver struct {
	UnimplementedUserStatus
	r *Resolver
}

// statusModel is a status. Its organisation is resolved when asked for
// (userStatusResolver.Organization), as the viewer sees it.
func statusModel(s orgproj.UserStatus) *model.UserStatus {
	m := &model.UserStatus{
		ID: ids.Node(ids.UserStatus, s.ID), CreatedAt: timestamp(s.CreatedAt), UpdatedAt: timestamp(s.UpdatedAt),
		Emoji: s.Emoji, Message: s.Message, IndicatesLimitedAvailability: s.LimitedAvailability, User: userModel(s.User),
	}
	if s.ExpiresAt != nil {
		m.ExpiresAt = new(timestamp(*s.ExpiresAt))
	}
	if s.Org != nil {
		m.Organization = &model.Organization{Login: s.Org.Login} // a stub the resolver reads
	}
	return m
}

// Organization is the organisation whose members alone see the status, or
// null for a public one.
func (u userStatusResolver) Organization(ctx context.Context, obj *model.UserStatus) (*model.Organization, error) {
	if obj.Organization == nil {
		return nil, nil //nolint:nilnil // null: a status everyone sees
	}
	o, err := u.r.reader.Org(ctx, viewerOf(ctx), obj.Organization.Login)
	if err != nil {
		return nil, fail(err, "Could not resolve to an Organization with the login of '"+obj.Organization.Login+"'.")
	}
	return orgModel(o), nil
}

// Status is the user's status as the viewer may see it, or null.
func (u userResolver) Status(ctx context.Context, obj *model.User) (*model.UserStatus, error) {
	s, ok, err := u.r.reader.Status(ctx, viewerOf(ctx), obj.Login)
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, nil //nolint:nilnil // null: an organisation, or a bot, has no status
	}
	if err != nil {
		return nil, fail(err, u.notFoundUser(obj))
	}
	if !ok {
		return nil, nil //nolint:nilnil // null: no status the viewer may see
	}
	return statusModel(s), nil
}

// MemberStatuses are the statuses of the organisation's members the viewer
// may see, ordered by when they were updated (newest first by default, as
// the schema's orderBy default).
func (o organizationResolver) MemberStatuses(ctx context.Context, obj *model.Organization, after, before *string, first, last *int, orderBy *model.UserStatusOrder) (*model.UserStatusConnection, error) {
	p, err := connArgs{first: first, last: last, after: after, before: before, field: "memberStatuses", named: true}.page(ctx)
	if err != nil {
		return nil, err
	}
	q := orgproj.StatusQuery{Page: p}
	if orderBy != nil {
		q.Ascending = orderBy.Direction == model.OrderDirectionAsc
	}
	page, err := o.r.reader.MemberStatuses(ctx, viewerOf(ctx), obj.Login, q)
	if err != nil {
		return nil, cursorError(fail(err, "Could not resolve to an Organization with the login of '"+obj.Login+"'."), p)
	}
	return statusConnection(page), nil
}

// statusConnection is a page of statuses.
func statusConnection(page projection.Paged[orgproj.UserStatus]) *model.UserStatusConnection {
	nodes, edges := mapPage(page, statusModel, func(cursor string, n *model.UserStatus) *model.UserStatusEdge {
		return &model.UserStatusEdge{Cursor: cursor, Node: n}
	})
	return &model.UserStatusConnection{Edges: edges, Nodes: nodes, PageInfo: pageInfo(page), TotalCount: page.Total}
}

// EmojiHTML is the status's emoji as GitHub renders it, null without one:
// the Unicode emoji its shortcode stands for in gemoji, in a div (captured:
// org-writes-graphql 036, ":books:" was "<div>📚</div>"). One gemoji doesn't
// have (GitHub's custom emoji, which it renders as images) is not
// implemented.
func (userStatusResolver) EmojiHTML(_ context.Context, obj *model.UserStatus) (*string, error) {
	if obj.Emoji == nil {
		return nil, nil //nolint:nilnil // no emoji: null, without an error
	}
	u, ok := emoji.Unicode(*obj.Emoji)
	if !ok {
		return nil, notImplementedArg("UserStatus.emojiHTML of an emoji gemoji doesn't have (" + *obj.Emoji + ": GitHub's custom emoji are images)")
	}
	html := "<div>" + u + "</div>"
	return &html, nil
}

// statusNode is node(id:) of a status the viewer may see.
func (r *Resolver) statusNode(ctx context.Context, v orgproj.Viewer, n int64) (model.Node, error) {
	s, err := r.reader.StatusByID(ctx, v, n)
	if err != nil {
		return nil, fmt.Errorf("twin: %w", err)
	}
	return statusModel(s), nil
}
