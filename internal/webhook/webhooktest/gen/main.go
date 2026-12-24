// Command gen writes schemas.json: GitHub's schemas of the webhook payloads in
// events.txt, from the pinned REST description's x-webhooks, with every schema
// they reach and nothing that doesn't constrain a payload (descriptions,
// examples, defaults). `mise run gen` runs it, in internal/webhook/webhooktest.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/genfile"
)

// The version whose payloads the twin renders (docs/webhooks.md, W2).
const spec = "../../../specs/github/api.github.com.2022-11-28.json"

const (
	eventsFile = "events.txt"
	outFile    = "schemas.json"
	refPrefix  = "#/components/schemas/"
)

var (
	errEvents = errors.New(eventsFile)
	errSpec   = errors.New("GitHub's description")
)

type description struct {
	Webhooks map[string]struct {
		Post struct {
			RequestBody struct {
				Content map[string]struct {
					Schema struct {
						Ref string `json:"$ref"`
					} `json:"schema"`
				} `json:"content"`
			} `json:"requestBody"`
		} `json:"post"`
	} `json:"x-webhooks"`
	Components struct {
		Schemas map[string]any `json:"schemas"`
	} `json:"components"`
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	list, err := os.ReadFile(eventsFile)
	if err != nil {
		return fmt.Errorf("read the events: %w", err)
	}
	data, err := os.ReadFile(spec)
	if err != nil {
		return fmt.Errorf("read the description: %w", err)
	}
	var d description
	if err := json.Unmarshal(data, &d); err != nil {
		return fmt.Errorf("decode the description: %w", err)
	}
	out, err := trim(string(list), d)
	if err != nil {
		return err
	}
	if _, err := genfile.Write(outFile, out, 0o600); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	return nil
}

// trim is schemas.json: a line per payload and per schema, sorted, so that two
// branches' additions are easy to read.
func trim(list string, d description) ([]byte, error) {
	bodies, schemas := map[string]any{}, map[string]any{}
	for line := range strings.Lines(list) {
		name := strings.TrimSpace(line)
		if name == "" || strings.HasPrefix(name, "#") {
			continue
		}
		if _, dup := bodies[name]; dup {
			return nil, fmt.Errorf("%w: %q is listed twice", errEvents, name)
		}
		hook, ok := d.Webhooks[strings.NewReplacer("_", "-", " ", "-").Replace(name)]
		if !ok {
			return nil, fmt.Errorf("%w: %w has no webhook %q", errEvents, errSpec, name)
		}
		body, ok := strings.CutPrefix(hook.Post.RequestBody.Content["application/json"].Schema.Ref, refPrefix)
		if !ok {
			return nil, fmt.Errorf("%w: the webhook %q has no named body", errSpec, name)
		}
		bodies[name] = body
		if err := reach(body, d.Components.Schemas, schemas); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	var b bytes.Buffer
	b.WriteString("{\n\"bodies\": {\n")
	if err := writeLines(&b, bodies); err != nil {
		return nil, err
	}
	b.WriteString("},\n\"schemas\": {\n")
	if err := writeLines(&b, schemas); err != nil {
		return nil, err
	}
	b.WriteString("}\n}\n")
	return b.Bytes(), nil
}

func writeLines(b *bytes.Buffer, m map[string]any) error {
	for i, name := range slices.Sorted(maps.Keys(m)) {
		if i > 0 {
			b.WriteString(",\n")
		}
		v, err := json.Marshal(m[name])
		if err != nil {
			return fmt.Errorf("encode %s: %w", name, err)
		}
		fmt.Fprintf(b, "%q: %s", name, v)
	}
	b.WriteByte('\n')
	return nil
}

// reach adds the named schema to out, trimmed, and every one it refers to.
func reach(name string, all, out map[string]any) error {
	if _, done := out[name]; done {
		return nil
	}
	s, ok := all[name]
	if !ok {
		return fmt.Errorf("%w: no schema %q", errSpec, name)
	}
	out[name] = nil // in progress: schemas can be recursive
	trimmed, err := schema(s, func(ref string) error { return reach(ref, all, out) })
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	out[name] = trimmed
	return nil
}

// schema is one schema without what doesn't constrain a payload. It refuses a
// keyword the validator doesn't check, so none is ignored by accident.
func schema(v any, ref func(name string) error) (any, error) {
	m, ok := v.(map[string]any)
	if !ok { // additionalProperties: true
		return v, nil
	}
	out := map[string]any{}
	for _, k := range slices.Sorted(maps.Keys(m)) {
		var err error
		switch k {
		case "description", "example", "examples", "title", "default", "deprecated", "externalDocs":
			continue
		case "type", "nullable", "required", "enum", "format", "minimum", "maximum", "maxItems":
			out[k] = m[k]
		case "$ref":
			name, _ := m[k].(string)
			out[k], err = strings.TrimPrefix(name, refPrefix), ref(strings.TrimPrefix(name, refPrefix))
		case "items", "additionalProperties":
			out[k], err = schema(m[k], ref)
		case "properties":
			props, _ := m[k].(map[string]any)
			trimmed := map[string]any{}
			for _, p := range slices.Sorted(maps.Keys(props)) {
				if trimmed[p], err = schema(props[p], ref); err != nil {
					return nil, err
				}
			}
			out[k] = trimmed
		case "allOf", "anyOf", "oneOf":
			list, _ := m[k].([]any)
			trimmed := make([]any, len(list))
			for i, s := range list {
				if trimmed[i], err = schema(s, ref); err != nil {
					return nil, err
				}
			}
			out[k] = trimmed
		default:
			return nil, fmt.Errorf("%w: a keyword the validator doesn't know: %s", errSpec, k)
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
