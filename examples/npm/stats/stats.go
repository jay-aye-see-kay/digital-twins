// Package stats is a dashboard's backend: it watches packages of npm's for what is new, and
// reads how often they are downloaded. It is an example to copy, and is run by the command
// one folder up, whose comment says how. It uses the two APIs over plain HTTP, and no client.
//
// What to keep when you change that:
//
//   - Send the ETag back. A packument can have megabytes, and most looks find nothing new.
//   - Of several packages at once the downloads API takes 128 at most and 365 days, and none
//     with a scope: those are asked for one by one.
//   - Days are UTC's, and yesterday's counts come some time after midnight. So ask for
//     last-week and last-year, and take the days from the answer, not from your own clock.
//   - The downloads API asks nobody who they are: a restricted package isn't there, nor is one
//     that isn't, and nothing says which. The registry has a restricted one, to a token that
//     may read it.
//   - The slash of a scoped name is %2F where versions are asked for.
//   - An old major version is often installed for longer than the time since it was deprecated.
package stats

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// ErrAnswer means that an API answered with something else than what was asked for.
var ErrAnswer = errors.New("unexpected answer")

// npm's own addresses.
const (
	Registry  = "https://registry.npmjs.org"
	Downloads = "https://api.npmjs.org"
)

// Reader reads the two APIs. It keeps the packages that it has read.
type Reader struct {
	Registry, Downloads string // their addresses, with no slash at the end
	// Token is for restricted packages, "" for none. The downloads API is never sent it.
	Token string
	HTTP  *http.Client // nil for http.DefaultClient

	mu   sync.Mutex
	kept map[string]kept
}

// kept is a package as it was read last.
type kept struct {
	etag string
	pkg  packument
}

// packument is what the registry has of a package, as far as it is read here.
type packument struct {
	Name     string            `json:"name"`
	Tags     map[string]string `json:"dist-tags"`
	Versions map[string]struct {
		Deprecated string `json:"deprecated"`
	} `json:"versions"`
	Time map[string]time.Time `json:"time"`
}

// Change is something new of a package.
type Change struct {
	Package string
	Version string // "" of a dist-tag that is gone
	// One of these: a version was published, a dist-tag moved to it, or it was deprecated.
	Published  time.Time
	Tag        string
	Deprecated string
}

func (c Change) String() string {
	switch {
	case !c.Published.IsZero():
		return c.Package + ": " + c.Version + " published at " + c.Published.UTC().Format(time.RFC3339)
	case c.Tag != "" && c.Version == "":
		return c.Package + ": " + c.Tag + " is gone"
	case c.Tag != "":
		return c.Package + ": " + c.Tag + " is " + c.Version
	case c.Deprecated == "":
		return c.Package + ": " + c.Version + " is no longer deprecated"
	}
	return c.Package + ": " + c.Version + " is deprecated: " + c.Deprecated
}

// Look asks whether anything is new of a package since it was read last: nothing, of one that
// is read for the first time.
func (r *Reader) Look(ctx context.Context, name string) ([]Change, error) {
	r.mu.Lock()
	before, had := r.kept[name]
	r.mu.Unlock()
	now, err := r.packument(ctx, name)
	if err != nil || !had {
		return nil, err
	}
	return changes(before.pkg, now), nil
}

// packument reads a package, or is what was read before if that is still so.
func (r *Reader) packument(ctx context.Context, name string) (packument, error) {
	r.mu.Lock()
	had := r.kept[name]
	r.mu.Unlock()
	header := http.Header{"Accept": {"application/json"}}
	if had.etag != "" {
		header.Set("If-None-Match", had.etag)
	}
	if r.Token != "" {
		header.Set("Authorization", "Bearer "+r.Token)
	}
	var now packument
	status, answered, err := r.get(ctx, r.Registry+"/"+escaped(name), header, &now)
	switch {
	case err != nil:
		return packument{}, err
	case status == http.StatusNotModified:
		return had.pkg, nil
	case status != http.StatusOK:
		return packument{}, fmt.Errorf("%w: %s: %d", ErrAnswer, name, status)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.kept == nil {
		r.kept = map[string]kept{}
	}
	r.kept[name] = kept{answered.Get("ETag"), now}
	return now, nil
}

// escaped is a package's name in an address: @acme%2Fweb.
func escaped(name string) string { return strings.ReplaceAll(name, "/", "%2F") }

// changes are what one reading of a package has over another, a version's before a tag's.
func changes(before, now packument) []Change {
	var out []Change
	published := slices.SortedFunc(maps.Keys(now.Versions), func(a, b string) int {
		return cmp.Or(now.Time[a].Compare(now.Time[b]), cmp.Compare(a, b))
	})
	for _, v := range published {
		if _, there := before.Versions[v]; !there {
			out = append(out, Change{Package: now.Name, Version: v, Published: now.Time[v]})
		}
	}
	tags := maps.Clone(before.Tags)
	maps.Copy(tags, now.Tags)
	for _, tag := range slices.Sorted(maps.Keys(tags)) {
		if before.Tags[tag] != now.Tags[tag] {
			out = append(out, Change{Package: now.Name, Tag: tag, Version: now.Tags[tag]})
		}
	}
	for _, v := range published {
		if before.Versions[v].Deprecated != now.Versions[v].Deprecated {
			out = append(out, Change{Package: now.Name, Version: v, Deprecated: now.Versions[v].Deprecated})
		}
	}
	return out
}

// Report is what a dashboard shows of a package.
type Report struct {
	Name   string
	Latest string
	// Deprecated is why latest is, "" if it isn't: then the package is as good as gone.
	Deprecated string
	// Counted is whether there are counts, which a restricted package has none of.
	Counted bool
	Year    []Day   // each day of the last 365, the oldest first
	Week    []Share // the last seven days by version, the most first
}

// Day is a day of UTC and the downloads on it.
type Day struct {
	Day       string `json:"day"` // 2025-12-31
	Downloads int64  `json:"downloads"`
}

// Share is a version's part of a week.
type Share struct {
	Version    string
	Downloads  int64
	Deprecated bool
}

// All are the downloads of the year.
func (r Report) All() (all int64) {
	for _, d := range r.Year {
		all += d.Downloads
	}
	return all
}

// Months sums the year up by month, the oldest first, as 2025-12.
func (r Report) Months() (out []Day) {
	for _, d := range r.Year {
		month := d.Day[:len("2006-01")]
		if len(out) == 0 || out[len(out)-1].Day != month {
			out = append(out, Day{Day: month})
		}
		out[len(out)-1].Downloads += d.Downloads
	}
	return out
}

// OnDeprecated is how much of the week, of 100, was of versions that are deprecated.
func (r Report) OnDeprecated() float64 {
	var on, all float64
	for _, s := range r.Week {
		if all += float64(s.Downloads); s.Deprecated {
			on += float64(s.Downloads)
		}
	}
	if all == 0 {
		return 0
	}
	return 100 * on / all
}

// Read reports on packages, in the order they are named.
func (r *Reader) Read(ctx context.Context, names ...string) ([]Report, error) {
	years, err := r.years(ctx, names)
	if err != nil {
		return nil, err
	}
	out := make([]Report, len(names))
	for i, name := range names {
		p, err := r.packument(ctx, name)
		if err != nil {
			return nil, err
		}
		latest := p.Tags["latest"]
		out[i] = Report{Name: name, Latest: latest, Deprecated: p.Versions[latest].Deprecated}
		if out[i].Year, out[i].Counted = years[name]; !out[i].Counted {
			continue
		}
		var week struct {
			Downloads map[string]int64 `json:"downloads"`
		}
		status, _, err := r.get(ctx, r.Downloads+"/versions/"+escaped(name)+"/last-week", nil, &week)
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("%w: the versions of %s: %d", ErrAnswer, name, status)
		}
		for version, n := range week.Downloads {
			out[i].Week = append(out[i].Week, Share{version, n, p.Versions[version].Deprecated != ""})
		}
		slices.SortFunc(out[i].Week, func(a, b Share) int {
			return cmp.Or(cmp.Compare(b.Downloads, a.Downloads), cmp.Compare(a.Version, b.Version))
		})
	}
	return out, nil
}

const mostAtOnce = 128

// counted is a package's downloads by day.
type counted struct {
	Downloads []Day `json:"downloads"`
}

// years are the last 365 days of each package that has counts.
func (r *Reader) years(ctx context.Context, names []string) (map[string][]Day, error) {
	out := map[string][]Day{}
	const year = "/downloads/range/last-year/"
	one := func(name string) error {
		var of counted
		status, _, err := r.get(ctx, r.Downloads+year+name, nil, &of)
		if err != nil {
			return err
		}
		if status == http.StatusOK {
			out[name] = of.Downloads
		} else if status != http.StatusNotFound {
			return fmt.Errorf("%w: the year of %s: %d", ErrAnswer, name, status)
		}
		return nil
	}
	var bare []string // those with no scope
	for _, name := range names {
		if !strings.HasPrefix(name, "@") {
			bare = append(bare, name)
		} else if err := one(name); err != nil {
			return nil, err
		}
	}
	for some := range slices.Chunk(bare, mostAtOnce) {
		if len(some) == 1 { // which has another shape than several
			if err := one(some[0]); err != nil {
				return nil, err
			}
			continue
		}
		var of map[string]*counted // null for one that isn't there
		status, _, err := r.get(ctx, r.Downloads+year+strings.Join(some, ","), nil, &of)
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("%w: the year of %d packages: %d", ErrAnswer, len(some), status)
		}
		for name, c := range of {
			if c != nil {
				out[name] = c.Downloads
			}
		}
	}
	return out, nil
}

// get asks for an address, and reads a 200 as JSON.
func (r *Reader) get(ctx context.Context, address string, header http.Header, into any) (int, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return 0, nil, fmt.Errorf("ask for %s: %w", address, err)
	}
	maps.Copy(req.Header, header)
	resp, err := cmp.Or(r.HTTP, http.DefaultClient).Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("ask for %s: %w", address, err)
	}
	defer resp.Body.Close() //nolint:errcheck // it has been read
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, resp.Body) // so that the connection can be used again
		return resp.StatusCode, resp.Header, nil
	}
	if err := json.NewDecoder(resp.Body).Decode(into); err != nil {
		return resp.StatusCode, nil, fmt.Errorf("read %s: %w", address, err)
	}
	return resp.StatusCode, resp.Header, nil
}
