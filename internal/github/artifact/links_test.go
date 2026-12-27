package artifact_test

import (
	"net/url"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/artifact"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// TestLinks: a link is its artifact's alone, with the name it is saved under, for a minute,
// and that of the twin's seed.
func TestLinks(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	links := artifact.NewLinks(rng.New(1))
	link := func(l artifact.Links) *url.URL {
		u, err := url.Parse(l.Link(292001, "résumé of a run", now))
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	good := link(links)
	if *link(artifact.NewLinks(rng.New(1))) != *good {
		t.Error("the same seed gives another link")
	}
	changed := func(param, value string) url.Values {
		q := good.Query()
		q.Set(param, value)
		return q
	}
	for _, c := range []struct {
		name  string
		by    artifact.Links
		path  string
		query url.Values
		after time.Duration
		ok    bool
	}{
		{"at once", links, good.Path, good.Query(), 0, true},
		{"in its last second", links, good.Path, good.Query(), 59 * time.Second, true},
		{"after its minute", links, good.Path, good.Query(), time.Minute, false},
		{"of another artifact", links, "/_artifacts/292002.zip", good.Query(), 0, false},
		{"with another end", links, good.Path, changed("se", "2027-11-29T00:00:00Z"), 0, false},
		{"with another name", links, good.Path, changed("rscd", "inline"), 0, false},
		{"with another type", links, good.Path, changed("rsct", "text/html"), 0, false},
		{"unsigned", links, good.Path, changed("sig", ""), 0, false},
		{"by another twin", artifact.NewLinks(rng.New(2)), good.Path, good.Query(), 0, false},
	} {
		id, disposition, ok := c.by.Good(c.path, c.query, now.Add(c.after))
		if ok != c.ok || ok && (id != 292001 || disposition != "attachment; filename*=utf-8''r%C3%A9sum%C3%A9%20of%20a%20run.zip") {
			t.Errorf("%s: %d %q %t", c.name, id, disposition, ok)
		}
	}
}
