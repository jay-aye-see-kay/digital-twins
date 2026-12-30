package graphql

import (
	"encoding/base64"
	"fmt"
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestRepositoriesByStars: orderBy STARGAZERS is by stargazerCount, ties by
// ID, both in the direction asked (believed: the schema's "Order repositories
// by number of stargazers", and its cursors' [count, id], observed), on every
// repositories connection; paging resumes from a cursor.
func TestRepositoriesByStars(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	names := func(viewer, root, args string) (got []string) {
		t.Helper()
		r := f.ask(viewer, fmt.Sprintf(`{ %s { repositories(first: 10, orderBy: {field: STARGAZERS, direction: %s) { nodes { name stargazerCount } } } }`, root, args))
		if len(r.Errors) != 0 {
			t.Fatal(r.Raw)
		}
		for _, k := range []string{"organization", "topic"} {
			for _, n := range arr(lookup(r.Data, k, "repositories", "nodes")) {
				got = append(got, fmt.Sprintf("%s %v", str(obj(n)["name"]), obj(n)["stargazerCount"]))
			}
		}
		return got
	}
	const org = `organization(login: "acme")`
	// api has four stars, ops and billing one each, in ID order.
	desc := names(world.Owner, org, "DESC}")
	if want := []string{"api 4", "billing 1", "ops 1"}; !slices.Equal(desc, want) {
		t.Errorf("DESC: %v, want %v", desc, want)
	}
	asc := names(world.Owner, org, "ASC}")
	if want := []string{"ops 1", "billing 1", "api 4"}; !slices.Equal(asc, want) {
		t.Errorf("ASC: %v, want %v", asc, want)
	}
	// The cursor is GitHub's: an integer count, then the ID.
	first := f.ask(world.Owner, `{ organization(login: "acme") { repositories(first: 1, orderBy: {field: STARGAZERS, direction: DESC}) { edges { cursor } } } }`)
	cursor := str(lookup(first.Data, "organization", "repositories", "edges", 0, "cursor"))
	raw, err := base64.URLEncoding.DecodeString(cursor)
	if err != nil || len(raw) < 12 || string(raw[:12]) != "cursor:v2:\x92\x04" {
		t.Errorf("cursor %q (%q, %v)", cursor, raw, err)
	}
	rest := names(world.Owner, org, fmt.Sprintf("DESC}, after: %q", cursor))
	if want := []string{"billing 1", "ops 1"}; !slices.Equal(rest, want) {
		t.Errorf("after the first: %v, want %v", rest, want)
	}
	// Another ordering's cursor is no position in this one.
	r := f.ask(world.Owner, `{ organization(login: "acme") { repositories(first: 1, orderBy: {field: NAME, direction: ASC}) { pageInfo { endCursor } } } }`)
	other := str(lookup(r.Data, "organization", "repositories", "pageInfo", "endCursor"))
	f.ask(world.Owner, fmt.Sprintf(`{ organization(login: "acme") { repositories(first: 1, after: %q, orderBy: {field: STARGAZERS, direction: ASC}) { totalCount nodes { name } } } }`, other)).
		wantError(t, typeInvalidCursorArguments, `["organization","repositories"]`, "The cursor does not appear to be a valid cursor.")
	// A star moves it, and a topic's repositories take the order too.
	f.append(eventlog.By("owen", orgdomain.RepoTopicsReplaced{Repo: "acme/api", Names: []string{"shared"}}),
		eventlog.By("owen", orgdomain.RepoTopicsReplaced{Repo: "acme/ops", Names: []string{"shared"}}),
		eventlog.By("owen", orgdomain.RepoStarred{Repo: "acme/ops"}))
	if got := names(world.Owner, org, "DESC}"); !slices.Equal(got, []string{"api 4", "ops 2", "billing 1"}) {
		t.Errorf("after a star: %v", got)
	}
	if got := names(world.Owner, `topic(name: "shared")`, "ASC}"); !slices.Equal(got, []string{"ops 2", "api 4"}) {
		t.Errorf("a topic's: %v", got)
	}
}
