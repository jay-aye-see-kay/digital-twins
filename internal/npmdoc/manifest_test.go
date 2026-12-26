package npmdoc_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
)

const (
	aShasum = "da39a3ee5e6b4b0d3255bfef95601890afd80709"
	other   = `"sha256-47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU="`
)

func anIntegrity() string { return npmdoc.NewDistHash().Dist().Integrity }

func dist() string { return `{"shasum":"` + aShasum + `","integrity":"` + anIntegrity() + `"}` }

func TestReadManifest(t *testing.T) {
	t.Parallel()
	raw := `{"name":"web","version":"1.0.0","description":"d","license":{"type":"MIT"},"repository":{"url":"acme/web"},"dist":` + dist() + `}`
	m, refused := npmdoc.ReadManifest(json.RawMessage(raw), "web", "1.0.0")
	if refused != nil {
		t.Fatalf("%+v", refused)
	}
	if s, refused := m.Text("description"); s != "d" || refused != nil {
		t.Errorf("description %q, %+v", s, refused)
	}
	if s, refused := m.Text("homepage"); s != "" || refused != nil {
		t.Errorf("homepage %q, %+v", s, refused)
	}
	// One member that can't be read is no other's trouble.
	if _, refused := m.Text("license"); refused == nil || *refused != (npmdoc.ManifestRefusal{Reason: npmdoc.ManifestNotText, Member: "license"}) {
		t.Errorf("license: %+v", refused)
	}
	if s, refused := m.RepositoryURL(); s != "acme/web" || refused != nil {
		t.Errorf("repository %q, %+v", s, refused)
	}
	if d, refused := m.Dist(); d != npmdoc.NewDistHash().Dist() || d.Shasum != aShasum || refused != nil {
		t.Errorf("dist %+v, %+v", d, refused)
	}
}

func TestManifestRefusals(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]npmdoc.ManifestRefusal{
		"\"\xff\"":                       {Reason: npmdoc.ManifestNotUTF8},
		`[]`:                             {Reason: npmdoc.ManifestMalformed},
		"null\n":                         {Reason: npmdoc.ManifestNull, Got: "null"},
		`{"Name":"web"}`:                 {Reason: npmdoc.ManifestOther, Member: "name", Want: "web"},
		`{"name":1}`:                     {Reason: npmdoc.ManifestOther, Member: "name", Got: "1", Want: "web"},
		`{"name":"web","version":"1.0"}`: {Reason: npmdoc.ManifestOther, Member: "version", Got: `"1.0"`, Want: "1.0.0"},
	} {
		_, got := npmdoc.ReadManifest(json.RawMessage(raw), "web", "1.0.0")
		if got == nil || (got.Err != nil) != (want.Reason == npmdoc.ManifestMalformed) {
			t.Errorf("%s: %+v", raw, got)
			continue
		}
		if got.Err = nil; *got != want {
			t.Errorf("%s: %+v, want %+v", raw, *got, want)
		}
	}
	for raw, want := range map[string]npmdoc.ManifestRefusal{
		`{}`:                      {Reason: npmdoc.ManifestNoDist},
		`{"dist":null}`:           {Reason: npmdoc.ManifestNull, Got: "null"},
		`{"dist":{"shasum":"x"}}`: {Reason: npmdoc.ManifestNoHash},
		`{"dist":{"shasum":"x","integrity":"x"}}`:                         {Reason: npmdoc.ManifestShasum, Got: "x"},
		`{"dist":{"shasum":"` + aShasum + `","integrity":` + other + `}}`: {Reason: npmdoc.ManifestIntegrity, Got: strings.Trim(other, `"`)},
		`{"dist":{"shasum":"` + aShasum + `","integrity":"sha512-AA=="}}`: {Reason: npmdoc.ManifestIntegrityHash, Got: "sha512-AA=="},
	} {
		var m npmdoc.Manifest
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			t.Fatal(err)
		}
		if _, got := m.Dist(); got == nil || *got != want {
			t.Errorf("%s: %+v, want %+v", raw, got, want)
		}
	}
	for raw, want := range map[string]npmdoc.ManifestRefusal{
		`{"repository":1}`:         {Reason: npmdoc.ManifestRepository},
		`{"repository":{"url":1}}`: {Reason: npmdoc.ManifestNotText, Member: "repository.url"},
	} {
		var m npmdoc.Manifest
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			t.Fatal(err)
		}
		if _, got := m.RepositoryURL(); got == nil || *got != want {
			t.Errorf("%s: %+v, want %+v", raw, got, want)
		}
	}
}
