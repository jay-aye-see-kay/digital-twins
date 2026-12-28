package releaseasset_test

import (
	"net/url"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/releaseasset"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// TestLinks: a link is its asset's alone, with the name it is saved under, for five
// minutes, and that of the twin's seed.
func TestLinks(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	links := releaseasset.NewLinks(rng.New(1))
	link := func(l releaseasset.Links) *url.URL {
		u, err := url.Parse(l.Link(358, "twin_linux_amd64.tar.gz", now))
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	good := link(links)
	if *link(releaseasset.NewLinks(rng.New(1))) != *good {
		t.Error("the same seed gives another link")
	}
	changed := func(param, value string) url.Values {
		q := good.Query()
		q.Set(param, value)
		return q
	}
	for _, c := range []struct {
		name  string
		by    releaseasset.Links
		path  string
		query url.Values
		after time.Duration
		ok    bool
	}{
		{"at once", links, good.Path, good.Query(), 0, true},
		{"in its last second", links, good.Path, good.Query(), releaseasset.Lifetime - time.Second, true},
		{"after its time", links, good.Path, good.Query(), releaseasset.Lifetime, false},
		{"of another asset", links, "/_release-assets/359/twin_linux_amd64.tar.gz", good.Query(), 0, false},
		{"under another name", links, "/_release-assets/358/other", good.Query(), 0, false},
		{"with another end", links, good.Path, changed("se", "2027-11-29T00:00:00Z"), 0, false},
		{"with another name to save", links, good.Path, changed("rscd", "inline"), 0, false},
		{"with another type", links, good.Path, changed("rsct", "text/html"), 0, false},
		{"unsigned", links, good.Path, changed("sig", ""), 0, false},
		{"by another twin", releaseasset.NewLinks(rng.New(2)), good.Path, good.Query(), 0, false},
	} {
		id, disposition, ok := c.by.Good(c.path, c.query, now.Add(c.after))
		if ok != c.ok || ok && (id != 358 || disposition != "attachment; filename=twin_linux_amd64.tar.gz") {
			t.Errorf("%s: %d %q %t", c.name, id, disposition, ok)
		}
	}
}
