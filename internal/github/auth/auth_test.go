package auth_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
)

var errDatabase = errors.New("database is down")

type clock struct{}

func (clock) Now() time.Time { return time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC) }

type tokens map[string]auth.Viewer

func (tk tokens) CredentialForToken(_ context.Context, token string) (auth.Credential, error) {
	if token == "boom" {
		return auth.Credential{}, errDatabase
	}
	if v, ok := tk[token]; ok {
		return auth.Credential{Viewer: v}, nil
	}
	return auth.Credential{}, fmt.Errorf("%w: token", orgdb.ErrNotFound)
}

func authenticator() *auth.Authenticator {
	return auth.New(tokens{"alice-token": "alice", "builder-token": "builder[bot]"}, clock{})
}

func request(t *testing.T, header string) *http.Request {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/user", nil)
	if header != "" {
		r.Header.Set("Authorization", header)
	}
	return r
}

func TestResolve(t *testing.T) {
	t.Parallel()

	tests := []struct {
		header string
		want   auth.Viewer
		err    error
	}{
		{"", "", nil},
		{"Bearer alice-token", "alice", nil},
		{"bearer alice-token", "alice", nil},
		{"token alice-token", "alice", nil},
		{"TOKEN builder-token", "builder[bot]", nil},
		{"Bearer  alice-token ", "alice", nil},
		{"Bearer bogus", "", auth.ErrBadCredentials},
		{"Bearer ", "", auth.ErrBadCredentials},
		{"Bearer", "", auth.ErrBadCredentials},
		{"Bearer ALICE-TOKEN", "", auth.ErrBadCredentials},
		{"bogus", "", auth.ErrRequiresAuthentication},
		{"Basic Zm9vOmJhcg==", "", auth.ErrRequiresAuthentication},
		{"Bearer boom", "", errDatabase},
	}
	for _, tt := range tests {
		c, err := authenticator().Resolve(request(t, tt.header))
		got := c.Viewer
		if got != tt.want || !errors.Is(err, tt.err) {
			t.Errorf("%q = %q, %v; want %q, %v", tt.header, got, err, tt.want, tt.err)
		}
	}
}

func TestAuthenticateResolvesTheViewer(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	v, ok := authenticator().Authenticate(rec, request(t, "Bearer alice-token"))
	if !ok || v.Viewer != "alice" {
		t.Fatalf("ok %v, viewer %q", ok, v.Viewer)
	}
	if got := auth.ViewerFrom(auth.WithCredential(t.Context(), v)); got != "alice" {
		t.Errorf("the viewer in the context = %q, want alice", got)
	}
	v, ok = authenticator().Authenticate(rec, request(t, ""))
	if !ok || v.Viewer != "" || v.OAuth {
		t.Errorf("anonymous: ok %v, credential %+v", ok, v)
	}
	if got := auth.ViewerFrom(t.Context()); got != "" {
		t.Errorf("a context nobody authenticated has viewer %q, want anonymous", got)
	}
}

func TestAuthenticateRefusals(t *testing.T) {
	t.Parallel()

	tests := []struct {
		header string
		status int
		body   string
	}{
		{"Bearer bogus", 401, `{"message":"Bad credentials","documentation_url":"https://docs.github.com/rest","status":"401"}`},
		{"bogus", 401, `{"message":"Requires authentication","documentation_url":"https://docs.github.com/rest","status":"401"}`},
		{"Bearer boom", 500, `{"message":"twin error: resolve token: database is down","status":"500"}`},
	}
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		if _, ok := authenticator().Authenticate(rec, request(t, tt.header)); ok {
			t.Errorf("%q was accepted", tt.header)
		}
		if rec.Code != tt.status || rec.Body.String() != tt.body {
			t.Errorf("%q: %d %s, want %d %s", tt.header, rec.Code, rec.Body.String(), tt.status, tt.body)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
			t.Errorf("%q: Content-Type %q", tt.header, ct)
		}
	}
}

func TestRequireTokenRefusesAnonymous(t *testing.T) {
	t.Parallel()

	a := authenticator()
	if !a.RequireToken(httptest.NewRecorder(), request(t, "Bearer alice-token"), "alice") {
		t.Error("a token was refused")
	}
	rec := httptest.NewRecorder()
	if a.RequireToken(rec, request(t, ""), "") || rec.Code != http.StatusForbidden {
		t.Errorf("anonymous: status %d, want 403", rec.Code)
	}
}
