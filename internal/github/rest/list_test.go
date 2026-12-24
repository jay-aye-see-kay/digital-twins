package rest

import (
	"slices"
	"testing"
)

// The query parameters of the repository lists, from what was observed on
// 2026-11-29 against the test org (docs/domain.md "REST lists").

func fullNames(t *testing.T, f *fixture, viewer, path string) []string {
	t.Helper()
	r := f.get(viewer, path)
	if r.Status != 200 {
		t.Fatalf("%s as %q: %d %s", path, viewer, r.Status, trunc(r.Raw))
	}
	return logins(t, r, "full_name")
}

func TestOrgRepositoriesOrder(t *testing.T) {
	f := readBase(t)
	api, ops, billing := "acme/api", "acme/ops", "acme/billing"
	for q, want := range map[string][]string{
		"":                                  {api, ops, billing}, // no sort: by ID, ascending
		"?direction=desc":                   {billing, ops, api}, // ... in the direction asked for
		"?direction=asc":                    {api, ops, billing},
		"?direction=bogus":                  {api, ops, billing},
		"?sort=":                            {api, ops, billing}, // an empty sort is none
		"?sort=created":                     {billing, ops, api}, // a sort: descending by default
		"?sort=created&direction=asc":       {api, ops, billing},
		"?sort=updated":                     {billing, api, ops}, // the last watch bumps: bob's of api after alice's of ops
		"?sort=pushed":                      {ops, billing, api}, // by the last push: api (a merge on 05-19), billing (05-20), ops (05-28)
		"?sort=pushed&direction=asc":        {api, billing, ops},
		"?sort=full_name":                   {api, billing, ops}, // ... except full_name, ascending
		"?sort=full_name&direction=desc":    {ops, billing, api},
		"?sort=bogus":                       {billing, ops, api}, // an unknown sort is created
		"?sort=created&direction=bogus":     {billing, ops, api},
		"?type=public":                      {api},
		"?type=private":                     {ops, billing},
		"?type=sources":                     {api, ops, billing},
		"?type=forks":                       nil,
		"?type=internal":                    nil, // the twin has no internal repositories
		"?type=member":                      {api, ops, billing},
		"?type=all":                         {api, ops, billing},
		"?type=bogus":                       {api, ops, billing}, // an unknown type is all
		"?type=PRIVATE":                     {api, ops, billing}, // case-sensitive
		"?type=private&sort=full_name":      {billing, ops},
		"?per_page=2&page=2":                {billing},
		"?per_page=0":                       {api, ops, billing},
		"?per_page=1000&page=1x":            {api, ops, billing},
		"?per_page=2&sort=created&page=2&x": {api},
	} {
		got := fullNames(t, f, owen, "/orgs/acme/repos"+q)
		if !slices.Equal(got, want) && (len(got) != 0 || len(want) != 0) {
			t.Errorf("%s: %v, want %v", q, got, want)
		}
	}
	// Per viewer: member is every repository of the organisation for a
	// member and none for a non-member (observed); private is none for a non-member.
	for _, c := range []struct {
		viewer, q string
		want      []string
	}{
		{alice, "?type=member", []string{api, ops, billing}}, {erin, "?type=member", nil}, {dave, "?type=member", []string{billing}},
		{erin, "?type=private", nil}, {dave, "?type=private", []string{billing}}, {anon, "", []string{api}},
	} {
		got := fullNames(t, f, c.viewer, "/orgs/acme/repos"+c.q)
		if !slices.Equal(got, c.want) && (len(got) != 0 || len(c.want) != 0) {
			t.Errorf("%q %s: %v, want %v", c.viewer, c.q, got, c.want)
		}
	}
}

func TestUserRepositories(t *testing.T) { // GET /users/{user}/repos
	f := readBase(t)
	for _, tc := range []struct {
		viewer, path string
		want         []string
	}{
		// Public repositories only, whoever asks: alice can read frank's private notes (observed for an organisation's).
		{alice, "/users/frank/repos", []string{"frank/dotfiles"}},
		{anon, "/users/frank/repos", []string{"frank/dotfiles"}},
		{frank, "/users/frank/repos", []string{"frank/dotfiles"}},
		{alice, "/users/acme/repos", []string{"acme/api"}}, // an organisation's login (observed)
		{alice, "/users/acme/repos?type=private", []string{"acme/api"}},
		{alice, "/users/acme/repos?type=all", []string{"acme/api"}},
		{alice, "/users/acme/repos?type=bogus", []string{"acme/api"}},
		{alice, "/users/acme/repos?type=member", nil}, // observed for an organisation
		{alice, "/users/alice/repos", nil},
		{alice, "/users/frank/repos?sort=created", []string{"frank/dotfiles"}},
		// type=member is the public repositories with a direct grant, and all
		// adds them to the owned ones (captured: org-reads). alice's grant on
		// frank's private notes isn't listed, even to frank; an owner's
		// ownership isn't a grant.
		{anon, "/users/alice/repos?type=member", []string{"acme/api"}},
		{frank, "/users/alice/repos?type=member", []string{"acme/api"}},
		{alice, "/users/alice/repos?type=all", []string{"acme/api"}},
		{alice, "/users/frank/repos?type=member", nil},
		{alice, "/users/frank/repos?type=all", []string{"frank/dotfiles"}},
		{alice, "/users/owen/repos?type=member", nil},
		{alice, "/users/dave/repos?type=member", nil},
	} {
		got := fullNames(t, f, tc.viewer, tc.path)
		if !slices.Equal(got, tc.want) && (len(got) != 0 || len(tc.want) != 0) {
			t.Errorf("%q %s: %v, want %v", tc.viewer, tc.path, got, tc.want)
		}
	}
	r := f.get(alice, "/users/nosuchuser/repos")
	if msg, docs, _ := errorOf(t, r); r.Status != 404 || msg != "Not Found" || docs != "https://docs.github.com/rest/repos/repos#list-repositories-for-a-user" {
		t.Errorf("unknown user: %d %q %q", r.Status, msg, docs)
	}
}

const frank = "frank"

func TestViewerRepositories(t *testing.T) { // GET /user/repos
	f := readBase(t)
	api, ops, billing, notes, dotfiles := "acme/api", "acme/ops", "acme/billing", "frank/notes", "frank/dotfiles"
	for _, tc := range []struct {
		viewer, q string
		want      []string
	}{
		// alice: write on api, ops and notes by direct grants, a member of acme.
		{alice, "", []string{api, billing, ops, notes}}, // by full name
		{alice, "?sort=created", []string{billing, ops, api, notes}},
		{alice, "?direction=desc", []string{notes, ops, billing, api}},
		{alice, "?sort=full_name&direction=desc", []string{notes, ops, billing, api}},
		{alice, "?sort=bogus", []string{billing, ops, api, notes}}, // unknown sort: created, descending
		{alice, "?affiliation=owner", nil},
		{alice, "?affiliation=collaborator", []string{api, ops, notes}}, // not billing: base read is no grant
		{alice, "?affiliation=organization_member", []string{api, billing, ops}},
		{alice, "?affiliation=owner,collaborator", []string{api, ops, notes}},
		{alice, "?affiliation=collaborator,bogus", []string{api, ops, notes}},
		{alice, "?affiliation=bogus", nil},
		{alice, "?affiliation=", nil},
		{alice, "?affiliation=Owner", nil}, // case-sensitive
		{alice, "?visibility=private", []string{billing, ops, notes}},
		{alice, "?visibility=public", []string{api}},
		{alice, "?visibility=all", []string{api, billing, ops, notes}},
		{alice, "?visibility=bogus", []string{api, billing, ops, notes}},
		{alice, "?visibility=internal", []string{api, billing, ops, notes}}, // unknown here: all (observed)
		{alice, "?visibility=private&affiliation=collaborator", []string{ops, notes}},
		{alice, "?type=owner", nil},
		{alice, "?type=member", []string{api, ops, notes}},
		{alice, "?type=all", []string{api, billing, ops, notes}},
		{alice, "?type=public", []string{api}},
		{alice, "?type=private", []string{billing, ops, notes}},
		{alice, "?type=bogus", []string{api, billing, ops, notes}},
		{frank, "", []string{dotfiles, notes}},
		{frank, "?affiliation=owner", []string{dotfiles, notes}},
		{frank, "?affiliation=organization_member", nil},
		{owen, "", []string{api, billing, ops}}, // an owner reaches every repository as a member
		{erin, "", nil},
		{dave, "", []string{billing}}, // a grant, on a repository of an organisation they aren't in
		{dave, "?affiliation=collaborator", []string{billing}},
		{dave, "?affiliation=organization_member", nil},
	} {
		got := fullNames(t, f, tc.viewer, "/user/repos"+tc.q)
		if !slices.Equal(got, tc.want) && (len(got) != 0 || len(tc.want) != 0) {
			t.Errorf("%q %s: %v, want %v", tc.viewer, tc.q, got, tc.want)
		}
	}
	// type can't be mixed with visibility or affiliation, even type=all (observed).
	for _, q := range []string{"?type=public&affiliation=owner", "?visibility=all&type=all", "?type=all&affiliation=owner,collaborator"} {
		r := f.get(alice, "/user/repos"+q)
		if msg, docs, _ := errorOf(t, r); r.Status != 422 || msg != "If you specify visibility or affiliation, you cannot specify type." ||
			docs != "https://docs.github.com/rest/reference/repos#list-repositories-for-the-authenticated-user" {
			t.Errorf("%s: %d %q %q", q, r.Status, msg, docs)
		}
	}
	// 401 for none, with this operation's documentation_url (observed), and 403 for an App (believed).
	r := f.get(anon, "/user/repos")
	if msg, docs, _ := errorOf(t, r); r.Status != 401 || msg != "Requires authentication" ||
		docs != "https://docs.github.com/rest/repos/repos#list-repositories-for-the-authenticated-user" {
		t.Errorf("anonymous: %d %q %q", r.Status, msg, docs)
	}
	if r := f.get(appBot, "/user/repos"); r.Status != 403 {
		t.Errorf("app: %d", r.Status)
	}
}

func TestViewerRepositoriesSinceBefore(t *testing.T) { // GET /user/repos?since|before
	f := readBase(t)
	const billing = "acme/billing"
	// since and before, whatever their value, keep only the repositories
	// reached through membership alone (captured: org-reads 41 to 45, for
	// one member; believed in general). Alice reaches billing by the base
	// permission only; Dave is in no organisation.
	for _, q := range []string{"?since=2025-01-01T00:00:00Z", "?before=2025-01-01T00:00:00Z", "?since=nope", "?since=2030-01-01T00:00:00Z"} {
		if got := fullNames(t, f, alice, "/user/repos"+q); !slices.Equal(got, []string{billing}) {
			t.Errorf("%s: %v", q, got)
		}
	}
	if got := fullNames(t, f, dave, "/user/repos?since=2025-01-01T00:00:00Z"); len(got) != 0 {
		t.Errorf("dave with since: %v", got)
	}
	// With affiliation or type alongside nothing was seen: said so.
	for _, q := range []string{"?since=2025-01-01T00:00:00Z&affiliation=owner", "?before=2025-01-01T00:00:00Z&type=all"} {
		if r := f.get(alice, "/user/repos"+q); r.Status != 501 {
			t.Errorf("%s: %d", q, r.Status)
		}
	}
}
