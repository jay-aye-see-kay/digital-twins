package webhook

import (
	"crypto/sha256"
	"maps"
	"net/url"
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// TestSignIsGitHubs is the example on GitHub's page "Validating webhook
// deliveries" (docs/webhooks.md, [S8]).
func TestSignIsGitHubs(t *testing.T) {
	t.Parallel()
	const want = "757107ea0eb2509fc211221cce984b8a37570b6d7586c22c46f4379c8b043e17"
	if got := sign(sha256.New, "It's a Secret to Everybody", []byte("Hello, World!")); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// TestFormRequest: a form hook's body is the payload in a form field, and that
// is what is signed. Without a secret nothing is.
func TestFormRequest(t *testing.T) {
	t.Parallel()
	secret, payload := "s", []byte(`{"a":"b & c=d"}`)
	app := orgproj.HookedApp{AppID: 7, Hook: orgproj.AppWebhook{ID: 7001, ContentType: orgdomain.HookForm, Secret: &secret}}
	header := func(hs []Header) map[string]string {
		out := map[string]string{}
		for _, h := range hs {
			out[h.Name] = h.Value
		}
		return out
	}
	hs, body := request(app, "ping", "guid", payload)
	form, err := url.ParseQuery(string(body))
	if err != nil || form.Get("payload") != string(payload) || len(form) != 1 {
		t.Errorf("body %s: %v %v", body, form, err)
	}
	got := header(hs)
	if got["Content-Type"] != "application/x-www-form-urlencoded" || got["X-Hub-Signature-256"] != "sha256="+sign(sha256.New, secret, body) {
		t.Errorf("headers %v", got)
	}
	app.Hook.Secret, app.Hook.ContentType = nil, orgdomain.HookJSON
	hs, body = request(app, "ping", "guid", payload)
	if names := slices.Sorted(maps.Keys(header(hs))); string(body) != string(payload) || slices.Contains(names, "X-Hub-Signature") || slices.Contains(names, "X-Hub-Signature-256") {
		t.Errorf("unsigned: %v %s", names, body)
	}
}
