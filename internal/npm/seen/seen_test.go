package seen

import (
	"errors"
	"net/http"
	"reflect"
	"testing"
	"testing/fstest"

	"github.com/jay-aye-see-kay/digital-twins/internal/restdesc"
)

// The files are read as docs/public-npm.md cites them, with what the reduction adds gone.
func TestRead(t *testing.T) {
	t.Parallel()
	all := map[int]Answer{}
	for _, a := range Read(t, "../../..") {
		all[a.Number] = a
	}
	if len(all) != 78 {
		t.Errorf("%d answers, want 78", len(all))
	}
	if a := all[3]; a.Method != http.MethodGet || a.URL.Path != "/tiny-tarball" || a.Request.Get("Accept") == "" || a.Status != 200 || a.Media() != "application/vnd.npm.install-v1+json" {
		t.Errorf("O003 is %+v", a)
	}
	if a := all[36]; a.Status != 401 || a.Body != nil || a.Media() != "" {
		t.Errorf("O036 has a body: %+v", a)
	}
	if a := all[20]; a.Body != "Not Found" || a.Media() != "application/json" {
		t.Errorf("O020 is %+v", a)
	}
	semver, _ := all[24].Body.(map[string]any)
	for name, want := range map[string]any{"name": "semver", "readme": restdesc.Unknown{}, "users": restdesc.Unknown{}, "members": nil, "versions_count": nil, "time_count": nil} {
		if !reflect.DeepEqual(semver[name], want) {
			t.Errorf("O024 has %s %v, want %v", name, semver[name], want)
		}
	}
	for number, want := range map[int]int{42: 6, 51: 3, 86: 2, 64: 3} { // access, no object, versions, a total
		if body, _ := all[number].Body.(map[string]any); len(body) != want || body["count"] != nil || body["sum"] != nil {
			t.Errorf("O%03d is %v", number, body)
		}
	}
}

func TestReadRefusesWhatIsNoEvidence(t *testing.T) {
	t.Parallel()
	for name, files := range map[string]fstest.MapFS{
		"nothing":       {},
		"notes alone":   {"001-note.json": {Data: []byte(`{"kind":"note"}`)}},
		"not JSON":      {"001-x.json": {Data: []byte(`{`)}},
		"no number":     {"x.json": {Data: []byte(`{"kind":"exchange","persona":"anon"}`)}},
		"somebody's":    {"001-x.json": {Data: []byte(`{"kind":"exchange","persona":"alice"}`)}},
		"a bad address": {"001-x.json": {Data: []byte(`{"kind":"exchange","persona":"anon","request":{"url":"http://[x"}}`)}},
	} {
		if _, err := read(files); !errors.Is(err, ErrFile) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
