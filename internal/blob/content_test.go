package blob_test

import (
	"encoding/json"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
)

// TestContentJSON: a text is told and saved as itself, whichever way it was told; bytes
// that are no text, and a blob that is only named, as the blob they are.
func TestContentJSON(t *testing.T) {
	t.Parallel()
	inline, err := json.Marshal(blob.NewRef([]byte("ok <1>\n")))
	if err != nil {
		t.Fatal(err)
	}
	bytes, err := json.Marshal(blob.NewRef([]byte{0xff, 0xfe}))
	if err != nil {
		t.Fatal(err)
	}
	named, err := json.Marshal(blob.Ref{Digest: blob.Text("x").Digest, Size: 1})
	if err != nil {
		t.Fatal(err)
	}
	for told, saved := range map[string]string{
		`"ok \u003c1\u003e\n"`: `"ok \u003c1\u003e\n"`,
		string(inline):         `"ok \u003c1\u003e\n"`,
		`""`:                   `""`,
		string(bytes):          string(bytes),
		string(named):          string(named),
	} {
		var c blob.Content
		if err := json.Unmarshal([]byte(told), &c); err != nil {
			t.Errorf("%s: %v", told, err)
			continue
		}
		if err := (blob.Source)(nil).Check(c.Ref); err != nil && told != string(named) {
			t.Errorf("%s: %v", told, err)
		}
		if got, err := json.Marshal(c); err != nil || string(got) != saved {
			t.Errorf("%s is saved as %s (%v), want %s", told, got, err, saved)
		}
	}
	for _, told := range []string{`7`, `{"digest":"sha256:0","length":3}`, `["a"]`} {
		if err := json.Unmarshal([]byte(told), new(blob.Content)); err == nil {
			t.Errorf("%s is a content", told)
		}
	}
}
