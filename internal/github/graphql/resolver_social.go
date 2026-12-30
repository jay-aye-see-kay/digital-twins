package graphql

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The follow, public key and social account fields card 068 serves
// (docs/graphql-organisation.md). None was captured: the lists agree with
// REST's GET /users/{username}/followers, /following, /keys and
// /social_accounts (the agreement suite), and the rest is believed from the
// schema's descriptions.

func (u userResolver) notFoundUser(obj *model.User) string {
	return "Could not resolve to a User with the login of '" + obj.Login + "'."
}

// followPage is a page of a follow list as GraphQL's connections hold it.
func (u userResolver) followPage(ctx context.Context, obj *model.User, field string, after, before *string, first, last *int,
	list func(context.Context, string, projection.PageArgs) (projection.Paged[orgproj.Account], error),
) ([]*model.User, []*model.UserEdge, *model.PageInfo, int, error) {
	p, err := connArgs{first: first, last: last, after: after, before: before, field: field, named: true}.page(ctx)
	if err != nil {
		return nil, nil, nil, 0, err
	}
	page, err := list(ctx, obj.Login, p)
	if err != nil {
		return nil, nil, nil, 0, cursorError(fail(err, u.notFoundUser(obj)), p)
	}
	nodes, edges := mapPage(page, userModel, func(cursor string, n *model.User) *model.UserEdge {
		return &model.UserEdge{Cursor: cursor, Node: n}
	})
	return nodes, edges, pageInfo(page), page.Total, nil
}

// Followers are the users who follow the user, in the order they followed,
// as REST's GET /users/{username}/followers.
func (u userResolver) Followers(ctx context.Context, obj *model.User, after, before *string, first, last *int) (*model.FollowerConnection, error) {
	nodes, edges, info, total, err := u.followPage(ctx, obj, "followers", after, before, first, last, u.r.reader.Followers)
	if err != nil {
		return nil, err
	}
	return &model.FollowerConnection{Edges: edges, Nodes: nodes, PageInfo: info, TotalCount: total}, nil
}

// Following are the users the user follows (organisations they follow
// aren't users, so aren't in it), as REST's GET /users/{username}/following.
func (u userResolver) Following(ctx context.Context, obj *model.User, after, before *string, first, last *int) (*model.FollowingConnection, error) {
	nodes, edges, info, total, err := u.followPage(ctx, obj, "following", after, before, first, last, u.r.reader.Following)
	if err != nil {
		return nil, err
	}
	return &model.FollowingConnection{Edges: edges, Nodes: nodes, PageInfo: info, TotalCount: total}, nil
}

// follows says whether follower follows target, as the reader does.
func (r *Resolver) follows(ctx context.Context, follower, target string) (bool, error) {
	ok, err := r.reader.Follows(ctx, follower, target)
	if err != nil {
		return false, fmt.Errorf("twin: %w", err)
	}
	return ok, nil
}

// IsFollowingViewer is whether the user follows the viewer. An App's bot is
// followed by no one.
func (u userResolver) IsFollowingViewer(ctx context.Context, obj *model.User) (bool, error) {
	v := viewerOf(ctx)
	if v == "" || isBot(v) {
		return false, nil
	}
	return u.r.follows(ctx, obj.Login, string(v))
}

// ViewerIsFollowing is whether the viewer follows the user. A bot follows
// no one.
func (u userResolver) ViewerIsFollowing(ctx context.Context, obj *model.User) (bool, error) {
	v := viewerOf(ctx)
	if v == "" || isBot(v) {
		return false, nil
	}
	return u.r.follows(ctx, string(v), obj.Login)
}

// ViewerCanFollow is whether the viewer may follow the user: a user may
// follow anyone but themselves and a user who has blocked them (card 078's
// blocks, as orgdomain.UserFollowed refuses); an App's bot follows no one.
// Believed: no capture asks for it.
func (u userResolver) ViewerCanFollow(ctx context.Context, obj *model.User) (bool, error) {
	v := viewerOf(ctx)
	if v == "" || isBot(v) || strings.EqualFold(string(v), obj.Login) || obj.DatabaseID == nil {
		return false, nil
	}
	blocked, err := u.r.reader.IsBlocked(ctx, int64(*obj.DatabaseID), string(v))
	if err != nil {
		return false, fmt.Errorf("twin: %w", err)
	}
	return !blocked, nil
}

// ViewerIsFollowing is whether the viewer follows the organisation.
func (o organizationResolver) ViewerIsFollowing(ctx context.Context, obj *model.Organization) (bool, error) {
	v := viewerOf(ctx)
	if v == "" || isBot(v) {
		return false, nil
	}
	return o.r.follows(ctx, string(v), obj.Login)
}

// publicKeyModel is a key as GraphQL's PublicKey: its creation, update and
// read-only flag only to its owner ("Values will be null for keys not owned
// by the user"), and accessedAt null to everyone, as nothing uses a key.
// A key is never edited, so it was last updated when it was added.
func publicKeyModel(k orgproj.SSHKey, v orgproj.Viewer) *model.PublicKey {
	m := &model.PublicKey{ID: ids.Node(ids.PublicKey, k.ID), Key: string(k.Key), Fingerprint: k.Key.Fingerprint()}
	if v != "" && strings.EqualFold(string(v), k.Owner.Login) {
		created := timestamp(k.CreatedAt)
		m.CreatedAt, m.UpdatedAt, m.IsReadOnly = &created, &created, &k.ReadOnly
	}
	return m
}

// PublicKeys are the user's SSH authentication keys by ID, as REST's GET
// /users/{username}/keys. Signing keys aren't in it: GraphQL has none.
func (u userResolver) PublicKeys(ctx context.Context, obj *model.User, after, before *string, first, last *int) (*model.PublicKeyConnection, error) {
	p, err := connArgs{first: first, last: last, after: after, before: before, field: "publicKeys", named: true}.page(ctx)
	if err != nil {
		return nil, err
	}
	page, err := u.r.reader.SSHKeys(ctx, obj.Login, orgdomain.SSHAuthentication, p)
	if err != nil {
		return nil, cursorError(fail(err, u.notFoundUser(obj)), p)
	}
	v := viewerOf(ctx)
	nodes, edges := mapPage(page, func(k orgproj.SSHKey) *model.PublicKey { return publicKeyModel(k, v) },
		func(cursor string, n *model.PublicKey) *model.PublicKeyEdge {
			return &model.PublicKeyEdge{Cursor: cursor, Node: n}
		})
	return &model.PublicKeyConnection{Edges: edges, Nodes: nodes, PageInfo: pageInfo(page), TotalCount: page.Total}, nil
}

// publicKeyNode is a PublicKey by its node ID, to anyone who may read users.
func (r *Resolver) publicKeyNode(ctx context.Context, id int64) (model.Node, error) {
	k, err := r.reader.SSHKeyByID(ctx, id, orgdomain.SSHAuthentication)
	if err != nil {
		return nil, err
	}
	return publicKeyModel(k, viewerOf(ctx)), nil
}

// socialDisplayName is a social account's name as the profile shows it,
// believed from GitHub's profile pages (no capture has one): "@name" for a
// Twitter account, "@name@host" for a Mastodon one, and otherwise the URL
// without its scheme, "www." or a trailing slash.
func socialDisplayName(a orgproj.SocialAccount) string {
	u, err := url.Parse(a.URL)
	if err != nil {
		return a.URL
	}
	path := strings.TrimSuffix(u.Path, "/")
	switch a.Provider { //nolint:exhaustive // the rest show the URL
	case orgdomain.SocialTwitter:
		if name := strings.TrimPrefix(path, "/"); name != "" && !strings.Contains(name, "/") {
			return "@" + name
		}
	case orgdomain.SocialMastodon:
		return strings.TrimPrefix(path, "/") + "@" + u.Host
	}
	return strings.TrimPrefix(u.Host, "www.") + path
}

func socialModel(a orgproj.SocialAccount) *model.SocialAccount {
	return &model.SocialAccount{
		DisplayName: socialDisplayName(a), Provider: model.SocialAccountProvider(strings.ToUpper(string(a.Provider))), URL: a.URL,
	}
}

// SocialAccounts are the user's social accounts in the order they appear on
// the profile, as REST's GET /users/{username}/social_accounts.
func (u userResolver) SocialAccounts(ctx context.Context, obj *model.User, after, before *string, first, last *int) (*model.SocialAccountConnection, error) {
	p, err := connArgs{first: first, last: last, after: after, before: before, field: "socialAccounts", named: true}.page(ctx)
	if err != nil {
		return nil, err
	}
	page, err := u.r.reader.SocialAccounts(ctx, obj.Login, p)
	if err != nil {
		return nil, cursorError(fail(err, u.notFoundUser(obj)), p)
	}
	nodes, edges := mapPage(page, socialModel,
		func(cursor string, n *model.SocialAccount) *model.SocialAccountEdge {
			return &model.SocialAccountEdge{Cursor: cursor, Node: n}
		})
	return &model.SocialAccountConnection{Edges: edges, Nodes: nodes, PageInfo: pageInfo(page), TotalCount: page.Total}, nil
}
