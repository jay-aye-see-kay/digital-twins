package rest

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The follow, key and social account reads card 068 adds
// (docs/rest-organisation.md#follows-keys-and-social-accounts). Captured
// (org-users, 2026-12-03, every persona and both versions) only as empty
// lists, 404 checks, and the 404 of the key reads to tokens without the key
// scopes; every non-empty body is believed from GitHub's description.

// The scopes the viewer's key lists need (captured: X-Accepted-OAuth-Scopes
// on their 404s names the admin, write and read scopes; read is included in
// the others).
const (
	publicKeyScope  orgdomain.Scope = "read:public_key"
	signingKeyScope orgdomain.Scope = "read:ssh_signing_key"
)

// follows are an account's REST followers and following counts.
type follows struct{ followers, following int }

func (s *service) follows(ctx context.Context, id int64) (follows, error) {
	followers, following, err := s.reader.FollowCounts(ctx, id)
	if err != nil {
		return follows{}, fmt.Errorf("follow counts: %w", err)
	}
	return follows{followers, following}, nil
}

// followList is one page of a follow list, or the operation's 404 for an
// unknown account.
func (s *service) followList(ctx context.Context, x *exchange, login, path string, perPage, page string,
	list func(context.Context, string, projection.PageArgs) (projection.Paged[orgproj.Account], error),
) ([]oas.SimpleUser, oas.OptString, error) {
	p, err := x.paginate(perPage, page)
	if err != nil {
		return nil, oas.OptString{}, err
	}
	got, err := list(ctx, login, p.args())
	switch {
	case errors.Is(err, orgproj.ErrNotFound):
		return nil, oas.OptString{}, x.notFound()
	case err != nil:
		return nil, oas.OptString{}, fmt.Errorf("follows: %w", err)
	}
	items, err := x.simpleUsers(got.Items)
	if err != nil {
		return nil, oas.OptString{}, err
	}
	return items, optLink(x.link(path, p, got.Total)), nil
}

// UsersListFollowersForAuthenticatedUser is GET /user/followers: the users
// who follow the viewer, in the order they followed (orgproj.Reader.Followers).
func (s *service) UsersListFollowersForAuthenticatedUser(ctx context.Context, params oas.UsersListFollowersForAuthenticatedUserParams) (oas.UsersListFollowersForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	a, err := s.user(ctx, x, v, genericDocs)
	if err != nil {
		return nil, err
	}
	items, link, err := s.followList(ctx, x, a.Login, "/user/followers", params.PerPage.Value, params.Page.Value, s.reader.Followers)
	if err != nil {
		return nil, err
	}
	return &oas.UsersListFollowersForAuthenticatedUserOKHeaders{Link: link, Response: items}, nil
}

// UsersListFollowedByAuthenticatedUser is GET /user/following: the users the
// viewer follows.
func (s *service) UsersListFollowedByAuthenticatedUser(ctx context.Context, params oas.UsersListFollowedByAuthenticatedUserParams) (oas.UsersListFollowedByAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	a, err := s.user(ctx, x, v, genericDocs)
	if err != nil {
		return nil, err
	}
	items, link, err := s.followList(ctx, x, a.Login, "/user/following", params.PerPage.Value, params.Page.Value, s.reader.Following)
	if err != nil {
		return nil, err
	}
	return &oas.UsersListFollowedByAuthenticatedUserOKHeaders{Link: link, Response: items}, nil
}

// UsersCheckPersonIsFollowedByAuthenticated is GET /user/following/{username}:
// 204 if the viewer follows the user (or organisation), else 404 with the
// operation's documentation URL (captured: org-users 369 and the like, the
// personas following no one).
func (s *service) UsersCheckPersonIsFollowedByAuthenticated(ctx context.Context, params oas.UsersCheckPersonIsFollowedByAuthenticatedParams) (oas.UsersCheckPersonIsFollowedByAuthenticatedRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	a, err := s.user(ctx, x, v, genericDocs)
	if err != nil {
		return nil, err
	}
	follows, err := s.reader.Follows(ctx, a.Login, params.Username)
	if err != nil {
		return nil, fmt.Errorf("follow: %w", err)
	}
	if !follows {
		return nil, x.notFound()
	}
	return &oas.UsersCheckPersonIsFollowedByAuthenticatedNoContent{}, nil
}

// UsersListFollowersForUser is GET /users/{username}/followers, to anyone.
func (s *service) UsersListFollowersForUser(ctx context.Context, params oas.UsersListFollowersForUserParams) (*oas.UsersListFollowersForUserOKHeaders, error) {
	x := exchangeFrom(ctx)
	items, link, err := s.followList(ctx, x, params.Username, "/users/"+params.Username+"/followers", params.PerPage.Value, params.Page.Value, s.reader.Followers)
	if err != nil {
		return nil, err
	}
	return &oas.UsersListFollowersForUserOKHeaders{Link: link, Response: items}, nil
}

// UsersListFollowingForUser is GET /users/{username}/following, to anyone.
func (s *service) UsersListFollowingForUser(ctx context.Context, params oas.UsersListFollowingForUserParams) (*oas.UsersListFollowingForUserOKHeaders, error) {
	x := exchangeFrom(ctx)
	items, link, err := s.followList(ctx, x, params.Username, "/users/"+params.Username+"/following", params.PerPage.Value, params.Page.Value, s.reader.Following)
	if err != nil {
		return nil, err
	}
	return &oas.UsersListFollowingForUserOKHeaders{Link: link, Response: items}, nil
}

// UsersCheckFollowingForUser is GET /users/{username}/following/{target_user}:
// 204 if the one follows the other, else 404 (captured: org-users 175 and
// 176, with the operation's documentation URL), to anyone.
func (s *service) UsersCheckFollowingForUser(ctx context.Context, params oas.UsersCheckFollowingForUserParams) (oas.UsersCheckFollowingForUserRes, error) {
	x := exchangeFrom(ctx)
	follows, err := s.reader.Follows(ctx, params.Username, params.TargetUser)
	if err != nil {
		return nil, fmt.Errorf("follow: %w", err)
	}
	if !follows {
		return nil, x.notFound()
	}
	return &oas.UsersCheckFollowingForUserNoContent{}, nil
}

// keyViewer is the viewer of one of the /user key reads: signed in, a user,
// and with a token that has the scope, or the operation's 404 (captured for
// every persona, none of whose tokens has a key scope).
func (s *service) keyViewer(ctx context.Context, x *exchange, scope orgdomain.Scope) (orgproj.Account, error) {
	a, err := s.user(ctx, x, auth.ViewerFrom(ctx), genericDocs)
	if err != nil {
		return orgproj.Account{}, err
	}
	if !orgdomain.Grants(auth.CredentialFrom(ctx).Scopes, scope) {
		return orgproj.Account{}, x.notFound()
	}
	return a, nil
}

// keyPage is one page of a user's keys for the use.
func (s *service) keyPage(ctx context.Context, x *exchange, login, path string, use orgdomain.SSHKeyUse, perPage, page string) ([]orgproj.SSHKey, oas.OptString, error) {
	p, err := x.paginate(perPage, page)
	if err != nil {
		return nil, oas.OptString{}, err
	}
	got, err := s.reader.SSHKeys(ctx, login, use, p.args())
	switch {
	case errors.Is(err, orgproj.ErrNotFound):
		return nil, oas.OptString{}, x.notFound()
	case err != nil:
		return nil, oas.OptString{}, fmt.Errorf("ssh keys: %w", err)
	}
	return got.Items, optLink(x.link(path, p, got.Total)), nil
}

// keyVerified is a user's key's verified: true. GitHub marks a key
// unverified only when it asks the owner to approve it again after an audit
// (GitHub's docs, "Reviewing your SSH keys"), which nothing in the model
// does. Believed: no capture lists a key.
func keyVerified(orgproj.SSHKey) bool { return true }

// publicKey is GitHub's key: a viewer's own authentication key, with its
// URL. last_used is null: nothing uses a key, as the twin serves no git over
// SSH.
func (x *exchange) publicKey(k orgproj.SSHKey) oas.Key {
	return oas.Key{
		Key: string(k.Key), ID: k.ID, URL: x.api + "/user/keys/" + strconv.FormatInt(k.ID, 10), Title: k.Title,
		CreatedAt: k.CreatedAt, Verified: keyVerified(k), ReadOnly: k.ReadOnly, LastUsed: oas.OptNilDateTime{Set: true, Null: true},
	}
}

// UsersListPublicSSHKeysForAuthenticatedUser is GET /user/keys: the viewer's
// authentication keys, by ID, with read:public_key (believed past the 404).
func (s *service) UsersListPublicSSHKeysForAuthenticatedUser(ctx context.Context, params oas.UsersListPublicSSHKeysForAuthenticatedUserParams) (oas.UsersListPublicSSHKeysForAuthenticatedUserRes, error) {
	x := exchangeFrom(ctx)
	a, err := s.keyViewer(ctx, x, publicKeyScope)
	if err != nil {
		return nil, err
	}
	keys, link, err := s.keyPage(ctx, x, a.Login, "/user/keys", orgdomain.SSHAuthentication, params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	out := make([]oas.Key, len(keys))
	for i, k := range keys {
		out[i] = x.publicKey(k)
	}
	return &oas.UsersListPublicSSHKeysForAuthenticatedUserOKHeaders{Link: link, Response: out}, nil
}

// UsersGetPublicSSHKeyForAuthenticatedUser is GET /user/keys/{key_id}: one
// of the viewer's authentication keys, or 404 for any other ID (captured
// for an ID that is no key, to tokens without the scope).
func (s *service) UsersGetPublicSSHKeyForAuthenticatedUser(ctx context.Context, params oas.UsersGetPublicSSHKeyForAuthenticatedUserParams) (oas.UsersGetPublicSSHKeyForAuthenticatedUserRes, error) {
	x := exchangeFrom(ctx)
	a, err := s.keyViewer(ctx, x, publicKeyScope)
	if err != nil {
		return nil, err
	}
	k, err := s.ownKey(ctx, x, a, int64(params.KeyID), orgdomain.SSHAuthentication)
	if err != nil {
		return nil, err
	}
	out := x.publicKey(k)
	return &out, nil
}

// ownKey is the viewer's key with the ID, or the 404 for another's or none.
func (s *service) ownKey(ctx context.Context, x *exchange, a orgproj.Account, id int64, use orgdomain.SSHKeyUse) (orgproj.SSHKey, error) {
	k, err := s.reader.SSHKeyByID(ctx, id, use)
	switch {
	case errors.Is(err, orgproj.ErrNotFound) || (err == nil && k.Owner.ID != a.ID):
		return orgproj.SSHKey{}, x.notFound()
	case err != nil:
		return orgproj.SSHKey{}, fmt.Errorf("ssh key: %w", err)
	}
	return k, nil
}

// UsersListPublicKeysForUser is GET /users/{username}/keys: the user's
// authentication keys, to anyone: ID, key, created_at and last_used, null
// as nothing uses a key (captured: org-writes profile 015).
func (s *service) UsersListPublicKeysForUser(ctx context.Context, params oas.UsersListPublicKeysForUserParams) (*oas.UsersListPublicKeysForUserOKHeaders, error) {
	x := exchangeFrom(ctx)
	keys, link, err := s.keyPage(ctx, x, params.Username, "/users/"+params.Username+"/keys", orgdomain.SSHAuthentication, params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	out := make([]oas.KeySimple, len(keys))
	for i, k := range keys {
		out[i] = oas.KeySimple{ID: int(k.ID), Key: string(k.Key), CreatedAt: oas.NewOptDateTime(k.CreatedAt)}
		out[i].LastUsed.SetToNull()
	}
	return &oas.UsersListPublicKeysForUserOKHeaders{Link: link, Response: out}, nil
}

// signingKey is a signing key as REST shows it, its created_at in local
// time with milliseconds (captured: org-writes profile-1 018), as GitHub
// renders an invitation's.
func signingKey(k orgproj.SSHKey, zone *time.Location) oas.SSHSigningKey {
	return oas.SSHSigningKey{Key: string(k.Key), ID: int(k.ID), Title: k.Title, CreatedAt: localTimestamp(k.CreatedAt, zone)}
}

// signingKeys is signingKey for each key, for the viewer (believed: a list
// renders created_at as one key does; the captured lists were empty).
func (s *service) signingKeys(ctx context.Context, x *exchange, keys []orgproj.SSHKey) ([]oas.SSHSigningKey, error) {
	zone, err := s.zoneOf(ctx, x.viewer)
	if err != nil {
		return nil, err
	}
	out := make([]oas.SSHSigningKey, len(keys))
	for i, k := range keys {
		out[i] = signingKey(k, zone)
	}
	return out, nil
}

// UsersListSSHSigningKeysForAuthenticatedUser is GET /user/ssh_signing_keys:
// the viewer's signing keys, with read:ssh_signing_key.
func (s *service) UsersListSSHSigningKeysForAuthenticatedUser(ctx context.Context, params oas.UsersListSSHSigningKeysForAuthenticatedUserParams) (oas.UsersListSSHSigningKeysForAuthenticatedUserRes, error) {
	x := exchangeFrom(ctx)
	a, err := s.keyViewer(ctx, x, signingKeyScope)
	if err != nil {
		return nil, err
	}
	keys, link, err := s.keyPage(ctx, x, a.Login, "/user/ssh_signing_keys", orgdomain.SSHSigning, params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	out, err := s.signingKeys(ctx, x, keys)
	if err != nil {
		return nil, err
	}
	return &oas.UsersListSSHSigningKeysForAuthenticatedUserOKHeaders{Link: link, Response: out}, nil
}

// UsersGetSSHSigningKeyForAuthenticatedUser is GET
// /user/ssh_signing_keys/{ssh_signing_key_id}: one of the viewer's signing
// keys. Believed to need read:ssh_signing_key as the list does; the captured
// 404 (an ID that is no key) sent no accepted scopes.
func (s *service) UsersGetSSHSigningKeyForAuthenticatedUser(ctx context.Context, params oas.UsersGetSSHSigningKeyForAuthenticatedUserParams) (oas.UsersGetSSHSigningKeyForAuthenticatedUserRes, error) {
	x := exchangeFrom(ctx)
	a, err := s.keyViewer(ctx, x, signingKeyScope)
	if err != nil {
		return nil, err
	}
	k, err := s.ownKey(ctx, x, a, int64(params.SSHSigningKeyID), orgdomain.SSHSigning)
	if err != nil {
		return nil, err
	}
	return new(signingKey(k, a.Zone())), nil
}

// UsersListSSHSigningKeysForUser is GET /users/{username}/ssh_signing_keys,
// to anyone.
func (s *service) UsersListSSHSigningKeysForUser(ctx context.Context, params oas.UsersListSSHSigningKeysForUserParams) (*oas.UsersListSSHSigningKeysForUserOKHeaders, error) {
	x := exchangeFrom(ctx)
	keys, link, err := s.keyPage(ctx, x, params.Username, "/users/"+params.Username+"/ssh_signing_keys", orgdomain.SSHSigning, params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	out, err := s.signingKeys(ctx, x, keys)
	if err != nil {
		return nil, err
	}
	return &oas.UsersListSSHSigningKeysForUserOKHeaders{Link: link, Response: out}, nil
}

// socialPage is one page of a user's social accounts.
func (s *service) socialPage(ctx context.Context, x *exchange, login, path, perPage, page string) ([]oas.SocialAccount, oas.OptString, error) {
	p, err := x.paginate(perPage, page)
	if err != nil {
		return nil, oas.OptString{}, err
	}
	got, err := s.reader.SocialAccounts(ctx, login, p.args())
	switch {
	case errors.Is(err, orgproj.ErrNotFound):
		return nil, oas.OptString{}, x.notFound()
	case err != nil:
		return nil, oas.OptString{}, fmt.Errorf("social accounts: %w", err)
	}
	out := make([]oas.SocialAccount, len(got.Items))
	for i, a := range got.Items {
		out[i] = oas.SocialAccount{Provider: string(a.Provider), URL: a.URL}
	}
	return out, optLink(x.link(path, p, got.Total)), nil
}

// UsersListSocialAccountsForAuthenticatedUser is GET /user/social_accounts:
// the viewer's, with no scope needed (captured: 200 with [] and an empty
// X-Accepted-OAuth-Scopes for every persona).
func (s *service) UsersListSocialAccountsForAuthenticatedUser(ctx context.Context, params oas.UsersListSocialAccountsForAuthenticatedUserParams) (oas.UsersListSocialAccountsForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	a, err := s.user(ctx, x, v, genericDocs)
	if err != nil {
		return nil, err
	}
	out, link, err := s.socialPage(ctx, x, a.Login, "/user/social_accounts", params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	return &oas.UsersListSocialAccountsForAuthenticatedUserOKHeaders{Link: link, Response: out}, nil
}

// UsersListSocialAccountsForUser is GET /users/{username}/social_accounts,
// to anyone.
func (s *service) UsersListSocialAccountsForUser(ctx context.Context, params oas.UsersListSocialAccountsForUserParams) (*oas.UsersListSocialAccountsForUserOKHeaders, error) {
	x := exchangeFrom(ctx)
	out, link, err := s.socialPage(ctx, x, params.Username, "/users/"+params.Username+"/social_accounts", params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	return &oas.UsersListSocialAccountsForUserOKHeaders{Link: link, Response: out}, nil
}
