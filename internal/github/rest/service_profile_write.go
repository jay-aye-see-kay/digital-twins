package rest

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The viewer's own profile writes (card 080), as command handlers
// (write.go): the profile, the primary address's visibility, SSH
// authentication and signing keys, and social accounts. Every one is the
// viewer's alone (/user/...), refused to an installation token (botWrites),
// and 404 to a classic token without the scope, as the key reads answer
// (captured: org-users, every persona). Everything else is believed from
// GitHub's descriptions and docs; no capture writes a profile, and
// org-writes.sh's profile_pass records them. docs/rest-organisation.md#profile-writes.

// The scopes the writes need (believed, from GitHub's docs on each: an
// admin scope includes its write scope, orgdomain.Grants).
const (
	writePublicKeyScope  orgdomain.Scope = "write:public_key"
	adminPublicKeyScope  orgdomain.Scope = "admin:public_key"
	writeSigningKeyScope orgdomain.Scope = "write:ssh_signing_key"
	adminSigningKeyScope orgdomain.Scope = "admin:ssh_signing_key"
)

// The refusals' wording. Believed: "key is already in use" and the
// invalid key's are GitHub's long-standing answers to POST /user/keys
// (widely quoted, not captured); the rest are the twin's, in GitHub's 422
// shape, until org-writes.sh records them.
const (
	msgKeyInUse           = "key is already in use"
	msgKeyInvalid         = "key is invalid. You must supply a key in OpenSSH public key format"
	msgEmailNotVerified   = "profile_email must be one of the user's verified email addresses"
	msgNoPrimaryEmail     = "You must have a primary email address"
	msgSocialInvalid      = "account_urls must be http or https URLs, each named once"
	msgSocialTaken        = "account_urls already has one of these social accounts"
	msgSocialTooMany      = "You can have at most 4 social accounts"
	msgSocialNotLinked    = "account_urls has a social account that isn't on your profile"
	resourceUser          = "User"
	resourcePublicKey     = "PublicKey"
	resourceSigningKey    = "SshSigningKey"
	resourceSocialAccount = "SocialAccount"
	fieldKey              = "key"
	fieldAccountURLs      = "account_urls"
)

// selfWriter is the viewer of one of these writes, after the write gate: a
// user, with a token that has one of scopes, or the operation's 404.
func (s *service) selfWriter(ctx context.Context, x *exchange, v auth.Viewer, scopes ...orgdomain.Scope) (orgproj.Account, error) {
	if err := s.writeGate(x, v); err != nil {
		return orgproj.Account{}, err
	}
	a, err := s.user(ctx, x, v, genericDocs)
	if err != nil {
		return orgproj.Account{}, err
	}
	if err := x.requireScope(x.notFound, scopes...); err != nil {
		return orgproj.Account{}, err
	}
	return a, nil
}

// invalidField is a 422 "Validation Failed" with one custom error on the
// field (GitHub's shape for the writes' refusals).
func (x *exchange) invalidField(resource, field, message string) func() error {
	return func() error {
		return x.validationFailed(msgValidationFailed, fieldError{Resource: resource, Code: codeCustom, Field: field, Message: message})
	}
}

// UsersUpdateAuthenticated is PATCH /user: the viewer changes their profile
// and gets it back as GET /user shows it, 200. Only what differs from the
// profile now appends (the PATCH rule: nothing sent, or nothing new, appends
// nothing); an empty string clears a field, and so does a null
// twitter_username. A public email must be one of the viewer's verified
// addresses, else 422 (captured: org-writes profile-1 005).
//
// It answers the private-user, as GET /user does a token with the user
// scope, which this needs, but without notification_email (captured:
// org-writes profile-1 002 and 006).
func (s *service) UsersUpdateAuthenticated(ctx context.Context, req oas.OptUsersUpdateAuthenticatedReq) (oas.UsersUpdateAuthenticatedRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	a, err := s.selfWriter(ctx, x, v, scopeUser)
	if err != nil {
		return nil, err
	}
	b := req.Value
	prof, err := s.reader.Profile(ctx, a.ID)
	if err != nil {
		return nil, fmt.Errorf("profile: %w", err)
	}
	p := orgdomain.UserProfileChanged{
		Login: a.Login,
		Name:  unlessSame(sentString(b.Name.Get()), a.Name), Email: unlessSame(sentString(b.Email.Get()), a.Email),
		Bio: unlessSame(sentString(b.Bio.Get()), a.Description), Location: unlessSame(sentString(b.Location.Get()), a.Location),
		Company: unlessSame(sentString(b.Company.Get()), prof.Company), Blog: unlessSame(sentString(b.Blog.Get()), prof.Blog),
	}
	if t := b.TwitterUsername; t.Set {
		p.TwitterUsername = unlessSame(new(t.Value), prof.TwitterUsername) // null is Value ""
	}
	if h, ok := b.Hireable.Get(); ok && (prof.Hireable == nil || *prof.Hireable != h) {
		p.Hireable = &h
	}
	if p.Email != nil && *p.Email != "" {
		if err := s.verifiedEmail(ctx, x, a, *p.Email); err != nil {
			return nil, err
		}
	}
	if p != (orgdomain.UserProfileChanged{Login: a.Login}) {
		if err := s.command(x, v, p, refusals{invalid: x.invalidField(resourceUser, "profile", "")}); err != nil {
			return nil, err
		}
		if a, err = s.reader.User(ctx, a.Login); err != nil {
			return nil, fmt.Errorf("the user just written: %w", err)
		}
	}
	out, err := s.privateUserOf(ctx, x, a, false)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// verifiedEmail is nil if the address is one of the viewer's verified ones
// (the noreply address included), else the 422.
func (s *service) verifiedEmail(ctx context.Context, x *exchange, a orgproj.Account, email string) error {
	all, err := s.reader.Emails(ctx, a)
	if err != nil {
		return fmt.Errorf("emails: %w", err)
	}
	for _, e := range all {
		if e.Verified && strings.EqualFold(e.Email, email) {
			return nil
		}
	}
	err = x.invalidField(resourceUser, "profile_email", msgEmailNotVerified)()
	// GitHub links its old reference page here (captured: org-writes
	// profile-1 005).
	x.problem.docs = "https://docs.github.com/rest/reference/users#update-the-authenticated-user"
	return err
}

// UsersSetPrimaryEmailVisibilityForAuthenticatedUser is PATCH
// /user/email/visibility: the viewer makes their primary address public or
// private, and gets their addresses back as GET /user/emails lists them
// (every one, unpaged: the description gives no page parameters). The
// same visibility again appends nothing; a viewer without a primary address
// is 422.
func (s *service) UsersSetPrimaryEmailVisibilityForAuthenticatedUser(ctx context.Context, req *oas.UsersSetPrimaryEmailVisibilityForAuthenticatedUserReq) (oas.UsersSetPrimaryEmailVisibilityForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	a, err := s.selfWriter(ctx, x, v, scopeUser)
	if err != nil {
		return nil, err
	}
	all, err := s.reader.Emails(ctx, a)
	if err != nil {
		return nil, fmt.Errorf("emails: %w", err)
	}
	vis := orgdomain.EmailVisibility(req.Visibility)
	now := ""
	for _, e := range all {
		if e.Primary && e.Visibility != nil {
			now = *e.Visibility
		}
	}
	if now != string(vis) {
		if err := s.command(x, v, orgdomain.UserEmailVisibilitySet{Login: a.Login, Visibility: vis}, refusals{
			reference: x.invalidField("Email", "visibility", msgNoPrimaryEmail),
		}); err != nil {
			return nil, err
		}
		if all, err = s.reader.Emails(ctx, a); err != nil {
			return nil, fmt.Errorf("emails: %w", err)
		}
	}
	out := oas.UsersSetPrimaryEmailVisibilityForAuthenticatedUserOKApplicationJSON(emailPage(all, pagination{page: 1, perPage: int64(max(len(all), 1))}))
	return &out, nil
}

// addKey appends the viewer's new key for the use and answers its ID: a
// title is needed (what GitHub names a key sent without one wasn't seen, so
// none is not implemented), the key must be an OpenSSH public key of a type
// GitHub takes (422 "key is invalid", which the description's pattern would
// have answered first, gen strips it), and one in use for the same thing on
// any account is 422 "key is already in use" (orgdomain.SSHKeyAdded).
func (s *service) addKey(x *exchange, v auth.Viewer, a orgproj.Account, use orgdomain.SSHKeyUse, title oas.OptString, key, resource string) (int64, error) {
	if _, err := orgdomain.ParseSSHKey(key); err != nil {
		return 0, x.invalidField(resource, fieldKey, msgKeyInvalid)()
	}
	invalid := x.invalidField(resource, fieldKey, msgKeyInvalid)
	if t, ok := title.Get(); !ok || t == "" {
		// The domain refuses a key in use before one without a title, as
		// GitHub does (captured: org-writes-profile-1 014), and the key is
		// checked above, so its ErrInvalid is the title.
		invalid = func() error { return x.notImplemented("a key without a title (what GitHub names it wasn't seen)") }
	}
	ev, err := s.commandEvent(x, v, orgdomain.SSHKeyAdded{Login: a.Login, Use: use, Title: title.Value, Key: key}, refusals{
		exists:  x.invalidField(resource, fieldKey, msgKeyInUse),
		invalid: invalid,
	})
	if err != nil {
		return 0, err
	}
	return ids.Database(ev.Seq), nil
}

// UsersCreatePublicSSHKeyForAuthenticatedUser is POST /user/keys: 201 with
// the key, as GET /user/keys/{key_id} shows it, and its URL in Location
// (believed, as GitHub's other creates).
func (s *service) UsersCreatePublicSSHKeyForAuthenticatedUser(ctx context.Context, req *oas.UsersCreatePublicSSHKeyForAuthenticatedUserReq) (oas.UsersCreatePublicSSHKeyForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	a, err := s.selfWriter(ctx, x, v, writePublicKeyScope)
	if err != nil {
		return nil, err
	}
	id, err := s.addKey(x, v, a, orgdomain.SSHAuthentication, req.Title, req.Key, resourcePublicKey)
	if err != nil {
		return nil, err
	}
	k, err := s.ownKey(ctx, x, a, id, orgdomain.SSHAuthentication)
	if err != nil {
		return nil, err
	}
	out := x.publicKey(k)
	x.location = out.URL
	return &out, nil
}

// UsersDeletePublicSSHKeyForAuthenticatedUser is DELETE /user/keys/{key_id}:
// 204, or 404 for a key that isn't the viewer's.
func (s *service) UsersDeletePublicSSHKeyForAuthenticatedUser(ctx context.Context, params oas.UsersDeletePublicSSHKeyForAuthenticatedUserParams) (oas.UsersDeletePublicSSHKeyForAuthenticatedUserRes, error) {
	if err := s.removeKey(ctx, int64(params.KeyID), orgdomain.SSHAuthentication, adminPublicKeyScope); err != nil {
		return nil, err
	}
	return &oas.UsersDeletePublicSSHKeyForAuthenticatedUserNoContent{}, nil
}

// removeKey deletes the viewer's key with the ID for the use.
func (s *service) removeKey(ctx context.Context, id int64, use orgdomain.SSHKeyUse, scope orgdomain.Scope) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	a, err := s.selfWriter(ctx, x, v, scope)
	if err != nil {
		return err
	}
	if _, err := s.ownKey(ctx, x, a, id, use); err != nil {
		return err
	}
	return s.command(x, v, orgdomain.SSHKeyRemoved{Login: a.Login, ID: id}, refusals{reference: x.notFound})
}

// UsersCreateSSHSigningKeyForAuthenticatedUser is POST
// /user/ssh_signing_keys: 201 with the signing key, and no Location, as a
// public key has (captured: org-writes profile-1 018 against 011). A key may sign as well as authenticate (GitHub's docs: the
// same key may be added for both).
func (s *service) UsersCreateSSHSigningKeyForAuthenticatedUser(ctx context.Context, req *oas.UsersCreateSSHSigningKeyForAuthenticatedUserReq) (oas.UsersCreateSSHSigningKeyForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	a, err := s.selfWriter(ctx, x, v, writeSigningKeyScope)
	if err != nil {
		return nil, err
	}
	id, err := s.addKey(x, v, a, orgdomain.SSHSigning, req.Title, req.Key, resourceSigningKey)
	if err != nil {
		return nil, err
	}
	k, err := s.ownKey(ctx, x, a, id, orgdomain.SSHSigning)
	if err != nil {
		return nil, err
	}
	out, err := signingKey(k)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// UsersDeleteSSHSigningKeyForAuthenticatedUser is DELETE
// /user/ssh_signing_keys/{ssh_signing_key_id}: 204, or 404.
func (s *service) UsersDeleteSSHSigningKeyForAuthenticatedUser(ctx context.Context, params oas.UsersDeleteSSHSigningKeyForAuthenticatedUserParams) (oas.UsersDeleteSSHSigningKeyForAuthenticatedUserRes, error) {
	if err := s.removeKey(ctx, int64(params.SSHSigningKeyID), orgdomain.SSHSigning, adminSigningKeyScope); err != nil {
		return nil, err
	}
	return &oas.UsersDeleteSSHSigningKeyForAuthenticatedUserNoContent{}, nil
}

// socialRefusals are the social account writes' 422s (all believed).
func (x *exchange) socialRefusals() refusals {
	return refusals{
		exists:    x.invalidField(resourceSocialAccount, fieldAccountURLs, msgSocialTaken),
		invalid:   x.invalidField(resourceSocialAccount, fieldAccountURLs, msgSocialInvalid),
		reference: x.invalidField(resourceSocialAccount, fieldAccountURLs, msgSocialNotLinked),
	}
}

// UsersAddSocialAccountForAuthenticatedUser is POST /user/social_accounts:
// the viewer links each URL, in one event, and gets the accounts added back
// with their providers, 201 (believed: the description's example answers
// the two it was sent). One already linked is skipped, and still answered.
// A URL that isn't http or https, one named twice, none at all, or more than
// the profile holds is 422.
func (s *service) UsersAddSocialAccountForAuthenticatedUser(ctx context.Context, req *oas.UsersAddSocialAccountForAuthenticatedUserReq) (oas.UsersAddSocialAccountForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	a, err := s.selfWriter(ctx, x, v, scopeUser)
	if err != nil {
		return nil, err
	}
	rf := x.socialRefusals()
	rf.invalid = func() error {
		if s.tooManySocial(ctx, a, len(req.AccountUrls)) {
			return x.invalidField(resourceSocialAccount, fieldAccountURLs, msgSocialTooMany)()
		}
		return x.invalidField(resourceSocialAccount, fieldAccountURLs, msgSocialInvalid)()
	}
	linked, err := s.linkedSocial(ctx, a)
	if err != nil {
		return nil, err
	}
	// A URL already linked is no change: a list of only those is 201 with
	// nothing appended (captured: org-writes profile-1 022).
	if fresh := slices.DeleteFunc(slices.Clone(req.AccountUrls), func(u string) bool { return linked[strings.ToLower(u)] }); len(fresh) > 0 || len(req.AccountUrls) == 0 {
		if err := s.command(x, v, orgdomain.SocialAccountAdded{Login: a.Login, URLs: fresh}, rf); err != nil {
			return nil, err
		}
	}
	out := make(oas.UsersAddSocialAccountForAuthenticatedUserCreatedApplicationJSON, len(req.AccountUrls))
	for i, u := range req.AccountUrls {
		out[i] = oas.SocialAccount{Provider: string(orgdomain.SocialProviderOf(u)), URL: u}
	}
	return &out, nil
}

// tooManySocial says whether adding n accounts would pass the profile's
// limit.
func (s *service) tooManySocial(ctx context.Context, a orgproj.Account, n int) bool {
	have, err := s.reader.SocialAccounts(ctx, a.Login, projection.PageArgs{Size: 1})
	return err == nil && have.Total+n > orgdomain.MaxSocialAccounts
}

// UsersDeleteSocialAccountForAuthenticatedUser is DELETE
// /user/social_accounts: the viewer unlinks each URL (matched without
// regard to case), 204; one that isn't linked is skipped.
func (s *service) UsersDeleteSocialAccountForAuthenticatedUser(ctx context.Context, req *oas.UsersDeleteSocialAccountForAuthenticatedUserReq) (oas.UsersDeleteSocialAccountForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	a, err := s.selfWriter(ctx, x, v, scopeUser)
	if err != nil {
		return nil, err
	}
	linked, err := s.linkedSocial(ctx, a)
	if err != nil {
		return nil, err
	}
	// A URL that isn't linked is no change: a list of only those is 204 with
	// nothing appended (captured: org-writes profile-1 024).
	if gone := slices.DeleteFunc(slices.Clone(req.AccountUrls), func(u string) bool { return !linked[strings.ToLower(u)] }); len(gone) > 0 || len(req.AccountUrls) == 0 {
		if err := s.command(x, v, orgdomain.SocialAccountRemoved{Login: a.Login, URLs: gone}, x.socialRefusals()); err != nil {
			return nil, err
		}
	}
	return &oas.UsersDeleteSocialAccountForAuthenticatedUserNoContent{}, nil
}

// linkedSocial is the viewer's linked social account URLs, lower-cased, as
// the domain matches them.
func (s *service) linkedSocial(ctx context.Context, a orgproj.Account) (map[string]bool, error) {
	have, err := s.reader.SocialAccounts(ctx, a.Login, projection.PageArgs{Size: orgdomain.MaxSocialAccounts})
	if err != nil {
		return nil, fmt.Errorf("social accounts: %w", err)
	}
	out := make(map[string]bool, len(have.Items))
	for _, h := range have.Items {
		out[strings.ToLower(h.URL)] = true
	}
	return out, nil
}
