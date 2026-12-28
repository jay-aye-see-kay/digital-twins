package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// assetClient sends what a client that publishes assets sends: raw bodies with a type, and
// reads that don't follow a redirect unless asked.
type assetClient struct {
	t *testing.T
	f *fixture
}

type assetReply struct {
	status int
	header http.Header
	body   []byte
}

func (c assetClient) send(method, url, token string, body []byte, follow bool, headers ...string) assetReply {
	c.t.Helper()
	if strings.HasPrefix(url, "/") {
		url = c.f.srv.URL + url
	}
	req, err := http.NewRequestWithContext(c.t.Context(), method, url, bytes.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	client := *c.f.srv.Client()
	if !follow {
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	res, err := client.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer closeBody(c.t, res)
	data, err := io.ReadAll(res.Body)
	if err != nil {
		c.t.Fatal(err)
	}
	return assetReply{res.StatusCode, res.Header, data}
}

// object is the JSON object of an answer whose status has to be want.
func (c assetClient) object(r assetReply, want int) map[string]any {
	c.t.Helper()
	if r.status != want {
		c.t.Fatalf("%d %s, want %d", r.status, r.body, want)
	}
	var out map[string]any
	if err := json.Unmarshal(r.body, &out); err != nil {
		c.t.Fatalf("%v: %s", err, r.body)
	}
	return out
}

// TestConsumerPublishesAndDownloadsAssets is a release with binaries, as `gh release
// create v1 dist/*` or a release action makes one: a draft, its assets uploaded to its
// upload_url, then published; and somebody who installs from it, by the API, by the
// asset's own address and by the latest release's, each checked against the digest
// the API gives. A name is taken once, a draft's assets are its writers' alone, and
// the downloads are counted.
//
// Documented: the operations, the upload's name, label and Content-Type, the
// redirect of "Accept: application/octet-stream", the 422 of a name that is taken,
// the limits, `releases/latest/download/`. Believed: the 422's body, that a link
// needs no credential and how long it lasts, what counts as a download. No recording.
// https://docs.github.com/en/rest/releases/assets
// https://docs.github.com/en/repositories/releasing-projects-on-github/linking-to-releases
func TestConsumerPublishesAndDownloadsAssets(t *testing.T) { //nolint:funlen,cyclop,gocognit // one story, step by step
	t.Parallel()
	j := newJobTokens(t, world.BaseJSONL(), jobTokensStart())
	c := assetClient{t, j.f}
	alice, bob := world.Token(world.Alice), world.Token(world.Bob)
	const api = "/repos/" + world.RepoAPI
	small := []byte("#!/bin/sh\necho installed\n")
	large := bytes.Repeat([]byte("twin\x00"), blob.InlineMax/4) // more than fits in its event
	sum := func(data []byte) string {
		s := sha256.Sum256(data)
		return "sha256:" + hex.EncodeToString(s[:])
	}

	draft := j.call(alice, http.MethodPost, api+"/releases", `{"tag_name":"v2.0.0","draft":true}`, http.StatusCreated)
	upload, _, _ := strings.Cut(fmt.Sprint(draft["upload_url"]), "{")
	if !strings.HasPrefix(upload, j.f.srv.URL) || !strings.HasSuffix(fmt.Sprint(draft["upload_url"]), "{?name,label}") {
		t.Fatalf("upload_url: %v", draft["upload_url"])
	}
	script := c.object(c.send(http.MethodPost, upload+"?name=install.sh&label=", alice, small, false, "Content-Type", "text/x-shellscript"), http.StatusCreated)
	binary := c.object(c.send(http.MethodPost, upload+"?name=twin_linux_amd64.tar.gz&label=Linux+(x86)", bob, large, false, "Content-Type", "application/x-gtar"), http.StatusCreated)
	for key, want := range map[string]any{
		"name": "twin_linux_amd64.tar.gz", "label": "Linux (x86)", "state": "uploaded", "content_type": "application/x-gtar",
		"size": float64(len(large)), "digest": sum(large), "download_count": float64(0),
		"url": fmt.Sprintf("%s%s/releases/assets/%.0f", j.f.srv.URL, api, binary["id"]),
	} {
		if binary[key] != want {
			t.Errorf("%s: %v, want %v", key, binary[key], want)
		}
	}
	if by, _ := binary["uploader"].(map[string]any); by["login"] != world.Bob || script["label"] != nil || script["digest"] != sum(small) ||
		!strings.HasPrefix(fmt.Sprint(binary["node_id"]), "RA_") || binary["created_at"] != binary["updated_at"] {
		t.Errorf("the assets: %v, %v", binary, script)
	}
	if page := fmt.Sprint(script["browser_download_url"]); !strings.HasPrefix(page, j.f.srv.URL+"/"+world.RepoAPI+"/releases/download/untagged-") || !strings.HasSuffix(page, "/install.sh") {
		t.Errorf("a draft's asset's browser_download_url: %s", page)
	}

	// A name is taken once, until its asset is deleted.
	one := fmt.Sprintf("%s/releases/assets/%.0f", api, script["id"])
	taken := c.send(http.MethodPost, upload+"?name=install.sh", alice, small, false, "Content-Type", "text/plain")
	if want := `"errors":[{"resource":"ReleaseAsset","code":"already_exists","field":"name"}]`; taken.status != http.StatusUnprocessableEntity || !strings.Contains(string(taken.body), want) {
		t.Errorf("a name again: %d %s", taken.status, taken.body)
	}
	for what, r := range map[string]assetReply{
		"a name that GitHub renames": c.send(http.MethodPost, upload+"?name=my+file.txt", alice, small, false, "Content-Type", "text/plain"),
		"no name":                    c.send(http.MethodPost, upload, alice, small, false, "Content-Type", "text/plain"),
		"no bytes":                   c.send(http.MethodPost, upload+"?name=empty", alice, nil, false, "Content-Type", "text/plain"),
		"a rename onto another":      c.send(http.MethodPatch, one, alice, []byte(`{"name":"twin_linux_amd64.tar.gz"}`), false),
	} {
		if r.status != http.StatusNotImplemented && r.status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", what, r.status, r.body)
		}
	}
	j.call(world.Token(world.Dana), http.MethodDelete, one, "", http.StatusNotImplemented) // a reader of a public repository
	j.call("", http.MethodDelete, one, "", http.StatusUnauthorized)
	j.call(alice, http.MethodDelete, one, "", http.StatusNoContent)
	script = c.object(c.send(http.MethodPost, upload+"?name=install.sh", alice, small, false, "Content-Type", "text/x-shellscript"), http.StatusCreated)
	one = fmt.Sprintf("%s/releases/assets/%.0f", api, script["id"])
	renamed := j.call(alice, http.MethodPatch, one, `{"name":"install","label":"Installer","state":"uploaded"}`, http.StatusOK)
	if renamed["name"] != "install" || renamed["label"] != "Installer" || renamed["updated_at"] == renamed["created_at"] {
		t.Errorf("renamed: %v", renamed)
	}
	j.call(alice, http.MethodPatch, one, `{"name":"install.sh","label":""}`, http.StatusOK)

	// A draft's assets are its writers' alone.
	whole := fmt.Sprintf("%s/releases/%.0f", api, draft["id"])
	for _, path := range []string{one, whole + "/assets"} {
		j.call("", http.MethodGet, path, "", http.StatusNotFound)
		j.call(world.Token(world.Dana), http.MethodGet, path, "", http.StatusNotFound)
	}
	if r := c.send(http.MethodGet, fmt.Sprint(script["browser_download_url"]), "", nil, false); r.status != http.StatusNotFound {
		t.Errorf("a draft's asset by its address: %d %s", r.status, r.body)
	}
	if got := c.send(http.MethodGet, one, bob, nil, true, "Accept", "application/octet-stream"); got.status != http.StatusOK || !bytes.Equal(got.body, small) {
		t.Errorf("a draft's asset, to who can push: %d %q", got.status, got.body)
	}

	// Published, anybody has them, each way.
	published := j.call(alice, http.MethodPatch, whole, `{"draft":false}`, http.StatusOK)
	assets, _ := published["assets"].([]any)
	if len(assets) != 2 {
		t.Fatalf("the release's assets: %v", published["assets"])
	}
	first, _ := assets[0].(map[string]any)
	second, _ := assets[1].(map[string]any)
	if first["name"] != "twin_linux_amd64.tar.gz" || second["name"] != "install.sh" || second["label"] != nil ||
		second["browser_download_url"] != j.f.srv.URL+"/"+world.RepoAPI+"/releases/download/v2.0.0/install.sh" {
		t.Errorf("the published release's assets: %v", assets)
	}
	listed := c.send(http.MethodGet, whole+"/assets?per_page=1", "", nil, false)
	if listed.status != http.StatusOK || !strings.Contains(listed.header.Get("Link"), `rel="next"`) || !strings.Contains(string(listed.body), `"twin_linux_amd64.tar.gz"`) {
		t.Errorf("the list: %d %s %s", listed.status, listed.header.Get("Link"), listed.body)
	}
	bin := fmt.Sprintf("%s/releases/assets/%.0f", api, binary["id"])
	found := c.send(http.MethodGet, bin, "", nil, false, "Accept", "application/octet-stream")
	link := found.header.Get("Location")
	if found.status != http.StatusFound || !strings.HasPrefix(link, j.f.srv.URL+"/_release-assets/") {
		t.Fatalf("the redirect: %d %s", found.status, link)
	}
	got := c.send(http.MethodGet, link, "", nil, false)
	if got.status != http.StatusOK || sum(got.body) != binary["digest"] || got.header.Get("Content-Type") != "application/octet-stream" ||
		got.header.Get("Content-Disposition") != "attachment; filename=twin_linux_amd64.tar.gz" {
		t.Errorf("the bytes: %d, %d of them, %v", got.status, len(got.body), got.header)
	}
	if part := c.send(http.MethodGet, link, "", nil, false, "Range", "bytes=0-3"); part.status != http.StatusPartialContent || string(part.body) != "twin" {
		t.Errorf("a part: %d %q", part.status, part.body)
	}
	for _, path := range []string{"/releases/download/v2.0.0/install.sh", "/releases/latest/download/install.sh"} {
		page := c.send(http.MethodGet, "/"+world.RepoAPI+path, "", nil, false)
		if page.status != http.StatusFound || !strings.HasPrefix(page.header.Get("Location"), "/_release-assets/") {
			t.Errorf("%s: %d %v", path, page.status, page.header)
		}
		if got := c.send(http.MethodGet, "/"+world.RepoAPI+path, "", nil, true); got.status != http.StatusOK || !bytes.Equal(got.body, small) {
			t.Errorf("%s, followed: %d %q", path, got.status, got.body)
		}
	}
	if r := c.send(http.MethodGet, "/"+world.RepoAPI+"/releases/download/v2.0.0/nothing", "", nil, false); r.status != http.StatusNotFound {
		t.Errorf("an asset that isn't there: %d", r.status)
	}
	// Each download of the bytes counted, a part too; a HEAD and a redirect alone didn't.
	c.send(http.MethodHead, link, "", nil, false)
	if n := j.call("", http.MethodGet, bin, "", http.StatusOK)["download_count"]; n != float64(2) {
		t.Errorf("the binary's download_count: %v, want 2", n)
	}
	if n := j.call("", http.MethodGet, one, "", http.StatusOK)["download_count"]; n != float64(3) {
		t.Errorf("the script's download_count: %v, want 3 (one as a draft)", n)
	}

	// A link ends, and one that was altered is none.
	if r := c.send(http.MethodGet, strings.Replace(link, "twin_linux_amd64.tar.gz", "install.sh", 1), "", nil, false); r.status != http.StatusForbidden {
		t.Errorf("a link to another name: %d", r.status)
	}
	if _, _, err := j.f.twin.SetClock(j.f.twin.ReadClock().Now.Add(5 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	if r := c.send(http.MethodGet, link, "", nil, false); r.status != http.StatusForbidden {
		t.Errorf("a link after its time: %d", r.status)
	}
	// Deleted with its release.
	j.call(alice, http.MethodDelete, whole, "", http.StatusNoContent)
	j.call(alice, http.MethodGet, bin, "", http.StatusNotFound)
}
