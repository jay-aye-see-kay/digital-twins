package npmdoc_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
)

func encoded(t *testing.T, o npmdoc.Object) string {
	t.Helper()
	out, err := npmdoc.Encode(o)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// A manifest is served in the order it was sent, with the registry's address for its
// tarball, and an install's part of it by the registry's own list.
func TestPublishedForInstall(t *testing.T) {
	t.Parallel()
	const manifest = `{"version":"1.0.0","name":"web","description":"<b>","directories":{},"scripts":{"install":"make"},"dist":{"tarball":"theirs","shasum":"x"},"bin":"b.js"}`
	o, err := npmdoc.Published(json.RawMessage(manifest), "ours")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := encoded(t, o), `{"version":"1.0.0","name":"web","description":"<b>","directories":{},"scripts":{"install":"make"},"dist":{"tarball":"ours","shasum":"x"},"bin":"b.js"}`; got != want {
		t.Errorf("published: %s", got)
	}
	if got, want := encoded(t, npmdoc.ForInstall(o)), `{"version":"1.0.0","name":"web","dist":{"tarball":"ours","shasum":"x"},"bin":"b.js","hasInstallScript":true}`; got != want {
		t.Errorf("for an install: %s", got)
	}
	if got, want := encoded(t, npmdoc.ForInstall(o.With("scripts", nil), "directories")), `{"version":"1.0.0","name":"web","directories":{},"dist":{"tarball":"ours","shasum":"x"},"bin":"b.js"}`; got != want {
		t.Errorf("for an install, with directories: %s", got)
	}
	if _, err := npmdoc.Published(json.RawMessage(`{"dist":[]}`), "ours"); !errors.Is(err, npmdoc.ErrNotObject) {
		t.Errorf("a dist that is a list: %v", err)
	}
}
