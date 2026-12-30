package optable

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/domains"
)

// methods are the operations the rows below name.
func methods() map[string]string {
	return map[string]string{"repos/get": http.MethodGet, "repos/delete": http.MethodDelete}
}

const (
	read    = `repos/get | repo | = | metadata=read`
	deletes = `repos/delete | delete_repo | repo | administration=write | allowed | repo_deleted`
)

// check is every check on a table of the rows.
func check(rows ...string) error {
	t, err := parse(fstest.MapFS{"a.txt": {Data: []byte("# a comment\n\n" + strings.Join(rows, "\n") + "\n")}})
	if err != nil {
		return err
	}
	return errors.Join(t.CheckOperations(methods()), t.CheckWrites(domains.Payloads()))
}

func TestColumns(t *testing.T) {
	t.Parallel()
	if err := check(read, deletes, "Mutation.addStar | repo_starred, repo_unstarred"); err != nil {
		t.Fatal(err)
	}
	table, err := parse(fstest.MapFS{
		"a.txt": {Data: []byte(`x/get  | "" | - | pull_requests=read; administration=write,contents=read or public` + "\n" + `x/same | a, b | = | permissionless`)},
		"b.txt": {Data: []byte(`x/jwt  | (none) | - | jwt | own | token_issued` + "\n" + `x/empty | a | "" | permissionless`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	get, same, jwt, empty := table["x/get"], table["x/same"], table["x/jwt"], table["x/empty"]
	if get.Scopes.None || get.Scopes.Value != "" || get.Scopes.NotFound != nil {
		t.Errorf(`"" and -: %+v`, get.Scopes)
	}
	if sets := get.Permissions.Sets; len(sets) != 2 || sets[0]["pull_requests"] != "read" || len(sets[1]) != 2 || sets[1]["administration"] != "write" {
		t.Errorf("permission sets: %v", sets)
	}
	if !get.Permissions.Public || get.Permissions.Header != "pull_requests=read; administration=write,contents=read" || same.Permissions.Public {
		t.Errorf("or public: %+v, %+v", get.Permissions, same.Permissions)
	}
	if same.Scopes.Value != "a, b" || same.Scopes.NotFound == nil || *same.Scopes.NotFound != "a, b" {
		t.Errorf("=: %+v", same.Scopes)
	}
	if same.Permissions.Sets != nil || same.Permissions.Header != "allows_permissionless_access=true" {
		t.Errorf("permissionless: %+v", same.Permissions)
	}
	if !jwt.Scopes.None || !jwt.Permissions.JWT || jwt.App != AppOwn || len(jwt.Writes) != 1 {
		t.Errorf("(none), jwt and own: %+v", jwt)
	}
	if empty.Scopes.NotFound == nil || *empty.Scopes.NotFound != "" {
		t.Errorf(`"" on a 404: %+v`, empty.Scopes)
	}
	// Accepted is the header's scopes, never a 404's: none for "" and (none).
	if got := same.Scopes.Accepted(); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("accepted: %v", got)
	}
	if got := empty.Scopes.Accepted(); !slices.Equal(got, []string{"a"}) {
		t.Errorf(`accepted, with "" on a 404: %v`, got)
	}
	if len(get.Scopes.Accepted()) != 0 || len(jwt.Scopes.Accepted()) != 0 {
		t.Errorf(`accepted, for "" and (none): %v, %v`, get.Scopes.Accepted(), jwt.Scopes.Accepted())
	}
}

// TestBadRows: every bad row is refused, and the error names it.
func TestBadRows(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, row, want string }{
		{"a duplicate", read, "a.txt:4: repos/get: listed twice (first at a.txt:3)"},
		{"an unknown operation", `repos/nope | repo | = | metadata=read`, "repos/nope: not an operation"},
		{"an unknown write type", strings.Replace(deletes, "repo_deleted", "repo_vanished", 1), `repos/delete: no domain has the write type "repo_vanished"`},
		{"a mutation's unknown write type", "Mutation.x | repo_vanished", `Mutation.x: no domain has the write type "repo_vanished"`},
		{"a write without an App policy or events", `repos/delete | delete_repo | repo | administration=write`, "repos/delete: a write (DELETE) must say"},
		{"a write that is public", strings.Replace(deletes, "administration=write", "administration=write or public", 1), "repos/delete: a write (DELETE) needs its permission"},
		{"a write without events", `repos/delete | delete_repo | repo | administration=write | allowed`, "repos/delete: 5 columns"},
		{"a write with empty events", `repos/delete | delete_repo | repo | administration=write | allowed | `, "repos/delete: an empty cell"},
		{"a write with an unknown App policy", strings.Replace(deletes, "allowed", "maybe", 1), `repos/delete: "maybe" isn't how a write treats an App`},
		{"a mutation without events", "Mutation.x", "Mutation.x: a mutation's row is"},
		{"an empty write type", "Mutation.x | repo_starred,", "Mutation.x: an empty or repeated write type"},
		{"empty scopes", `repos/delete | | - | permissionless`, "repos/delete: an empty cell"},
		{"no scopes but some on a 404", `repos/delete | (none) | repo | permissionless`, "repos/delete: no scopes header"},
		{"a permission without a level", `repos/delete | "" | - | contents`, `repos/delete: "contents" isn't a permission`},
		{"a permission with an unknown level", `repos/delete | "" | - | contents=some`, `repos/delete: "contents=some" isn't a permission`},
	} {
		if err := check(read, tc.row); !errors.Is(err, ErrTable) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", tc.name, err, tc.want)
		}
	}
	if err := check(`repos/get | repo | = | metadata=read | allowed | repo_deleted`); !errors.Is(err, ErrTable) || !strings.Contains(err.Error(), "repos/get: a read (GET) has no App policy") {
		t.Errorf("a read with an App policy and writes: %v", err)
	}
}

func TestEmbeddedTable(t *testing.T) {
	t.Parallel()
	table, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := table.CheckWrites(domains.Payloads()); err != nil {
		t.Error(err)
	}
}
