package webhook

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/typetable"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// quiet is the table's silent types, in a map of the test's own.
func quiet() map[eventlog.Type]string { return typetable.Must().Silent() }

// eventTypes are all there are, each of which has a row (internal/domains).
func eventTypes() []eventlog.Type {
	return slices.Sorted(maps.Keys(typetable.Must().Runs(func(typetable.Row) bool { return true })))
}

// TestEveryEventTypeHasARow: a type nobody decided about fails here, naming
// itself, and so does each way of deciding wrongly.
func TestEveryEventTypeHasARow(t *testing.T) {
	t.Parallel()
	if _, err := newCatalogue(families(), quiet(), eventTypes()); err != nil {
		t.Fatalf("the catalogue is incomplete: %v", err)
	}
	nothing := func() Family { return Family{Event: "nonsense"} }
	for name, tc := range map[string]struct {
		families []Family
		silent   func(map[eventlog.Type]string)
		types    []eventlog.Type
		want     string
	}{
		"a new type":                {types: append(eventTypes(), "repo_exploded"), want: "event type repo_exploded has no row"},
		"a type taken out":          {silent: func(m map[eventlog.Type]string) { delete(m, orgdomain.TypeUserCreated) }, want: "event type user_created has no row"},
		"a type in both":            {silent: func(m map[eventlog.Type]string) { m[orgdomain.TypeAppInstalled] = "x" }, want: "app_installed is both"},
		"no reason":                 {silent: func(m map[eventlog.Type]string) { m[orgdomain.TypeUserCreated] = "" }, want: "user_created is silent without a reason"},
		"a silent type that's gone": {silent: func(m map[eventlog.Type]string) { m["gone"] = "x" }, want: "gone is silent and not in the log"},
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
			types = eventTypes()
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
	c, err := newCatalogue(families(), quiet(), eventTypes())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range slices.Concat(orgproj.New().Payloads, prproj.New().Payloads, pkgproj.New().Payloads) {
		for _, r := range c.rules[p.EventType()] {
			if r.event == "installation" || r.event == "installation_repositories" || r.event == "ping" || r.event == "registry_package" || r.event == "package" ||
				p.EventType() == orgdomain.TypeIssueTypeDeleted || p.EventType() == orgdomain.TypeUserBlocked || r.event == "star" ||
				slices.Contains([]string{"organization", "team", "membership", "team_add", "member", "org_block"}, r.event) {
				continue
			}
			if _, err := repoOf(p); err != nil {
				t.Errorf("%s, in %s: %v", p.EventType(), r.event, err)
			}
		}
	}
}
