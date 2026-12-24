package webhooktest

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// reported is a test that keeps what it is failed with.
type reported struct {
	testing.TB

	errors []string
}

func (r *reported) Errorf(format string, args ...any) {
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}

// thingAt renders the test schemas' payload with its URL at an origin.
type thingAt struct{ origin, count string }

func (r thingAt) Render(context.Context, webhook.World, webhook.Payload) (json.RawMessage, string, error) {
	return json.RawMessage(`{"action":"made","tags":["old"],"count":` + r.count + `,"at":null,"thing":{"url":"` + r.origin + `/things/1"},"owner":null,"when":1,` +
		`"both":{"a":"x","b":"y","in":{"c":"x","d":"y"}},"things":[],"deep":{"id":1,"undescribed":true,"by":{"id":null}},"free":{},"may":{"write":"w","in":{"it":"i"}}}`), "", nil
}

// TestASoundPayloadIsCheckedOnce: a payload with nothing wrong isn't checked
// again where the same one is rendered, at any port of its origin's host, and
// is wherever it is another: at another host, with another value, sent through
// an installation, or by a renderer whose origin Checked wasn't told. One with
// something wrong fails every test that renders it.
func TestASoundPayloadIsCheckedOnce(t *testing.T) {
	t.Parallel()
	v, err := newValidator([]byte(testSchemas), testOmitted, testCorrected)
	if err != nil {
		t.Fatal(err)
	}
	// A validator that knows no payload: it fails whatever it is asked.
	none, err := newValidator([]byte(`{"bodies": {}, "schemas": {}}`), "", "")
	if err != nil {
		t.Fatal(err)
	}
	made := webhook.Payload{Event: "thing", Action: "made"}
	render := func(v *Validator, r thingAt, p webhook.Payload, told bool) []string {
		t.Helper()
		tb := &reported{TB: t}
		c := checked{tb: tb, inner: r, validator: v}
		if told {
			At(r.origin + "/")(&c)
		}
		if _, _, err := c.Render(t.Context(), webhook.World{}, p); err != nil {
			t.Fatal(err)
		}
		return tb.errors
	}
	const here, there = "http://127.0.0.1:49152", "http://127.0.0.1:50001"
	if got := render(v, thingAt{here, "1"}, made, true); len(got) != 0 {
		t.Fatalf("a sound payload: %q", got)
	}
	if got := render(none, thingAt{here, "1"}, made, true); len(got) != 0 {
		t.Errorf("the same payload was checked again: %q", got)
	}
	if got := render(none, thingAt{there, "1"}, made, true); len(got) != 0 {
		t.Errorf("the same payload at another port was checked again: %q", got)
	}
	for what, got := range map[string][]string{
		"at another host":                      render(none, thingAt{"http://127.0.0.2:49152", "1"}, made, true),
		"with another value":                   render(none, thingAt{here, "2"}, made, true),
		"under another name":                   render(none, thingAt{here, "1"}, webhook.Payload{Event: "thing", Action: "lost"}, true),
		"at another port, the origin not told": render(none, thingAt{there, "1"}, made, false),
	} {
		if len(got) != 1 || !strings.Contains(got[0], "events.txt") {
			t.Errorf("the payload %s wasn't checked: %q", what, got)
		}
	}
	// Sent through an installation it is another payload, and this one is wrong:
	// it has no installation. It is as wrong the second time.
	through := webhook.Payload{Event: "thing", Action: "made", Installation: &orgproj.Installation{}}
	for range 2 {
		if got := render(v, thingAt{here, "1"}, through, true); len(got) != 1 || !strings.Contains(got[0], "has the installation") {
			t.Errorf("a payload without its installation: %q", got)
		}
	}
	for range 2 {
		if got := render(v, thingAt{here, "11"}, made, true); len(got) != 1 || !strings.Contains(got[0], "count: is 11, out of the range") {
			t.Errorf("a payload that breaks its schema: %q", got)
		}
	}
}
