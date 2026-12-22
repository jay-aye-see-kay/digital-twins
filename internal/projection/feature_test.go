package projection_test

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

type testFeature = projection.Feature[projection.BumpRule]

// wired is a feature that handles the types and has a bump rule for each.
func wired(name string, types ...eventlog.Type) testFeature {
	f := testFeature{
		Name: name, Tables: []string{"CREATE TABLE " + name},
		Handlers: map[eventlog.Type]projection.Handler{}, Bumps: map[eventlog.Type]projection.BumpRule{},
	}
	for _, typ := range types {
		f.Handlers[typ] = func(context.Context, *sql.Tx, eventlog.Event) error { return nil }
		f.Bumps[typ] = projection.BumpRule{Bumps: "nothing"}
	}
	return f
}

func TestWirePutsFeaturesTogetherInOrder(t *testing.T) {
	t.Parallel()

	w, err := projection.Wire([]testFeature{wired("b", "b_made", "b_gone"), wired("a", "a_made"), {Name: "c", Tables: []string{"CREATE TABLE c", "CREATE INDEX c1"}}})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"CREATE TABLE b", "CREATE TABLE a", "CREATE TABLE c", "CREATE INDEX c1"}; !slices.Equal(w.Tables, want) {
		t.Errorf("tables = %q, want the features' order %q", w.Tables, want)
	}
	if len(w.Handlers) != 3 || len(w.Bumps) != 3 {
		t.Errorf("%d handlers and %d bump rules, want 3 of each", len(w.Handlers), len(w.Bumps))
	}
}

func TestWireNamesEachMistake(t *testing.T) {
	t.Parallel()

	noRule, noHandler := wired("a", "a_made"), wired("a", "a_made")
	delete(noRule.Bumps, "a_made")
	delete(noHandler.Handlers, "a_made")
	for name, c := range map[string]struct {
		features []testFeature
		want     []string
	}{
		"a type handled twice":          {[]testFeature{wired("a", "x_made"), wired("b", "x_made")}, []string{`x_made is handled by both "a" and "b"`}},
		"a type without a bump rule":    {[]testFeature{noRule}, []string{`"a" handles a_made but has no bump rule for it`}},
		"a bump rule without a handler": {[]testFeature{noHandler}, []string{`"a" has a bump rule for a_made but doesn't handle it`}},
		"a feature listed twice":        {[]testFeature{{Name: "a"}, {Name: "a"}}, []string{`"a" is listed twice`}},
		"every mistake, not just one":   {[]testFeature{noRule, {Name: "a"}}, []string{"a_made", "listed twice"}},
	} {
		_, err := projection.Wire(c.features)
		if !errors.Is(err, projection.ErrWiring) {
			t.Errorf("%s: error = %v, want ErrWiring", name, err)
			continue
		}
		for _, want := range c.want {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: error %q doesn't say %q", name, err, want)
			}
		}
	}
}
