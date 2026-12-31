package auth_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
)

// TestMayWrite is who may act as whom on a write (card 081): each kind of
// credential against each way a write treats an App.
func TestMayWrite(t *testing.T) {
	t.Parallel()
	admin := auth.Permissions{{"administration": "write"}}
	user := auth.Credential{Viewer: "alice", OAuth: true}
	jwt := auth.Credential{Viewer: "builder[bot]", App: "builder"}
	token := func(perms map[string]string) auth.Credential {
		return auth.Credential{Viewer: "builder[bot]", Installation: &orgdb.Grant{Token: "t", Permissions: perms}}
	}
	writer, reader := token(map[string]string{"administration": "write"}), token(map[string]string{"administration": "read"})
	loginOnly := auth.Credential{Viewer: "builder[bot]"}
	cases := []struct {
		name  string
		c     auth.Credential
		w     auth.BotWrite
		needs auth.Permissions
		want  error
	}{
		{"a user, on a user's write", user, auth.BotRefused, nil, nil},
		{"a user, on a repository's", user, auth.BotAllowed, admin, nil},
		{"the JWT, making a token", jwt, auth.AppOwn, nil, nil},
		{"the JWT, on a repository's write", jwt, auth.BotAllowed, admin, auth.ErrIntegration},
		{"the JWT, on a user's", jwt, auth.BotRefused, nil, auth.ErrIntegration},
		{"a token, revoking itself", reader, auth.AppOwn, nil, nil},
		{"a token with the permission", writer, auth.BotAllowed, admin, nil},
		{"a token with less than it", reader, auth.BotAllowed, admin, auth.ErrIntegration},
		{"a token with none", token(nil), auth.BotAllowed, admin, auth.ErrIntegration},
		{"a token on a user's write", writer, auth.BotRefused, nil, auth.ErrIntegration},
		{"a token on an unmodelled write, without the permission", reader, auth.BotUnmodelled, admin, auth.ErrIntegration},
		{"a token on an unmodelled write, with it", writer, auth.BotUnmodelled, admin, auth.ErrBotUnmodelled},
		{"a bot known by login only", loginOnly, auth.BotAllowed, nil, auth.ErrIntegration},
		{"a bot known by login only, revoking", loginOnly, auth.AppOwn, nil, auth.ErrIntegration},
	}
	for _, c := range cases {
		if got := auth.MayWrite(c.c, c.w, c.needs); !errors.Is(got, c.want) || (c.want == nil && got != nil) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// TestPermissionsPermit: any one set will do, a level includes those below
// it, and metadata=read is every installation's.
func TestPermissionsPermit(t *testing.T) {
	t.Parallel()
	ps := auth.Permissions{{"issues": "read"}, {"pull_requests": "write", "contents": "read"}}
	for _, c := range []struct {
		have map[string]string
		want bool
	}{
		{map[string]string{"issues": "admin"}, true},
		{map[string]string{"pull_requests": "write", "contents": "write"}, true},
		{map[string]string{"pull_requests": "write"}, false},
		{map[string]string{"pull_requests": "read", "contents": "read"}, false},
		{nil, false},
	} {
		if got := ps.Permits(c.have); got != c.want {
			t.Errorf("%v: %v, want %v", c.have, got, c.want)
		}
	}
	if !(auth.Permissions{{"metadata": "read"}}).Permits(nil) || !auth.Permissions(nil).Permits(nil) {
		t.Error("metadata=read, or no permission at all, is always held")
	}
}
