package auth

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/appkey"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// An App authenticates as itself with a JWT (card 081): RS256, signed with
// the key its registration carries, its iss the App's ID or client ID, and
// iat and exp bounding a life of at most ten minutes on the simulated clock
// (GitHub's docs, "Generating a JSON Web Token (JWT) for a GitHub App"). Only
// the App's own operations take one, and only as "Authorization: Bearer".
//
// What GitHub answers, captured (org-users, every persona, both versions):
// any credential that isn't a JWT, a user's token included, on an operation
// that needs one is 401 "A JSON web token could not be decoded", from the
// API (not the edge), with no rate-limit or scope headers. A JWT given with
// the "token" scheme is the same (test org: gh sends GH_TOKEN that way).
// Believed, from GitHub's messages as clients report them (no capture has a
// JWT): an exp more than ten minutes away, an exp passed and an iat in the
// future each have their own 401 message; a JWT whose signature, iss or
// algorithm doesn't check is "could not be decoded". Captured (org-apps): a
// JWT on an operation that takes a token, GET /apps/{slug} included, is
// looked up as a token, so it is "Bad credentials"; and no credential at
// all is the anonymous "Requires authentication".

// Sentinel errors: why a JWT is refused. Each one's text is GitHub's message.
var (
	ErrJWTUndecodable = errors.New("A JSON web token could not be decoded") //nolint:staticcheck // ST1005: GitHub's message, word for word
	ErrJWTExpTooFar   = errors.New("'Expiration time' claim ('exp') is too far in the future")
	ErrJWTExpired     = errors.New("'Expiration time' claim ('exp') must be a numeric value representing the future time at which the assertion expires")
	ErrJWTIssuedLater = errors.New("'Issued at' claim ('iat') must be an Integer representing the time that the assertion was issued")
	ErrJWTNoKey       = errors.New("Integration must generate a public key") //nolint:staticcheck // ST1005: GitHub's message
)

// MaxJWTLife is the longest a JWT may live: its exp at most this after now.
const MaxJWTLife = 10 * time.Minute

// Apps looks up the App a JWT's iss names. *orgproj.Reader implements it.
type Apps interface {
	AppByIssuer(ctx context.Context, iss string) (orgproj.App, error)
}

// LooksLikeJWT reports whether a bearer token is shaped as a JWT: three
// dot-separated parts, the first a JSON object in base64url.
func LooksLikeJWT(token string) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return false
	}
	head, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return false
	}
	var obj map[string]any
	return json.Unmarshal(head, &obj) == nil
}

// App verifies a JWT and is the credential of the App it names: its bot as
// the viewer (for budgets), and the App's slug.
func (a *Authenticator) App(ctx context.Context, token string) (Credential, error) {
	apps, ok := a.tokens.(Apps)
	if !ok {
		return Credential{}, ErrJWTUndecodable
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Credential{}, ErrJWTUndecodable
	}
	var head struct {
		Alg string `json:"alg"`
	}
	var claims struct {
		Iat json.Number `json:"iat"`
		Exp json.Number `json:"exp"`
		Iss any         `json:"iss"`
	}
	if decodePart(parts[0], &head) != nil || head.Alg != "RS256" || decodePart(parts[1], &claims) != nil {
		return Credential{}, ErrJWTUndecodable
	}
	iss := ""
	switch v := claims.Iss.(type) {
	case string:
		iss = v
	case json.Number:
		iss = v.String()
	}
	app, err := apps.AppByIssuer(ctx, iss)
	switch {
	case errors.Is(err, orgproj.ErrNotFound) || iss == "":
		return Credential{}, ErrJWTUndecodable
	case err != nil:
		return Credential{}, fmt.Errorf("resolve App: %w", err)
	}
	if app.PublicKey == nil {
		return Credential{}, ErrJWTNoKey
	}
	key, err := appkey.ParsePublic(*app.PublicKey)
	if err != nil {
		return Credential{}, ErrJWTUndecodable
	}
	if verifyRS256(key, parts) != nil {
		return Credential{}, ErrJWTUndecodable
	}
	iat, errI := claimTime(claims.Iat)
	exp, errE := claimTime(claims.Exp)
	now := a.clock.Now()
	switch {
	case errI != nil || iat.After(now):
		return Credential{}, ErrJWTIssuedLater
	case errE != nil || !exp.After(now):
		return Credential{}, ErrJWTExpired
	case exp.Sub(now) > MaxJWTLife:
		return Credential{}, ErrJWTExpTooFar
	}
	return Credential{Viewer: Viewer(app.Slug + orgdomain.BotSuffix), App: app.Slug}, nil
}

func decodePart(part string, into any) error {
	raw, err := base64.RawURLEncoding.DecodeString(part)
	if err != nil {
		return fmt.Errorf("jwt part: %w", err)
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	if err := dec.Decode(into); err != nil {
		return fmt.Errorf("jwt part: %w", err)
	}
	return nil
}

func verifyRS256(key *rsa.PublicKey, parts []string) error {
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return fmt.Errorf("jwt signature: %w", err)
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], sig); err != nil {
		return fmt.Errorf("jwt signature: %w", err)
	}
	return nil
}

// claimTime is a NumericDate claim: seconds since the epoch, an integer
// (believed: GitHub's messages ask for one; a fraction is refused).
func claimTime(n json.Number) (time.Time, error) {
	secs, err := strconv.ParseInt(n.String(), 10, 64)
	if err != nil || secs < 0 || secs > math.MaxInt32*4 {
		return time.Time{}, ErrJWTUndecodable
	}
	return time.Unix(secs, 0).UTC(), nil
}

// AuthenticateApp resolves the credential of a request to one of the App's
// own operations, which take only a JWT. A request with no credential at all
// is anonymous, as Authenticate makes it: the operation answers it
// "Requires authentication" (captured: org-apps 032 and 070). A refusal is
// written, and false returned.
func (a *Authenticator) AuthenticateApp(w http.ResponseWriter, r *http.Request) (Credential, bool) {
	if r.Header.Get("Authorization") == "" {
		return a.Authenticate(w, r)
	}
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	token = strings.TrimSpace(token)
	if strings.EqualFold(scheme, "bearer") && LooksLikeJWT(token) {
		c, err := a.App(r.Context(), token)
		if err != nil {
			writeJWTFailure(w, err)
			return Credential{}, false
		}
		return c, true
	}
	writeJWTFailure(w, ErrJWTUndecodable)
	return Credential{}, false
}

func writeJWTFailure(w http.ResponseWriter, err error) {
	for _, known := range []error{ErrJWTUndecodable, ErrJWTExpTooFar, ErrJWTExpired, ErrJWTIssuedLater, ErrJWTNoKey} {
		if errors.Is(err, known) {
			writeBody(w, http.StatusUnauthorized, known.Error(), restDocs, "401")
			return
		}
	}
	writeBody(w, http.StatusInternalServerError, origin.Fault(w, err), "", "500")
}

// SignJWT makes an App's JWT, as a consumer would: RS256 over iat and exp
// (seconds) and iss. For tests and the harness; the twin never signs one.
func SignJWT(key *rsa.PrivateKey, iss string, iat, exp time.Time) (string, error) {
	head := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	body, err := json.Marshal(map[string]any{"iat": iat.Unix(), "exp": exp.Unix(), "iss": iss})
	if err != nil {
		return "", fmt.Errorf("jwt claims: %w", err)
	}
	signing := head + "." + base64.RawURLEncoding.EncodeToString(body)
	digest := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(nil, key, crypto.SHA256, digest[:])
	if err != nil {
		return "", fmt.Errorf("jwt sign: %w", err)
	}
	return signing + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}
