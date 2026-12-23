package main

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

var (
	ErrBadOverlayLine = errors.New("overlay.txt line is not `set property [after=name] {schema}`, `set property dropped-in=version` or `set property nullable`")
	ErrOverlayExists  = errors.New("overlay property is already in GitHub's schema")
	ErrOverlayGone    = errors.New("overlay drops a property GitHub's schema doesn't have")
	ErrOverlayNull    = errors.New("overlay property is already nullable in GitHub's schema")
)

// addition is one property overlay.txt adds to a schema of GitHub's
// description: one that GitHub sends but its pinned description doesn't
// have (captured).
type addition struct {
	set      string // a fields.txt set: a component, or a dotted path to an inline object
	property string
	after    string // the property it follows, or "" for the end
	schema   string // its JSON schema
	// droppedIn is a version whose description still has the property
	// though GitHub doesn't send it there (captured): the overlay takes it
	// out of that version's description instead of adding anything, so the
	// trim makes it optional, as for a property a later version removes.
	droppedIn string
	// nullable is a property GitHub's description has, that GitHub sends null
	// too, though the description doesn't say so.
	nullable bool
}

// readOverlay reads overlay.txt: one `set property [after=name] {schema}`
// per line; blank lines and # comments are ignored. A # inside the schema is
// the schema's (a $ref's "#/components/..."), not a comment.
func readOverlay(path string) ([]addition, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: the path is a generator flag, not user input
	if err != nil {
		return nil, fmt.Errorf("read: %w", err)
	}
	var out []addition
	for n, line := range strings.Split(string(data), "\n") {
		head, schema, ok := strings.Cut(line, "{")
		head, _, comment := strings.Cut(head, "#")
		if comment {
			ok, schema = false, ""
		}
		if strings.TrimSpace(head) == "" {
			continue
		}
		words := strings.Fields(head)
		if !ok && len(words) == 3 && words[2] == "nullable" {
			out = append(out, addition{set: words[0], property: words[1], nullable: true})
			continue
		}
		if !ok && len(words) == 3 {
			v, dropped := strings.CutPrefix(words[2], "dropped-in=")
			if !dropped || !slices.Contains(versions(), v) {
				return nil, fmt.Errorf("%w: line %d", ErrBadOverlayLine, n+1)
			}
			out = append(out, addition{set: words[0], property: words[1], droppedIn: v})
			continue
		}
		if !ok || len(words) < 2 || len(words) > 3 {
			return nil, fmt.Errorf("%w: line %d", ErrBadOverlayLine, n+1)
		}
		a := addition{set: words[0], property: words[1], schema: "{" + schema}
		if len(words) == 3 {
			if a.after, ok = strings.CutPrefix(words[2], "after="); !ok {
				return nil, fmt.Errorf("%w: line %d", ErrBadOverlayLine, n+1)
			}
		}
		out = append(out, a)
	}
	return out, nil
}

// applyOverlay adds each property to every version's description, before
// anything else reads them, so fields.txt can list it and the omitted table
// and the trim treat it as GitHub's own. It fails if GitHub's description
// already has the property (the overlay entry is then stale) or if after
// names no property.
func applyOverlay(docs []*object, adds []addition) error {
	for i, doc := range docs {
		for _, a := range adds {
			if a.droppedIn != "" && a.droppedIn != versions()[i] {
				continue
			}
			if err := applyAddition(doc, a); err != nil {
				return err
			}
		}
	}
	return nil
}

// applyAddition applies one overlay entry to one version's description:
// adds the property, makes it nullable, or deletes it where it was dropped in
// that version.
func applyAddition(doc *object, a addition) error {
	schema, err := resolveSet(doc, a.set)
	if err != nil {
		return fmt.Errorf("overlay %s: %w", a.set, err)
	}
	props, err := schema.child("properties")
	if err != nil {
		return fmt.Errorf("overlay %s: %w", a.set, err)
	}
	if a.nullable {
		return makeNullable(props, a)
	}
	if a.droppedIn != "" {
		if _, ok := props.get(a.property); !ok {
			return fmt.Errorf("%w: %s.%s in %s", ErrOverlayGone, a.set, a.property, a.droppedIn)
		}
		props.del(a.property)
		return nil
	}
	if _, ok := props.get(a.property); ok {
		return fmt.Errorf("%w: %s.%s", ErrOverlayExists, a.set, a.property)
	}
	v, err := decodeObject(strings.NewReader(a.schema))
	if err != nil {
		return fmt.Errorf("overlay %s.%s: %w", a.set, a.property, err)
	}
	at := len(props.keys)
	if a.after != "" {
		i := slices.Index(props.keys, a.after)
		if i < 0 {
			return fmt.Errorf("overlay %s after=%s: %w", a.set, a.after, ErrUnknownField)
		}
		at = i + 1
	}
	props.vals[a.property] = v
	props.keys = slices.Insert(props.keys, at, a.property)
	return nil
}

// makeNullable lets one property of a schema be null. It fails if GitHub's
// description already does (the overlay entry is then stale).
func makeNullable(props *object, a addition) error {
	p, err := props.child(a.property)
	if err != nil {
		return fmt.Errorf("overlay %s.%s: %w", a.set, a.property, err)
	}
	if _, ok := p.get("nullable"); ok {
		return fmt.Errorf("%w: %s.%s", ErrOverlayNull, a.set, a.property)
	}
	p.vals["nullable"] = true
	p.keys = append(p.keys, "nullable")
	return nil
}
