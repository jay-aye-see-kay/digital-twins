package graphql

import (
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// scopeMessage is GitHub's INSUFFICIENT_SCOPES message, word for word
// (captured 2026-12-01).
func scopeMessage(field, need, granted string) string {
	return fmt.Sprintf("Your token has not been granted the required scopes to execute this query. The '%s' field requires one of the following scopes: %s, but your token has only been granted the: %s scopes. Please modify your token's scopes at: https://github.com/settings/tokens.", field, need, granted)
}

// narrow is alice with gh's default scopes: no user, read:user or
// user:email, as the lab's personas have.
func narrow(f *fixture) string {
	f.append(eventlog.By("alice", orgdomain.TokenIssued{Token: "alice-narrow", Login: "alice", Scopes: []string{"repo", "read:org", "gist"}}))
	return "token:alice-narrow"
}

// Captured 2026-12-01 (the scopes capture): a field the token's scopes don't
// reach refuses the whole query before it runs, with no data at all, no
// path, and the first location of the field.
func TestInsufficientScopesRefusesTheQuery(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	v := narrow(f)
	email := scopeMessage("email", "['user:email', 'read:user']", "['gist', 'read:org', 'repo']")

	r := f.ask(v, `{ viewer { login email } }`)
	r.wantData(t, `null`)
	r.wantError(t, "INSUFFICIENT_SCOPES", `null`, email)
	if loc := fmt.Sprint(r.Errors[0]["locations"]); loc != "[map[column:18 line:1]]" {
		t.Errorf("locations = %s", loc)
	}
	// The allowed fields beside it don't run either.
	f.ask(v, `{ organization(login: "acme") { login } viewer { email } }`).wantData(t, `null`)
	// A fragment spread on the field's own type is checked, and so is an
	// alias.
	f.ask(v, `{ viewer { ...F } } fragment F on User { email }`).wantError(t, "INSUFFICIENT_SCOPES", `null`, email)
	f.ask(v, `{ viewer { e: email } }`).wantError(t, "INSUFFICIENT_SCOPES", `null`, email)
	// The token's scopes reach everything else.
	f.ask(v, `{ viewer { login } }`).want(t, `{"viewer":{"login":"alice"}}`)
	// The base world's tokens have user, which includes user:email.
	f.ask("bob", `{ viewer { login email } }`).want(t, `{"viewer":{"login":"bob","email":""}}`)
	f.ask("alice", `{ viewer { login email } }`).want(t, `{"viewer":{"login":"alice","email":"alice@acme.test"}}`)
}

// Captured: one error for each place a gated field is selected, in document
// order, even the same field twice.
func TestInsufficientScopesOnePerSelection(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	v := narrow(f)
	r := f.ask(v, `{ viewer { email } organization(login: "acme") { requiresTwoFactorAuthentication } user(login: "bob") { email } }`)
	r.wantData(t, `null`)
	got := make([]string, 0, len(r.Errors))
	for _, e := range r.Errors {
		got = append(got, fmt.Sprint(e["type"], " ", e["locations"]))
	}
	want := []string{
		"INSUFFICIENT_SCOPES [map[column:12 line:1]]",
		"INSUFFICIENT_SCOPES [map[column:50 line:1]]",
		"INSUFFICIENT_SCOPES [map[column:105 line:1]]",
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("errors = %v, want %v: %s", got, want, r.Raw)
	}
}

// Captured: behind a fragment that narrows an abstract type (an interface
// or union), the field isn't checked and resolves.
func TestInsufficientScopesSkipsAbstractFragments(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	v := narrow(f)
	f.ask(v, `{ repositoryOwner(login: "bob") { login ... on User { email } } }`).
		want(t, `{"repositoryOwner":{"login":"bob","email":""}}`)
}

// Believed (card 082's review): the viewer's commit addresses, private ones
// included, need what User.email does.
func TestCommitEmailsNeedEmailScopes(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	v := narrow(f)
	for _, field := range []string{"viewerPossibleCommitEmails", "viewerDefaultCommitEmail"} {
		r := f.ask(v, `{ repository(owner: "acme", name: "api") { name `+field+` } }`)
		r.wantData(t, `null`)
		r.wantError(t, "INSUFFICIENT_SCOPES", `null`, scopeMessage(field, "['user:email', 'read:user']", "['gist', 'read:org', 'repo']"))
	}
	f.append(eventlog.By("alice", orgdomain.TokenIssued{Token: "alice-email", Login: "alice", Scopes: []string{"repo", "user:email"}}))
	f.ask("token:alice-email", `{ repository(owner: "acme", name: "api") { viewerDefaultCommitEmail } }`).
		want(t, `{"repository":{"viewerDefaultCommitEmail":"alice@acme.test"}}`)
}
