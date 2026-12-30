package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/container"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerFindsATagsDigest is a deploy tool that pins an image: it lists the
// organisation's packages with a token that has read:packages, gets the one it
// deploys by the url the list gave, pages through its versions by Link until one
// has the tag, and deploys that version's name, a digest. The container registry
// has to serve the same manifest for the tag as for the digest.
//
// Source: https://docs.github.com/en/rest/packages/packages (believed: no
// capture reads a package yet).
func TestConsumerFindsATagsDigest(t *testing.T) {
	t.Parallel()
	d := newDeployer(t)
	var listed []packageItem
	// The private ones only: the organisation has an internal package too, which
	// the twin can't list (K2 in docs/packages.md).
	d.read("/orgs/acme/packages?package_type=container&visibility=private", &listed)
	i := slices.IndexFunc(listed, func(p packageItem) bool { return p.Name == "depot/server" })
	if i < 0 {
		t.Fatalf("acme's packages: %+v", listed)
	}
	path, ours := strings.CutPrefix(listed[i].URL, d.srv.URL)
	if !ours {
		t.Fatalf("the package's url leaves the twin: %s", listed[i].URL)
	}
	var got packageItem
	if d.read(path, &got); got != listed[i] {
		t.Errorf("the package is %+v, and was listed as %+v", got, listed[i])
	}
	tagged, versions := d.tags(path + "/versions?per_page=1")
	if versions != got.VersionCount || len(tagged) != 4 || tagged["latest"] != tagged["1.1"] || tagged["1.0"] == tagged["1.1"] {
		t.Errorf("%d versions of %d, tagged %v", versions, got.VersionCount, tagged)
	}

	registry := httptest.NewServer(container.New(d.twin.Twin, ""))
	defer registry.Close()
	bearer := signInToPull(t, registry, deployer, "acme/depot/server")
	for tag, name := range tagged {
		byTag := pullManifest(t, registry, bearer, "acme/depot/server", tag)
		byDigest := pullManifest(t, registry, bearer, "acme/depot/server", name)
		if said := byTag.header.Get("Docker-Content-Digest"); said != name || digest.FromString(byTag.body).String() != name || byTag.body != byDigest.body {
			t.Errorf("REST says %s is %s, and the registry %s", tag, name, said)
		}
	}
}

// deployer is the tool's token, dana's: she is a member with read on acme/depot.
const deployer = "deployer"

// deployClient reads the packages story's twin over REST with it.
type deployClient struct{ *fixture }

func newDeployer(t *testing.T) deployClient {
	t.Helper()
	seed := twintest.Stories(t, world.StoryPackages)
	clk, err := clock.NewManual(start())
	if err != nil {
		t.Fatal(err)
	}
	f := serveTwin(t, "", seed, twin.Config{Clock: clk})
	issued := f.tell(eventlog.By("dana", orgdomain.TokenIssued{Token: deployer, Login: "dana", Scopes: []string{"read:packages"}}))
	if issued.status >= http.StatusMultipleChoices {
		t.Fatalf("a token: %d %s", issued.status, issued.body)
	}
	return deployClient{f}
}

type packageItem struct {
	Name         string `json:"name"`
	URL          string `json:"url"`
	VersionCount int    `json:"version_count"`
}

func (d deployClient) read(path string, into any) reply {
	d.t.Helper()
	r := d.do(http.MethodGet, path, deployer, "")
	if r.status != http.StatusOK {
		d.t.Fatalf("GET %s: %d %s", path, r.status, r.body)
	}
	if err := json.Unmarshal([]byte(r.body), into); err != nil {
		d.t.Fatal(err)
	}
	return r
}

// tags follows a list of versions to its end by Link: the version each tag is on,
// and how many versions there were.
func (d deployClient) tags(next string) (tagged map[string]string, versions int) {
	d.t.Helper()
	tagged = map[string]string{}
	for next != "" {
		var page []struct {
			Name     string `json:"name"`
			Metadata struct {
				Container struct {
					Tags []string `json:"tags"`
				} `json:"container"`
			} `json:"metadata"`
		}
		r := d.read(next, &page)
		for _, v := range page {
			versions++
			for _, tag := range v.Metadata.Container.Tags {
				tagged[tag] = v.Name
			}
		}
		next = ""
		for l := range strings.SplitSeq(r.header.Get("Link"), ", ") {
			if target, ok := strings.CutSuffix(l, `>; rel="next"`); ok {
				next = strings.TrimPrefix(target, "<"+d.srv.URL)
			}
		}
	}
	return tagged, versions
}

// signInToPull is a registry token for the repository, for a GitHub token.
func signInToPull(t *testing.T, registry *httptest.Server, token, repository string) string {
	t.Helper()
	return signIn(t, registry, token, repository, "pull")
}

// signIn is a registry token for the actions.
func signIn(t *testing.T, registry *httptest.Server, token, repository, actions string) string {
	t.Helper()
	r := fromRegistry(t, registry, "/token?service=ghcr.io&scope=repository:"+repository+":"+actions, func(r *http.Request) { r.SetBasicAuth("anyone", token) })
	var got struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal([]byte(r.body), &got); err != nil || got.Token == "" {
		t.Fatalf("signing in: %d %s", r.status, r.body)
	}
	return got.Token
}

func pullManifest(t *testing.T, registry *httptest.Server, bearer, repository, reference string) reply {
	t.Helper()
	r := fromRegistry(t, registry, fmt.Sprintf("/v2/%s/manifests/%s", repository, reference), pulls(bearer))
	if r.status != http.StatusOK {
		t.Fatalf("%s: %d %s", reference, r.status, r.body)
	}
	return r
}

// pulls signs a pull of an image's manifest, whose type the registry has to be
// asked for.
func pulls(bearer string) func(*http.Request) {
	return func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+bearer)
		r.Header.Set("Accept", ocispec.MediaTypeImageManifest)
	}
}

func fromRegistry(t *testing.T, registry *httptest.Server, path string, sign func(*http.Request)) reply {
	t.Helper()
	f := &fixture{t: t, srv: registry}
	return f.doWith(http.MethodGet, path, "", sign)
}
