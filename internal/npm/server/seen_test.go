package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/seen"
)

const root = "../../.."

// TestAnswersAsNpmWasSeenTo asks the twin what the public evidence asked npm, as nobody.
// What it answers and doesn't leave for later is npm's to the byte, and its headers are.
func TestAnswersAsNpmWasSeenTo(t *testing.T) {
	t.Parallel()
	f := at(t)
	var answered []int
	for _, a := range seen.Read(t, root) {
		if slices.Contains(ofPackages(), a.Number) {
			continue // TestPackagesAsNpmWasSeenToHaveThem has the packages
		}
		origin := f.url
		if a.URL.Host == "api.npmjs.org" {
			origin = f.downloads
		}
		got := f.via(http.DefaultClient, a.Method, origin+a.URL.RequestURI(), "", "")
		if got.status == http.StatusNotImplemented {
			continue
		}
		answered = append(answered, a.Number)
		if want := body(t, a.Number); got.status != a.Status || got.raw != want {
			t.Errorf("O%03d, %s: %d %s, want %d %s", a.Number, a.URL, got.status, got.raw, a.Status, want)
		}
		if length := a.Header.Get("Content-Length"); length != "" && length != strconv.Itoa(len(got.raw)) {
			t.Errorf("O%03d: %d bytes, and npm's was %s", a.Number, len(got.raw), length)
		}
		for name := range a.Header {
			if want := a.Header.Get(name); !itsOwn(name) && got.header.Get(name) != want {
				t.Errorf("O%03d: %s is %q, want %q", a.Number, name, got.header.Get(name), want)
			}
		}
		for name := range got.header {
			// npm answers over HTTP/2, where nothing says that there is no body.
			if name == "Content-Length" && got.raw == "" {
				continue
			}
			if a.Header[name] == nil {
				t.Errorf("O%03d: npm sends no %s", a.Number, name)
			}
		}
	}
	if want := []int{16, 18, 19, 20, 21, 35, 36, 37, 40, 43, 44, 45, 46, 48, 79, 80, 81, 82, 91}; !slices.Equal(answered, want) {
		t.Errorf("the twin answers %v, want %v", answered, want)
	}
}

// itsOwn is whether a header is Cloudflare's, or one of the moment's: npm's news of the day
// (docs/npm.md, "Conventions of the registry's origin") and the time.
func itsOwn(name string) bool {
	return slices.Contains([]string{"Date", "Set-Cookie", "Server", "Npm-Notice"}, name) || strings.HasPrefix(name, "Cf-")
}

// body is the body in a file of the evidence that was not reduced, as it was sent.
func body(t *testing.T, number int) string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(root, seen.Dir, fmt.Sprintf("%03d-*.json", number)))
	if err != nil || len(files) != 1 {
		t.Fatalf("O%03d: %v, %v", number, files, err)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Response struct {
			Body json.RawMessage `json:"body"`
		} `json:"response"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := json.Compact(&out, file.Response.Body); err != nil {
		t.Fatal(err)
	}
	if out.String() == "null" {
		return ""
	}
	return out.String()
}
