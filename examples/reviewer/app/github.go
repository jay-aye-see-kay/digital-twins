package app

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ErrGitHub is GitHub answering something other than a success.
var ErrGitHub = errors.New("GitHub refused")

const (
	asJSON = "application/vnd.github+json"
	asDiff = "application/vnd.github.diff"
)

// client makes requests with one credential.
type client struct {
	app    *App
	bearer string
}

// asApp is the App itself, with a JWT: good for its own settings, its
// deliveries and its installations, and for nothing in a repository.
func (a *App) asApp() (client, error) {
	now := a.Now()
	claims, err := json.Marshal(map[string]any{
		"iss": a.Issuer,
		"iat": now.Add(-time.Minute).Unix(), // clocks differ
		"exp": now.Add(9 * time.Minute).Unix(),
	})
	if err != nil {
		return client{}, fmt.Errorf("the App's JWT: %w", err)
	}
	part := base64.RawURLEncoding.EncodeToString
	jwt := part([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + part(claims)
	sum := sha256.Sum256([]byte(jwt))
	signature, err := rsa.SignPKCS1v15(nil, a.Key, crypto.SHA256, sum[:])
	if err != nil {
		return client{}, fmt.Errorf("the App's JWT: %w", err)
	}
	return client{app: a, bearer: jwt + "." + part(signature)}, nil
}

// token is an installation access token, which lasts an hour.
type token struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

// asInstallation is the App where it is installed, as its bot.
func (a *App) asInstallation(ctx context.Context, id int64) (client, error) {
	t := a.tokens[id]
	if a.Now().Add(5 * time.Minute).After(t.ExpiresAt) {
		c, err := a.asApp()
		if err != nil {
			return client{}, err
		}
		if err := c.call(ctx, http.MethodPost, fmt.Sprintf("/app/installations/%d/access_tokens", id), nil, &t); err != nil {
			return client{}, err
		}
		a.tokens[id] = t
	}
	return client{app: a, bearer: t.Token}, nil
}

type answer struct {
	status int
	next   string // the next page's path, if there is one
	body   []byte
}

// send makes a request, and is GitHub's answer whatever it says.
func (c client) send(ctx context.Context, method, path, accept string, body any) (answer, error) {
	var sent io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return answer{}, fmt.Errorf("%s %s: %w", method, path, err)
		}
		sent = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.app.API+path, sent)
	if err != nil {
		return answer{}, fmt.Errorf("%s %s: %w", method, path, err)
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("Authorization", "Bearer "+c.bearer)
	req.Header.Set("User-Agent", "example-reviewer")
	req.Header.Set("X-Github-Api-Version", "2022-11-28")
	res, err := c.app.Client.Do(req)
	if err != nil {
		return answer{}, fmt.Errorf("%s %s: %w", method, path, err)
	}
	got, err := io.ReadAll(res.Body)
	if err := errors.Join(err, res.Body.Close()); err != nil {
		return answer{}, fmt.Errorf("%s %s: %w", method, path, err)
	}
	return answer{status: res.StatusCode, next: c.next(res.Header.Get("Link")), body: got}, nil
}

// next is the path of a Link header's next page.
func (c client) next(link string) string {
	for part := range strings.SplitSeq(link, ",") {
		if url, ok := strings.CutSuffix(strings.TrimSpace(part), `>; rel="next"`); ok {
			return strings.TrimPrefix(url, "<"+c.app.API)
		}
	}
	return ""
}

// message is what GitHub says in a refusal.
func (a answer) message() string {
	var said struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(a.body, &said) != nil || said.Message == "" {
		return http.StatusText(a.status)
	}
	return said.Message
}

// read is a request that has to succeed, and its body.
func (c client) read(ctx context.Context, method, path, accept string, body any) (answer, error) {
	got, err := c.send(ctx, method, path, accept, body)
	if err == nil && (got.status < 200 || got.status > 299) {
		err = fmt.Errorf("%w: %s %s: %d %s", ErrGitHub, method, path, got.status, got.message())
	}
	return got, err
}

// call is a request that has to succeed, its answer decoded into out if that
// isn't nil.
func (c client) call(ctx context.Context, method, path string, body, out any) error {
	got, err := c.read(ctx, method, path, asJSON, body)
	if err != nil || out == nil {
		return err
	}
	if err := json.Unmarshal(got.body, out); err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	return nil
}

// list is every page of a list. Some come in an object, under a key.
func list[T any](ctx context.Context, c client, path, key string) ([]T, error) {
	var all []T
	for path != "" {
		got, err := c.read(ctx, http.MethodGet, path, asJSON, nil)
		if err != nil {
			return nil, err
		}
		items := json.RawMessage(got.body)
		if key != "" {
			var object map[string]json.RawMessage
			if err := json.Unmarshal(got.body, &object); err != nil {
				return nil, fmt.Errorf("GET %s: %w", path, err)
			}
			items = object[key]
		}
		var page []T
		if err := json.Unmarshal(items, &page); err != nil {
			return nil, fmt.Errorf("GET %s: %w", path, err)
		}
		all, path = append(all, page...), got.next
	}
	return all, nil
}

// graphql asks what REST can't: GitHub answers 200 even for an error.
func (c client) graphql(ctx context.Context, query string, variables map[string]any, out any) error {
	var answer struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := c.call(ctx, http.MethodPost, "/graphql", map[string]any{"query": query, "variables": variables}, &answer); err != nil {
		return err
	}
	if len(answer.Errors) > 0 {
		return fmt.Errorf("%w: GraphQL: %s", ErrGitHub, answer.Errors[0].Message)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(answer.Data, out); err != nil {
		return fmt.Errorf("GraphQL: %w", err)
	}
	return nil
}
