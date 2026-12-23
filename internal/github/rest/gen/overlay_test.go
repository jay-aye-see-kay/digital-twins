package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestOverlayDropsInOneVersion: `set property dropped-in=version` takes the
// property out of that version's description only, and fails once it is
// gone from it (card 071).
func TestOverlayDropsInOneVersion(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "overlay.txt")
	if err := os.WriteFile(path, []byte("# x\nthing has_downloads dropped-in=2026-03-10\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	adds, err := readOverlay(path)
	if err != nil {
		t.Fatal(err)
	}
	doc := func() *object {
		t.Helper()
		o, err := decodeObject(strings.NewReader(`{"components": {"schemas": {"thing": {"properties": {"id": {"type": "integer"}, "has_downloads": {"type": "boolean"}}}}}}`))
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	docs := []*object{doc(), doc()}
	if err := applyOverlay(docs, adds); err != nil {
		t.Fatal(err)
	}
	has := func(d *object) bool {
		s, err := resolveSet(d, "thing")
		if err != nil {
			t.Fatal(err)
		}
		props, err := s.child("properties")
		if err != nil {
			t.Fatal(err)
		}
		_, ok := props.get("has_downloads")
		return ok
	}
	if !has(docs[0]) || has(docs[1]) {
		t.Errorf("2022-11-28 keeps it, 2026-03-10 drops it: %v %v", has(docs[0]), has(docs[1]))
	}
	if err := applyOverlay(docs[1:], adds); err != nil {
		t.Errorf("only the named version is read: %v", err)
	}
	if err := applyOverlay([]*object{docs[0], docs[1]}, adds); !errors.Is(err, ErrOverlayGone) {
		t.Errorf("dropped twice: %v, want ErrOverlayGone", err)
	}
	if err := os.WriteFile(path, []byte("thing has_downloads dropped-in=1999-01-01\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readOverlay(path); !errors.Is(err, ErrBadOverlayLine) {
		t.Errorf("an unknown version: %v", err)
	}
}

// TestOverlayRefKeepsItsHash: a # inside a line's schema (a $ref) is the
// schema's, and a # before it starts a comment.
func TestOverlayRefKeepsItsHash(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "overlay.txt")
	body := "# a comment {\"not\": \"a schema\"}\n  # indented\nthing parent after=id {\"$ref\": \"#/components/schemas/other\"}\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	adds, err := readOverlay(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(adds) != 1 || adds[0].set != "thing" || adds[0].property != "parent" || adds[0].after != "id" ||
		!strings.Contains(adds[0].schema, `"#/components/schemas/other"`) {
		t.Errorf("read %+v", adds)
	}
}

// TestOverlayMakesNullable: `set property nullable` lets a property GitHub's
// description has be null, and fails once the description does.
func TestOverlayMakesNullable(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "overlay.txt")
	if err := os.WriteFile(path, []byte("thing title nullable\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	adds, err := readOverlay(path)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := decodeObject(strings.NewReader(`{"components": {"schemas": {"thing": {"properties": {"title": {"type": "string"}}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := applyOverlay([]*object{doc}, adds); err != nil {
		t.Fatal(err)
	}
	thing, err := resolveSet(doc, "thing.title")
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := thing.get("nullable"); v != true {
		t.Errorf("thing.title's nullable = %v", v)
	}
	if err := applyOverlay([]*object{doc}, adds); !errors.Is(err, ErrOverlayNull) {
		t.Errorf("made nullable twice: %v, want ErrOverlayNull", err)
	}
}
