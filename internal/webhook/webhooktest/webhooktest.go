// Package webhooktest checks webhook payloads against GitHub's schemas, in
// tests. Every twin a test gives a payload renderer gets it through Checked, so
// every payload any test renders is checked; a test in internal/github/rest
// looks for one that isn't.
//
//   - events.txt lists the payloads the twin makes. `mise run gen` writes their
//     schemas, from GitHub's pinned description, to schemas.json.
//   - omitted.txt is the one list of the fields the twin leaves out, required or
//     optional, each with its reason.
//   - corrected.txt is the list of what the schemas have wrong, by REST's
//     recordings of the same objects.
package webhooktest

import (
	"bytes"
	"context"
	_ "embed" // the schemas and the lists of omitted and corrected fields
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

//go:embed schemas.json
var schemasJSON []byte

//go:embed omitted.txt
var omittedTxt string

//go:embed corrected.txt
var correctedTxt string

// committed reads the committed schemas and lists once a test binary: a
// Validator isn't changed once made, so every test checks with the same one.
var committed = sync.OnceValues(func() (*Validator, error) { //nolint:gochecknoglobals // read once, never changed
	return newValidator(schemasJSON, omittedTxt, correctedTxt)
})

// Load is the validator of the committed schemas and omissions.
func Load(tb testing.TB) *Validator {
	tb.Helper()
	v, err := committed()
	if err != nil {
		tb.Fatalf("webhook schemas: %v", err)
	}
	return v
}

// Checked is r with every payload it renders checked against its schema. A
// problem fails the test, naming the payload and the field.
func Checked(tb testing.TB, r webhook.Renderer) webhook.Renderer {
	tb.Helper()
	return checked{tb: tb, inner: r, validator: Load(tb)}
}

type checked struct {
	tb        testing.TB
	inner     webhook.Renderer
	validator *Validator
}

// Render implements webhook.Renderer.
func (c checked) Render(ctx context.Context, w webhook.World, p webhook.Payload) (json.RawMessage, string, error) {
	body, withheld, err := c.inner.Render(ctx, w, p)
	if err != nil || withheld != "" {
		return body, withheld, err //nolint:wrapcheck // the renderer's own error, as without the check
	}
	name := strings.TrimSpace(p.Event + " " + p.Action)
	for _, problem := range c.validator.Payload(name, body) {
		c.tb.Errorf("the webhook payload %q breaks GitHub's schema: %s", name, problem)
	}
	// omitted.txt can't say for whom: only a repository's own webhook has none.
	var envelope struct {
		Installation json.RawMessage `json:"installation"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil || (envelope.Installation != nil) != (p.Installation != nil) {
		c.tb.Errorf("the webhook payload %q has the installation %s (%v), sent through one: %v", name, envelope.Installation, err, p.Installation != nil)
	}
	return body, "", nil
}

// FromDescription is the validator of a whole REST description, for a body the
// REST encoder doesn't check (docs/rest-codegen.md#bodies-written-past-the-encoder).
// omitted is as omitted.txt, for that body's schemas.
func FromDescription(tb testing.TB, description []byte, omitted string) *Validator {
	tb.Helper()
	var doc struct {
		Components struct {
			Schemas map[string]*node `json:"schemas"`
		} `json:"components"`
	}
	const ref = `"#/components/schemas/`
	if err := json.Unmarshal(bytes.ReplaceAll(description, []byte(ref), []byte(`"`)), &doc); err != nil {
		tb.Fatalf("the description's schemas: %v", err)
	}
	// Through newValidator's own form, which has only the keywords it checks.
	schemas, err := json.Marshal(map[string]any{"schemas": doc.Components.Schemas})
	if err != nil {
		tb.Fatalf("the description's schemas: %v", err)
	}
	v, err := newValidator(schemas, omitted, "")
	if err != nil {
		tb.Fatalf("the description's schemas: %v", err)
	}
	return v
}
