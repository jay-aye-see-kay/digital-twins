package rest

import (
	"context"
	"crypto/md5" //nolint:gosec // G501: Gravatar's addresses, not a secret
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// service has a method for each operation of served.txt. When one runs, the token is
// known, has the scopes the description asks for, and reaches the organisation of
// the path.
type service struct {
	reader *orgproj.Reader
	writer Writer
}

var _ oas.Handler = (*service)(nil)

// web is where Buildkite's own pages are. The twin has none, so an address of one
// stays Buildkite's.
const web = "https://buildkite.com/"

func (*service) UserGetCurrentUser(ctx context.Context) (*oas.User, error) {
	u := exchangeFrom(ctx).token.User
	return represent[oas.User](object{
		"id": u.UUID, "graphql_id": ids.GraphQL(ids.User, u.UUID), "name": u.Name, "email": u.Email,
		"avatar_url": avatar(u.Email), "created_at": millis(u.CreatedAt),
	})
}

// avatar is Gravatar's address for an email address: the MD5 of it in lower case, as
// the examples have it for me@keithpitt.com.
func avatar(email string) string {
	sum := md5.Sum([]byte(strings.ToLower(email))) //nolint:gosec // G401: as Gravatar has it
	return "https://www.gravatar.com/avatar/" + hex.EncodeToString(sum[:])
}

func (*service) AccessTokenGetCurrentToken(ctx context.Context) (*oas.AccessToken, error) {
	t := exchangeFrom(ctx).token
	o := object{
		"uuid": t.UUID, "scopes": t.Scopes, "description": t.Description,
		// The one body whose example has times without milliseconds.
		"created_at": projection.FormatTime(t.CreatedAt), "expires_at": nil,
		"user": object{"email": t.User.Email, "name": t.User.Name},
	}
	if t.ExpiresAt != nil {
		o["expires_at"] = projection.FormatTime(*t.ExpiresAt)
	}
	return represent[oas.AccessToken](o)
}

func (s *service) AccessTokenRevokeCurrentToken(ctx context.Context) error {
	t := exchangeFrom(ctx).token
	if _, err := s.writer.Append(t.User.Email, orgdomain.APITokenRevoked{Token: t.Value}); err != nil {
		return fmt.Errorf("revoke: %w", err)
	}
	return nil
}

func (s *service) OrganizationsListOrganizations(ctx context.Context) ([]oas.Organization, error) {
	x := exchangeFrom(ctx)
	p := x.page()
	got, err := s.reader.TokenOrganizations(ctx, x.token, p.args())
	if err != nil {
		return nil, fmt.Errorf("list: %w", err)
	}
	out := make([]oas.Organization, 0, len(got.Items))
	for _, o := range got.Items {
		body, err := x.organization(o)
		if err != nil {
			return nil, err
		}
		out = append(out, *body)
	}
	x.link(p, got.Total)
	return out, nil
}

func (*service) OrganizationsGetOrganization(ctx context.Context, _ oas.OrganizationsGetOrganizationParams) (*oas.Organization, error) {
	x := exchangeFrom(ctx)
	return x.organization(x.token.Organization) // the path's: Handler.ServeHTTP
}

func (x *exchange) organization(o orgproj.Organization) (*oas.Organization, error) {
	url := x.api + "/v2/organizations/" + o.Slug
	return represent[oas.Organization](object{
		"id": o.UUID, "graphql_id": ids.GraphQL(ids.Organization, o.UUID), "url": url, "web_url": web + o.Slug,
		"name": o.Name, "slug": o.Slug, "pipelines_url": url + "/pipelines", "agents_url": url + "/agents",
		"emojis_url": url + "/emojis", "created_at": millis(o.CreatedAt),
	})
}
