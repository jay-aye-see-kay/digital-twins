package webhook

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pkgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/writetypes"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// quiet is the table's silent types, in a map of the test's own.
func quiet() map[write.Type]string { return writetypes.Must().Silent() }

// writeTypes are all there are, each of which has a row (internal/github/domains).
func writeTypes() []write.Type {
	return slices.Sorted(maps.Keys(writetypes.Must().Runs(func(writetypes.Row) bool { return true })))
}

// TestEveryWriteTypeHasARow: a type nobody decided about fails here, naming
// itself, and so does each way of deciding wrongly.
func TestEveryWriteTypeHasARow(t *testing.T) {
	t.Parallel()
	if _, err := newCatalogue(families(), quiet(), writeTypes()); err != nil {
		t.Fatalf("the catalogue is incomplete: %v", err)
	}
	nothing := func() Family { return Family{Event: "nonsense"} }
	for name, tc := range map[string]struct {
		families []Family
		silent   func(map[write.Type]string)
		types    []write.Type
		want     string
	}{
		"a new type":                {types: append(writeTypes(), "repo_exploded"), want: "write type repo_exploded has no row"},
		"a type taken out":          {silent: func(m map[write.Type]string) { delete(m, orgdomain.TypeUserCreated) }, want: "write type user_created has no row"},
		"a type in both":            {silent: func(m map[write.Type]string) { m[orgdomain.TypeAppInstalled] = "x" }, want: "app_installed is both"},
		"no reason":                 {silent: func(m map[write.Type]string) { m[orgdomain.TypeUserCreated] = "" }, want: "user_created is silent without a reason"},
		"a silent type that's gone": {silent: func(m map[write.Type]string) { m["gone"] = "x" }, want: "gone is silent, and there is none"},
		"a family twice":            {families: append(families(), ping()), want: "ping is listed twice"},
		"a family missing":          {families: families()[1:], want: "installation is a webhook event an App can get, and has no family"},
		"an unknown family":         {families: append(families(), nothing()), want: "nonsense isn't in orgdomain.WebhookEvents"},
	} {
		f, s, types := tc.families, quiet(), tc.types
		if f == nil {
			f = families()
		}
		if tc.silent != nil {
			tc.silent(s)
		}
		if types == nil {
			types = writeTypes()
		}
		if _, err := newCatalogue(f, s, types); !errors.Is(err, ErrCatalogue) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
}

// TestUnbuiltCausesNameTheirRepository: every type a family withholds is about
// a repository, so its Apps can be found. A package's is the one it is linked to,
// which its event doesn't name, an issue type's are
// those of its issues, a lost star's those its user had starred, a lost
// collaborator's those they reached, a block's those of the issues it unassigns
// the user from, and an organisation's event has none.
func TestUnbuiltCausesNameTheirRepository(t *testing.T) {
	t.Parallel()
	c, err := newCatalogue(families(), quiet(), writeTypes())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range slices.Concat(orgdb.Module().Payloads(), prdb.Module().Payloads(), pkgdb.Module().Payloads()) {
		for _, r := range c.rules[p.WriteType()] {
			if r.event == "installation" || r.event == "installation_repositories" || r.event == "ping" || r.event == "registry_package" || r.event == "package" ||
				p.WriteType() == orgdomain.TypeIssueTypeDeleted || p.WriteType() == orgdomain.TypeUserBlocked || r.event == "star" ||
				slices.Contains([]string{"organization", "team", "membership", "team_add", "member", "org_block"}, r.event) {
				continue
			}
			if _, err := repoOf(p); err != nil {
				t.Errorf("%s, in %s: %v", p.WriteType(), r.event, err)
			}
		}
	}
}
