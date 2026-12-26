package links_test

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/links"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// TestLinks: a link is its artifact's alone, for a minute, and that of the twin's seed.
func TestLinks(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_796_774_400, 0)
	s := links.New(rng.New(1))
	u, err := url.Parse("http://x" + s.Link("uuid", "a b/ü?.txt", now))
	if err != nil {
		t.Fatal(err)
	}
	if s.Link("uuid", "a", now) != links.New(rng.New(1)).Link("uuid", "a", now) {
		t.Error("the same seed gives another link")
	}
	for _, c := range []struct {
		name         string
		by           links.Signer
		path         string
		at           time.Duration
		signed, over bool
	}{
		{"at once", s, u.Path, 0, true, false},
		{"in its last second", s, u.Path, 59 * time.Second, true, false},
		{"after its minute", s, u.Path, 60 * time.Second, true, true},
		{"of another file", s, u.Path + "x", 0, false, false},
		{"by another twin", links.New(rng.New(2)), u.Path, 0, false, false},
	} {
		uuid, signed, over := c.by.Good(c.path, u.Query(), now.Add(c.at))
		if uuid != "uuid" || signed != c.signed || over != c.over {
			t.Errorf("%s: %s, signed %t, over %t", c.name, uuid, signed, over)
		}
	}
	signature := u.Query().Get("Signature")
	// The last character but for the = has two bits that are no part of the 32 bytes.
	const letters = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	last := strings.IndexByte(letters, signature[len(signature)-2])
	for name, altered := range map[string]string{
		"a spare bit": signature[:len(signature)-2] + letters[last^1:last^1+1] + "=", "a line's end": signature[:9] + "\n" + signature[9:], "no padding": signature[:len(signature)-1],
	} {
		if _, signed, _ := s.Good(u.Path, url.Values{"Expires": u.Query()["Expires"], "Signature": {altered}}, now); signed {
			t.Errorf("with %s changed it is good", name)
		}
	}
	if _, signed, _ := s.Good(u.Path, url.Values{}, now); signed {
		t.Error("one that isn't signed is good")
	}
}
