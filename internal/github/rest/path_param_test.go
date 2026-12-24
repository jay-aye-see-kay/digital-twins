package rest

import (
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestMalformedPathParameter: a number in the path that isn't one, or is too
// large for 64 bits, names nothing, so it is the operation's 404 (captured:
// media-types 041, GET /pulls/abc under a diff Accept; observed for a
// number past 64 bits), never the generated server's decoding error.
func TestMalformedPathParameter(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	for _, path := range []string{
		"/repos/acme/api/pulls/abc",
		"/repos/acme/api/pulls/99999999999999999999",
		"/repos/acme/api/pulls/abc/files",
		"/repos/acme/api/pulls/comments/abc",
		"/repos/acme/api/pulls/7/reviews/abc",
	} {
		r := f.get(world.Alice, path)
		wantStatus(t, r, http.StatusNotFound, "Not Found")
		if got := str(t, r.object(t), "documentation_url"); got == "" || got == restDocs {
			t.Errorf("%s: documentation_url %q, want the operation's", path, got)
		}
	}
}
