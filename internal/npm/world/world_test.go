package world_test

import (
	"bytes"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

func committed(t *testing.T) []byte {
	t.Helper()
	seed, err := os.ReadFile("base.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return seed
}

func TestBaseSeedIsCurrent(t *testing.T) {
	t.Parallel()
	want, err := world.Base().JSONL()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(committed(t), want) {
		t.Error("internal/npm/world/base.jsonl is stale: run `mise run gen` and commit the result")
	}
}

// served is a twin of the committed seed at the seed's end, by its two origins.
type served struct {
	t                   *testing.T
	registry, downloads string
}

func serve(t *testing.T) served {
	t.Helper()
	seed := committed(t)
	lines := bytes.Split(bytes.TrimSpace(seed), []byte("\n"))
	var last struct {
		At time.Time `json:"at"`
	}
	if err := json.Unmarshal(lines[len(lines)-1], &last); err != nil {
		t.Fatal(err)
	}
	clk, err := clock.NewManual(last.At)
	if err != nil {
		t.Fatal(err)
	}
	store, err := blob.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tw, err := twin.New(twin.Config{Blobs: store, Clock: clk, Rand: rng.New(1), Seed: bytes.NewReader(seed)})
	if err != nil {
		t.Fatal(err)
	}
	h := server.New(tw, "")
	registry, downloads := httptest.NewServer(h.Registry), httptest.NewServer(h.Downloads)
	t.Cleanup(func() {
		registry.Close()
		downloads.Close()
		_ = tw.Close()
		_ = store.Close()
	})
	return served{t, registry.URL, downloads.URL}
}

func (s served) get(token, url string) (int, http.Header, []byte) {
	s.t.Helper()
	req, err := http.NewRequestWithContext(s.t.Context(), http.MethodGet, url, nil)
	if err != nil {
		s.t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close() //nolint:errcheck // a test's
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		s.t.Fatal(err)
	}
	return resp.StatusCode, resp.Header, body
}

func (s served) read(token, url string, into any) {
	s.t.Helper()
	status, _, body := s.get(token, url)
	if err := json.Unmarshal(body, into); status != http.StatusOK || err != nil {
		s.t.Fatalf("%s: %d %s, %v", url, status, body, err)
	}
}

func TestBaseSavesToTheSameBytes(t *testing.T) {
	t.Parallel()
	s := serve(t)
	if status, _, saved := s.get("", s.registry+"/_twin/events"); status != http.StatusOK || !bytes.Equal(saved, committed(t)) {
		t.Errorf("%d, and other bytes than the seed's", status)
	}
}

func packages() []string {
	return []string{world.Web, world.Charts, world.Billing, world.OldName, world.CLI}
}

// TestWhoReadsWhat is what each token of the cast is for, beside publishing.
func TestWhoReadsWhat(t *testing.T) {
	t.Parallel()
	s := serve(t)
	for token, sees := range map[string]struct {
		name    string // "" for a token that is no longer good
		billing bool
	}{
		world.OwenToken: {world.Owen, true}, world.AliceToken: {world.Alice, true}, world.BobToken: {world.Bob, true},
		world.CIToken: {world.Alice, true}, world.DashboardToken: {world.Owen, true}, world.EndedToken: {"", false}, "": {"", false},
	} {
		status, _, body := s.get(token, s.registry+"/-/whoami")
		if (status == http.StatusOK) != (sees.name != "") || sees.name != "" && string(body) != `{"username":"`+sees.name+`"}` {
			t.Errorf("%q is %d %s", token, status, body)
		}
		for _, name := range packages() {
			want := http.StatusOK
			if name == world.Billing && !sees.billing {
				want = http.StatusNotFound
			}
			if status, _, _ := s.get(token, s.registry+"/"+name); status != want {
				t.Errorf("%q is told of %s with a %d", token, name, status)
			}
		}
	}
}

// addresses are all of the web's in a JSON value, by the members they are in.
func addresses(v any, member string, found map[string][]string) {
	switch v := v.(type) {
	case map[string]any:
		for key, x := range v {
			at := key
			if key == "url" { // of a repository, or of bugs
				at = member
			}
			addresses(x, at, found)
		}
	case []any:
		for _, x := range v {
			addresses(x, member, found)
		}
	case string:
		if strings.Contains(v, "://") {
			found[member] = append(found[member], v)
		}
	}
}

// TestAddressesStayOnTheTwin: every address in what the twin says of the world leads to a
// tarball that it has, whose bytes are the version's, but for those that a publisher wrote
// about the package. They name no host that is somebody's, but for the repository.
func TestAddressesStayOnTheTwin(t *testing.T) {
	t.Parallel()
	s := serve(t)
	tarballs := 0
	for _, name := range packages() {
		var p struct {
			Versions map[string]struct {
				Dist struct{ Tarball, Integrity string }
			}
		}
		s.read(world.AliceToken, s.registry+"/"+name, &p)
		for version, v := range p.Versions {
			status, header, body := s.get(world.AliceToken, v.Dist.Tarball)
			sum := sha512.Sum512(body)
			if got := "sha512-" + base64.StdEncoding.EncodeToString(sum[:]); status != http.StatusOK || header.Get("Location") != "" || got != v.Dist.Integrity {
				t.Errorf("%s@%s: %d of %d bytes", name, version, status, len(body))
			}
			tarballs++
		}
		escaped := strings.ReplaceAll(name, "/", "%2f")
		for _, url := range []string{
			s.registry + "/" + name, s.registry + "/" + name + "/latest", s.registry + "/-/package/" + escaped + "/dist-tags",
			s.registry + "/-/package/" + escaped + "/collaborators", s.registry + "/-/package/" + escaped + "/visibility",
			s.registry + "/-/org/acme/package", s.registry + "/-/user/alice/package", s.downloads + "/versions/" + escaped + "/last-week",
			s.downloads + "/downloads/range/last-year",
		} {
			var v any
			s.read(world.AliceToken, url, &v)
			found := map[string][]string{}
			addresses(v, "", found)
			for _, member := range slices.Sorted(maps.Keys(found)) {
				at, known := map[string]string{"tarball": s.registry + "/", "homepage": "https://acme.test/", "bugs": "https://acme.test/", "repository": "git+https://github.com/acme/"}[member]
				for _, address := range found[member] {
					if !known || !strings.HasPrefix(address, at) {
						t.Errorf("%s has %s in %s", url, address, member)
					}
				}
			}
		}
	}
	if tarballs != 22 {
		t.Errorf("%d versions", tarballs)
	}
}

// TestAYear is what a dashboard finds: 2025 whole, one more day for each that passes until
// February, and nothing after.
func TestAYear(t *testing.T) {
	t.Parallel()
	s := serve(t)
	type point struct {
		Downloads  int64
		Start, End string
	}
	count := func(period, name string) (p point) {
		t.Helper()
		s.read("", s.downloads+"/downloads/point/"+period+"/"+name, &p)
		return p
	}
	var all int64
	for _, name := range []string{world.Web, world.Charts, world.OldName, world.CLI} {
		year := count("last-year", name)
		if year.Start != "2025-01-01" || year.End != "2025-12-31" || year.Downloads < 10_000 {
			t.Errorf("%s: %+v", name, year)
		}
		all += year.Downloads
	}
	if status, _, _ := s.get(world.OwenToken, s.downloads+"/downloads/point/last-year/"+world.Billing); status != http.StatusNotFound {
		t.Errorf("a restricted package's downloads are a %d", status)
	}
	if total := count("last-year", ""); total.Downloads <= all { // which has the restricted one
		t.Errorf("all of npm has %d, and the public packages %d", total.Downloads, all)
	}
	for _, day := range []struct {
		now  string
		some bool
	}{{"2026-01-31T00:00:00Z", true}, {"2026-02-01T00:00:00Z", true}, {"2026-02-02T00:00:00Z", false}} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.registry+"/_twin/clock", strings.NewReader(`{"set":"`+day.now+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if got := count("last-day", world.Web); resp.StatusCode != http.StatusOK || (got.Downloads > 0) != day.some {
			t.Errorf("at %s, %d: %+v", day.now, resp.StatusCode, got)
		}
	}
}
