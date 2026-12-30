package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// flakeTool finds one of the flake's tools, or skips (fails under TWIN_GH_REQUIRED).
func flakeTool(t *testing.T, name string) string {
	t.Helper()
	path, err := exec.LookPath(name)
	if err != nil {
		why := name + " is not on PATH: run inside `nix develop` (docs/tools-and-shipping.md)"
		if os.Getenv("TWIN_GH_REQUIRED") != "" {
			t.Fatal(why)
		}
		t.Skip(why + " (set TWIN_GH_REQUIRED to fail instead)")
	}
	return path
}

// curlAt runs curl with ghcr.io resolved to the twin, and nothing else reachable:
// any other name goes to a proxy that nothing listens on.
type curlAt struct {
	t    *testing.T
	path string
	args []string
}

func (c curlAt) run(args ...string) (string, error) {
	c.t.Helper()
	cmd := exec.CommandContext(c.t.Context(), c.path, append(c.args, args...)...) //nolint:gosec // G204: the test's own arguments
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + c.t.TempDir()}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (c curlAt) must(args ...string) string {
	c.t.Helper()
	out, err := c.run(args...)
	if err != nil {
		c.t.Fatalf("curl %v: %v\n%s", args, err, out)
	}
	return out
}

// ghcrOverTLS is a twin with alice in it and a certificate for ghcr.io, and a curl
// that trusts it. One that wasn't told to doesn't.
func ghcrOverTLS(t *testing.T) (root string, trusting curlAt) {
	t.Helper()
	openssl, curl := flakeTool(t, "openssl"), flakeTool(t, "curl")
	dir := t.TempDir()
	cert, key := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if out, err := exec.CommandContext(t.Context(), openssl, "req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:P-256", "-nodes", "-days", "2", //nolint:gosec // G204: the flake's openssl
		"-subj", "/CN=twin-test", "-addext", "subjectAltName=DNS:ghcr.io", "-keyout", key, "-out", cert).CombinedOutput(); err != nil {
		t.Fatalf("openssl: %v\n%s", err, out)
	}
	seed := filepath.Join(dir, "seed.jsonl")
	if err := os.WriteFile(seed, []byte([]eventlog.Draft{
		eventlog.Draft{Actor: "alice", At: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Payload: orgdomain.UserCreated{Login: "alice"}},
		eventlog.Draft{Actor: "alice", At: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Payload: orgdomain.TokenIssued{Token: "packager", Login: "alice", Scopes: []string{"write:packages"}}},
	}), 0o600); err != nil {
		t.Fatal(err)
	}
	at, _, stop := runOrigins(t, "--seed-file", seed, "--container-addr", "127.0.0.1:0", "--registry-tls-cert", cert, "--registry-tls-key", key)
	t.Cleanup(func() {
		if err := stop(); err != nil {
			t.Error(err)
		}
	})
	_, port, err := net.SplitHostPort(at.container)
	if err != nil {
		t.Fatal(err)
	}
	root = "https://ghcr.io:" + port
	untrusting := curlAt{t, curl, []string{"--disable", "--silent", "--show-error", "--proxy", "http://127.0.0.1:1", "--noproxy", "ghcr.io", "--resolve", "ghcr.io:" + port + ":127.0.0.1"}}
	if out, err := untrusting.run(root + "/v2/"); err == nil || !strings.Contains(out, "certificate") {
		t.Errorf("a client that wasn't told to trust it: %v, %s", err, out)
	}
	return root, curlAt{t, curl, append(untrusting.args, "--cacert", cert)}
}

// TestCurlReachesGhcrOverTLS is docs/packages.md's way for what says ghcr.io,
// unmodified: the name resolved to the twin, and a certificate for it, which
// openssl makes and the client is told to trust. curl signs in, pushes an image and
// pulls it, following only what the registry names, all of it on https://ghcr.io.
func TestCurlReachesGhcrOverTLS(t *testing.T) {
	t.Parallel()
	root, c := ghcrOverTLS(t)

	// The challenge's realm is where to sign in.
	const image = "/v2/alice/web"
	challenge := c.must("--head", root+image+"/manifests/1")
	_, realm, _ := strings.Cut(challenge, `realm="`)
	realm, _, _ = strings.Cut(realm, `"`)
	if realm != root+"/token" {
		t.Fatalf("the realm is %q in\n%s", realm, challenge)
	}
	var signedIn struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal([]byte(c.must("--user", "alice:packager", realm+"?service=ghcr.io&scope=repository:alice/web:pull,push")), &signedIn); err != nil || signedIn.Token == "" {
		t.Fatalf("signing in: %v", err)
	}
	c.args = append(c.args, "--fail", "--header", "Authorization: Bearer "+signedIn.Token)

	// A push: the config, which is all this image has, and the manifest.
	const config = `{"architecture":"arm64","os":"linux","rootfs":{"type":"layers","diff_ids":[]},"config":{}}`
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(config)))
	upload := c.must("--request", "POST", "--output", os.DevNull, "--write-out", "%header{location}", root+image+"/blobs/uploads/")
	if !strings.HasPrefix(upload, root+image+"/blobs/uploads/") {
		t.Fatalf("the upload goes on at %q", upload)
	}
	c.must("--request", "PUT", "--header", "Content-Type: application/octet-stream", "--data-binary", config, upload+"?digest="+digest)
	const media = "application/vnd.oci.image.manifest.v1+json"
	manifest := `{"schemaVersion":2,"mediaType":"` + media + `","config":{"mediaType":"application/vnd.oci.image.config.v1+json","digest":"` + digest + `","size":` + strconv.Itoa(len(config)) + `},"layers":[]}`
	c.must("--request", "PUT", "--header", "Content-Type: "+media, "--data-binary", manifest, root+image+"/manifests/1")

	// A pull, which has to name the manifest's type, and whose blob is a redirect to follow.
	if got := c.must("--header", "Accept: "+media, root+image+"/manifests/1"); got != manifest {
		t.Errorf("the manifest is %s", got)
	}
	if out, err := c.run(root + image + "/manifests/1"); err == nil || !strings.Contains(out, "error: 404") {
		t.Errorf("the manifest, with no type asked for: %s, %v", out, err)
	}
	if to := c.must("--output", os.DevNull, "--write-out", "%{http_code} %{redirect_url}", root+image+"/blobs/"+digest); !strings.HasPrefix(to, strconv.Itoa(http.StatusTemporaryRedirect)+" "+root+"/_blobs/"+digest) {
		t.Errorf("the blob is at %s", to)
	}
	if got := c.must("--location", root+image+"/blobs/"+digest); got != config {
		t.Errorf("the blob is %s", got)
	}
}
