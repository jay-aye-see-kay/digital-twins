package npmtest_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmtest"
)

// npm itself publishes a package with no scope to a registry that is for every one,
// and what it sends is read. A client whose registry is for one scope asks it of
// nothing else.
func TestNPMPublishesWithNoScope(t *testing.T) {
	t.Parallel()
	store, err := blob.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var (
		mu    sync.Mutex
		asked int
		doc   *npmdoc.Document
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		asked++
		if r.Method != http.MethodPut || r.URL.Path != "/web" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"Not found"}`)
			return
		}
		var refused *npmdoc.BodyRefusal
		if doc, refused = npmdoc.Read(r.Body, store, npmdoc.Limits{Attachments: 2, Attachment: 1 << 20, Rest: 1 << 20, Text: npmdoc.Provenance}); refused != nil {
			t.Errorf("%+v", *refused)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(srv.Close)

	scoped := npmtest.New(t, srv.URL, "a-token", "@acme")
	if out, err := scoped.Run("npm", "view", "web", "--fetch-retries=0"); err == nil || asked != 0 {
		t.Errorf("a registry for @acme was asked %d times for web: %v, %s", asked, err, out)
	}

	c := npmtest.New(t, srv.URL, "a-token")
	c.Write("package.json", `{"name":"web","version":"1.0.0"}`)
	c.Must("npm", "publish")
	mu.Lock()
	defer mu.Unlock()
	if doc == nil || len(doc.Attachments) != 1 {
		t.Fatalf("npm sent %+v", doc)
	}
	defer doc.Cancel()
	var versions map[string]json.RawMessage
	if refused := doc.Member("versions", &versions); refused != nil {
		t.Fatalf("%+v", *refused)
	}
	m, refused := npmdoc.ReadManifest(versions["1.0.0"], "web", "1.0.0")
	if refused != nil {
		t.Fatalf("%+v", *refused)
	}
	if dist, refused := m.Dist(); refused != nil || dist != doc.Attachments[0].Dist || doc.Attachments[0].Name != "web-1.0.0.tgz" {
		t.Errorf("its dist is %+v, %+v, and its tarball %+v", dist, refused, doc.Attachments[0])
	}
}
