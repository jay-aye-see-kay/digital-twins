package graphql

import "testing"

// Stars and watching (card 069), on the base world's (docs/base-world.md):
// alice, bob, erin and frank star acme/api, alice acme/ops, dave
// acme/billing, erin and alice frank/dotfiles; alice watches acme/api and
// acme/ops, bob ignores acme/api.

func TestStargazers(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.ask("erin", `{ repository(owner: "acme", name: "api") { stargazerCount stargazers(first: 2) { totalCount nodes { login } edges { starredAt } } } }`).
		want(t, `{"repository":{"stargazerCount":4,"stargazers":{"totalCount":4,"nodes":[{"login":"alice"},{"login":"bob"}],
			"edges":[{"starredAt":"2025-06-03T10:30:49Z"},{"starredAt":"2025-06-03T10:30:50Z"}]}}}`)
	f.ask("erin", `{ repository(owner: "acme", name: "api") { stargazers(first: 2, orderBy: {field: STARRED_AT, direction: DESC}) { nodes { login } } } }`).
		want(t, `{"repository":{"stargazers":{"nodes":[{"login":"frank"},{"login":"erin"}]}}}`)
}

func TestViewerStarAndSubscription(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	const q = `{ repository(owner: "acme", name: "api") { viewerHasStarred viewerSubscription viewerCanSubscribe } }`
	for login, want := range map[string]string{
		"alice":            `{"repository":{"viewerHasStarred":true,"viewerSubscription":"SUBSCRIBED","viewerCanSubscribe":true}}`,
		"bob":              `{"repository":{"viewerHasStarred":true,"viewerSubscription":"IGNORED","viewerCanSubscribe":true}}`,
		"dana":             `{"repository":{"viewerHasStarred":false,"viewerSubscription":"UNSUBSCRIBED","viewerCanSubscribe":true}}`,
		"acme-reader[bot]": `{"repository":{"viewerHasStarred":false,"viewerSubscription":null,"viewerCanSubscribe":false}}`,
	} {
		f.ask(login, q).want(t, want)
	}
	f.ask("alice", `{ repository(owner: "acme", name: "api") { watchers(first: 5) { totalCount nodes { login } } } }`).
		want(t, `{"repository":{"watchers":{"totalCount":1,"nodes":[{"login":"alice"}]}}}`)
}

func TestStarredAndWatchedRepositories(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	// Oldest star first by default; acme/ops only to those who can read it.
	const starred = `{ user(login: "alice") { starredRepositories(first: 5) { totalCount isOverLimit nodes { nameWithOwner } } } }`
	f.ask("dana", starred).want(t, `{"user":{"starredRepositories":{"totalCount":3,"isOverLimit":false,
		"nodes":[{"nameWithOwner":"acme/api"},{"nameWithOwner":"acme/ops"},{"nameWithOwner":"frank/dotfiles"}]}}}`)
	f.ask("erin", starred).want(t, `{"user":{"starredRepositories":{"totalCount":2,"isOverLimit":false,
		"nodes":[{"nameWithOwner":"acme/api"},{"nameWithOwner":"frank/dotfiles"}]}}}`)
	f.ask("frank", `{ user(login: "alice") { starredRepositories(first: 5, ownedByViewer: true, orderBy: {field: STARRED_AT, direction: DESC}) { nodes { nameWithOwner } edges { starredAt } } } }`).
		want(t, `{"user":{"starredRepositories":{"nodes":[{"nameWithOwner":"frank/dotfiles"}],"edges":[{"starredAt":"2025-06-03T10:30:58Z"}]}}}`)

	f.ask("dana", `{ user(login: "alice") { watching(first: 5) { totalCount nodes { nameWithOwner } } } }`).
		want(t, `{"user":{"watching":{"totalCount":2,"nodes":[{"nameWithOwner":"acme/api"},{"nameWithOwner":"acme/ops"}]}}}`)
	f.ask("erin", `{ user(login: "alice") { watching(first: 5) { nodes { nameWithOwner } } } }`).
		want(t, `{"user":{"watching":{"nodes":[{"nameWithOwner":"acme/api"}]}}}`)
	f.ask("dana", `{ user(login: "alice") { watching(first: 5, affiliations: [OWNER]) { totalCount } } }`).
		wantError(t, "NOT_IMPLEMENTED", `["user","watching"]`, "not implemented: User.watching(affiliations)")
}
