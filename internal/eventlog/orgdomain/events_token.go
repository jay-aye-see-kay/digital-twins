package orgdomain

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Event types of tokens.
const (
	TypeTokenIssued  eventlog.Type = "token_issued"
	TypeTokenRevoked eventlog.Type = "token_revoked"
)

func tokenPayloads() []eventlog.Payload {
	return []eventlog.Payload{TokenIssued{}, TokenRevoked{}}
}

// tokenPattern is deliberately loose: real GitHub tokens have prefixes
// (ghp_, ghs_) and fixed lengths, but a fixture reads better with
// "alice-token". What matters is that a token is one header-safe word.
var tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,255}$`)

// TokenIssued is a bearer token being created for an actor, so a request that
// presents it is made as that actor: the server's viewer is resolved from it
// (card 008). Tokens are plain test fixtures, stored as they are, and never
// real credentials.
//
// Login is the holder: a user, or an App's bot ("slug[bot]") for an
// installation access token. A user issues their own tokens (a personal
// access token), and the harness may issue anyone's.
//
// A user's token is a classic OAuth token: Scopes are what it was granted,
// and must be given, an empty list for none, so the twin never guesses what a
// token may do (card 028). OAuthClientID is the OAuth app that minted it (gh's,
// for a `gh auth login` token), empty for a personal access token.
//
// A bot's token is an installation access token (card 081), with neither:
// it has permissions instead. Installation is the installation's ID (the
// sequence of its app_installed); Repositories narrows the token to some of
// the installation's repositories (names, without the owner) and
// Permissions to some of its permissions, each at most what the
// installation holds; ExpiresAt is when it stops working. The bot issues its
// own through POST /app/installations/{id}/access_tokens, which gives all
// four (an hour's life). The harness may issue one with any of them left
// out: no installation is the bot's first, no repositories or permissions
// is all the installation's (an empty list or map is none of them), no expiry is a token that lives as long as the
// log (a fixture's convenience, unlike GitHub). Any installation token dies
// with its installation.
type TokenIssued struct {
	Token string `json:"token"`
	Login string `json:"login"`
	// Scopes is omitted only for a bot's token, and Repositories and
	// Permissions only for one that isn't narrowed by them: omitzero keeps an
	// empty value, which is none, not all.
	Scopes        []string          `json:"scopes,omitzero"`
	OAuthClientID string            `json:"oauth_client_id,omitempty"`
	Installation  int64             `json:"installation,omitempty"`
	Repositories  []string          `json:"repositories,omitzero"`
	Permissions   map[string]string `json:"permissions,omitzero"`
	ExpiresAt     *time.Time        `json:"expires_at,omitempty"`
}

// EventType implements eventlog.Payload.
func (TokenIssued) EventType() eventlog.Type { return TypeTokenIssued }

// CheckOfUser refuses what a user's token can't be told with.
func (p TokenIssued) CheckOfUser() error {
	if err := checkScopes(p.Scopes); err != nil {
		return err
	}
	if p.Installation != 0 || p.Repositories != nil || p.Permissions != nil || p.ExpiresAt != nil {
		return fmt.Errorf("%w: a user's token has no installation, repositories, permissions or expiry", eventlog.ErrInvalid)
	}
	return nil
}

// CheckOfBot is that for a bot's, an installation token: the harness may leave out more of it
// than the App.
func (p TokenIssued) CheckOfBot(ev eventlog.Event) error {
	if p.Scopes != nil || p.OAuthClientID != "" {
		return fmt.Errorf("%w: a bot's installation token has no OAuth scopes or client", eventlog.ErrInvalid)
	}
	if ev.Actor != HarnessActor && (p.Installation == 0 || p.ExpiresAt == nil) {
		return fmt.Errorf("%w: an App's own token names its installation and expiry", eventlog.ErrInvalid)
	}
	if p.ExpiresAt != nil && !p.ExpiresAt.After(ev.At) {
		return fmt.Errorf("%w: a token expiring at %s is dead when issued", eventlog.ErrInvalid, p.ExpiresAt.Format(time.RFC3339))
	}
	if p.Installation == 0 && (p.Repositories != nil || p.Permissions != nil) {
		return fmt.Errorf("%w: a token narrowed to repositories or permissions names its installation", eventlog.ErrInvalid)
	}
	return nil
}

// CheckClientID refuses the client ID of the OAuth app that minted a token.
func (p TokenIssued) CheckClientID() error {
	if p.OAuthClientID != "" && !clientIDPattern.MatchString(p.OAuthClientID) {
		return fmt.Errorf("%w: an OAuth client ID is one word", eventlog.ErrInvalid)
	}
	return nil
}

// apply records nothing: tokens are in the rows.
func (TokenIssued) apply(*Domain, eventlog.Event) {}

// TokenRevoked is a token being revoked: it never works again, and its
// string is never reused. A bot revokes its own installation token (DELETE
// /installation/token); the harness may revoke any token.
type TokenRevoked struct {
	Token string `json:"token"`
}

// EventType implements eventlog.Payload.
func (TokenRevoked) EventType() eventlog.Type { return TypeTokenRevoked }

func (p TokenRevoked) apply(d *Domain, _ eventlog.Event) {
	for _, t := range d.jobTokens {
		if t.token == p.Token {
			t.over = true
		}
	}
}

// installationByID is the installation with the ID, or nil.
func (d *Domain) installationByID(id int64) *installation {
	for _, k := range slices.Sorted(maps.Keys(d.installations)) {
		if in := d.installations[k]; in.id == id {
			return in
		}
	}
	return nil
}

// clientIDPattern is an OAuth app's client ID: GitHub's are 20 hex digits
// (gh's is 178c6fc778ccc68e1d6a) or Iv1./Ov23 prefixed; any one word will do.
var clientIDPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

func checkScopes(scopes []string) error {
	if scopes == nil {
		return fmt.Errorf("%w: a user's token gives its scopes (an empty list for none)", eventlog.ErrInvalid)
	}
	seen := map[Scope]bool{}
	for _, s := range scopes {
		sc := Scope(s)
		if !sc.Valid() {
			return fmt.Errorf("%w: scope %q is not one of GitHub's OAuth scopes", eventlog.ErrInvalid, s)
		}
		if seen[sc] {
			return fmt.Errorf("%w: scope %q given twice", eventlog.ErrInvalid, s)
		}
		seen[sc] = true
	}
	return nil
}

// NewToken draws an installation token's string: "ghs_" and 36 letters and digits,
// GitHub's classic format. draw is a number in [0, n) from a seeded source.
func NewToken(draw func(n int) int) string {
	const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	out := []byte("ghs_")
	for range 36 {
		out = append(out, alphabet[draw(len(alphabet))])
	}
	return string(out)
}
