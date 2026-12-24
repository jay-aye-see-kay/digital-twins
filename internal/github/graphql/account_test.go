package graphql

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Card 083's fields: the rest of Query, Organization and User
// (resolver_account.go, docs/graphql-organisation.md "Accounts").

func TestQueryIDAndRelay(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	for _, v := range []string{"alice", "erin", world.AppBot} {
		f.ask(v, `{ id relay { id } }`).want(t, `{"id":"MDU6UXVlcnk=","relay":{"id":"MDU6UXVlcnk="}}`)
	}
	f.ask("alice", `{ relay { viewer { login } organization(login: "acme") { login } } }`).
		want(t, `{"relay":{"viewer":{"login":"alice"},"organization":{"login":"acme"}}}`)
}

func TestQueryResource(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	const sel = `{ __typename url resourcePath }`
	ask := func(viewer, url string) reply {
		return f.ask(viewer, `{ resource(url: "`+url+`") `+sel+` }`)
	}
	ask("erin", "https://github.com/acme").want(t, `{"resource":{"__typename":"Organization","url":"https://github.com/acme","resourcePath":"/acme"}}`)
	ask("erin", "https://github.com/alice/").want(t, `{"resource":{"__typename":"User","url":"https://github.com/alice","resourcePath":"/alice"}}`)
	ask("erin", "/acme/api").want(t, `{"resource":{"__typename":"Repository","url":"https://github.com/acme/api","resourcePath":"/acme/api"}}`)
	ask("alice", "https://github.com/acme/ops").want(t, `{"resource":{"__typename":"Repository","url":"https://github.com/acme/ops","resourcePath":"/acme/ops"}}`)
	ask("alice", "https://github.com/acme/api/pull/3").
		want(t, `{"resource":{"__typename":"PullRequest","url":"https://github.com/acme/api/pull/3","resourcePath":"/acme/api/pull/3"}}`)
	// What isn't there, or the viewer can't see, or isn't GitHub's, is null.
	for _, c := range []struct{ viewer, url string }{
		{"erin", "https://github.com/acme/ops"}, {"erin", "https://github.com/acme/ops/pull/1"}, {"erin", "https://github.com/nobody-here"},
		{"erin", "https://github.com/acme/nope"}, {"alice", "https://github.com/acme/api/pull/999"}, {"alice", "https://example.com/acme"},
	} {
		ask(c.viewer, c.url).want(t, `{"resource":null}`)
	}
	// Any other GitHub path isn't guessed at.
	for _, url := range []string{"https://github.com/acme/api/issues/1", "https://github.com/orgs/acme/teams/engineering", "https://github.com/"} {
		if r := ask("alice", url); len(r.Errors) != 1 || r.Errors[0]["type"] != "NOT_IMPLEMENTED" {
			t.Errorf("%s: %s", url, r.Raw)
		}
	}
}

func TestAccountSponsorsAndPins(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	const consts = `hasSponsorsListing isSponsoringViewer viewerCanSponsor viewerIsSponsoring
		estimatedNextSponsorsPayoutInCents monthlyEstimatedSponsorsIncomeInCents pinnedItemsRemaining isSponsoredBy(accountLogin: "bob")`
	const none = `"hasSponsorsListing":false,"isSponsoringViewer":false,"viewerCanSponsor":false,"viewerIsSponsoring":false,` +
		`"estimatedNextSponsorsPayoutInCents":0,"monthlyEstimatedSponsorsIncomeInCents":0,"pinnedItemsRemaining":6,"isSponsoredBy":false`
	for _, v := range []string{"alice", "owen", "erin", world.AppBot} {
		f.ask(v, `{ user(login: "alice") { `+consts+` } organization(login: "acme") { `+consts+` } }`).
			want(t, `{"user":{`+none+`},"organization":{`+none+`}}`)
	}
	// Only the user, or the organisation's owners, see what was spent on
	// sponsorships, and change the pins.
	const viewerQ = `{ user(login: "alice") { totalSponsorshipAmountAsSponsorInCents viewerCanChangePinnedItems }
		organization(login: "acme") { totalSponsorshipAmountAsSponsorInCents(since: "2025-01-01T00:00:00Z") viewerCanChangePinnedItems } }`
	for v, want := range map[string]string{
		"alice":      `{"user":{"totalSponsorshipAmountAsSponsorInCents":0,"viewerCanChangePinnedItems":true},"organization":{"totalSponsorshipAmountAsSponsorInCents":null,"viewerCanChangePinnedItems":false}}`,
		"owen":       `{"user":{"totalSponsorshipAmountAsSponsorInCents":null,"viewerCanChangePinnedItems":false},"organization":{"totalSponsorshipAmountAsSponsorInCents":0,"viewerCanChangePinnedItems":true}}`,
		"erin":       `{"user":{"totalSponsorshipAmountAsSponsorInCents":null,"viewerCanChangePinnedItems":false},"organization":{"totalSponsorshipAmountAsSponsorInCents":null,"viewerCanChangePinnedItems":false}}`,
		world.AppBot: `{"user":{"totalSponsorshipAmountAsSponsorInCents":null,"viewerCanChangePinnedItems":false},"organization":{"totalSponsorshipAmountAsSponsorInCents":null,"viewerCanChangePinnedItems":false}}`,
	} {
		f.ask(v, viewerQ).want(t, want)
	}
	if r := f.ask("alice", `{ user(login: "bob") { isSponsoredBy(accountLogin: "nobody-here") } }`); len(r.Errors) != 1 || r.Errors[0]["type"] != "NOT_IMPLEMENTED" {
		t.Errorf("an unknown sponsor: %s", r.Raw)
	}
	// A profile pins public repositories (and gists, which nothing makes):
	// frank owns one, alice was given acme/api, erin and dana have none.
	f.ask("erin", `{ frank: user(login: "frank") { anyPinnableItems } alice: user(login: "alice") { anyPinnableItems }
		erin: user(login: "erin") { anyPinnableItems } dana: user(login: "dana") { anyPinnableItems(type: REPOSITORY) }
		acme: organization(login: "acme") { anyPinnableItems repos: anyPinnableItems(type: REPOSITORY) gists: anyPinnableItems(type: GIST) } }`).
		want(t, `{"frank":{"anyPinnableItems":true},"alice":{"anyPinnableItems":true},"erin":{"anyPinnableItems":false},`+
			`"dana":{"anyPinnableItems":false},"acme":{"anyPinnableItems":true,"repos":true,"gists":false}}`)
}

func TestUserProjectsURL(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	f.ask("erin", `{ user(login: "alice") { projectsUrl projectsResourcePath } }`).
		want(t, `{"user":{"projectsUrl":"https://github.com/users/alice/projects","projectsResourcePath":"/users/alice/projects"}}`)
}

func TestUserContributions(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	names := func(r reply, field string) []string {
		t.Helper()
		if len(r.Errors) != 0 {
			t.Fatalf("errors: %s", r.Raw)
		}
		nodes := arr(obj(obj(obj(r.Data)["user"])[field])["nodes"])
		out := make([]string, 0, len(nodes))
		for _, n := range nodes {
			out = append(out, str(obj(n)["nameWithOwner"]))
		}
		return out
	}
	same := func(what string, got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Errorf("%s = %v, want %v", what, got, want)
			return
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%s = %v, want %v", what, got, want)
				return
			}
		}
	}
	const contributed = `{ user(login: "alice") { repositoriesContributedTo(first: 10, orderBy: {field: NAME, direction: ASC}) { totalCount nodes { nameWithOwner } } } }`
	// alice was given acme/api, acme/ops and frank/notes: she sees all
	// three, erin the public one.
	same("alice's, to alice", names(f.ask("alice", contributed), "repositoriesContributedTo"), "acme/api", "frank/notes", "acme/ops")
	same("alice's, to erin", names(f.ask("erin", contributed), "repositoriesContributedTo"), "acme/api")
	// A user's own repositories only when asked for, and always in the top.
	const own = `{ user(login: "frank") { repositoriesContributedTo(first: 10) { nodes { nameWithOwner } }
		mine: repositoriesContributedTo(first: 10, includeUserRepositories: true, orderBy: {field: NAME, direction: ASC}) { nodes { nameWithOwner } } } }`
	r := f.ask("frank", own)
	same("frank's, without his own", names(r, "repositoriesContributedTo"))
	same("frank's, with his own", names(r, "mine"), "frank/dotfiles", "frank/notes")
	const top = `{ user(login: "frank") { topRepositories(first: 10, orderBy: {field: NAME, direction: DESC}) { nodes { nameWithOwner } } } }`
	same("frank's top, to frank", names(f.ask("frank", top), "topRepositories"), "frank/notes", "frank/dotfiles")
	same("frank's top, to erin", names(f.ask("erin", top), "topRepositories"), "frank/dotfiles")
	// What the believed rule can't say isn't guessed at.
	for _, q := range []string{
		`{ user(login: "alice") { repositoriesContributedTo(first: 1, contributionTypes: [COMMIT]) { totalCount } } }`,
		`{ user(login: "alice") { topRepositories(first: 1, orderBy: {field: NAME, direction: ASC}, since: "2025-01-01T00:00:00Z") { totalCount } } }`,
	} {
		if r := f.ask("alice", q); len(r.Errors) != 1 || r.Errors[0]["type"] != "NOT_IMPLEMENTED" {
			t.Errorf("%s: %s", q, r.Raw)
		}
	}
}
