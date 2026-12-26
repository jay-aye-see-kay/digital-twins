package main

import (
	"bytes"
	"errors"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

func TestRewriteSortsBothMapLoops(t *testing.T) {
	t.Parallel()
	const src = `package oas

import (
	"strconv"
)

var _ = strconv.Itoa

type A map[string]string

type S struct {
	AdditionalProps A
	Values []string
}

func (s A) encode(put func(string, string)) {
	for k, elem := range s { put(k, elem) }
}

func (s *S) encode(put func(string, string)) {
	for k, elem := range s.AdditionalProps {
		put(k, elem)
	}
	for _, elem := range s.Values {
		put("value", elem)
	}
}
`
	out, err := rewrite([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"for _, k := range slices.Sorted(maps.Keys(s)) {\n\t\telem := s[k]\n\t\tput(k, elem)",
		"for _, k := range slices.Sorted(maps.Keys(s.AdditionalProps)) {\n\t\telem := s.AdditionalProps[k]\n\t\tput(k, elem)",
		"for _, elem := range s.Values {\n\t\tput(\"value\", elem)",
	} {
		if !bytes.Contains(out, []byte(want)) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if again, err := rewrite(out); err != nil || !bytes.Equal(again, out) {
		t.Errorf("a second rewrite changed it: %v\n%s", err, again)
	}
}

func TestRewriteImportsIndependently(t *testing.T) {
	t.Parallel()
	const body = `
func encode(s map[string]string, put func(string, string)) {
	for k, elem := range s {
		put(k, elem)
	}
}
`
	for _, tc := range []struct{ name, imports, sorted string }{
		{"no imports", "", "slices.Sorted(maps.Keys(s))"},
		{"only maps", "import (\n\t\"maps\"\n)\n", "slices.Sorted(maps.Keys(s))"},
		{"only slices", "import (\n\t\"slices\"\n)\n", "slices.Sorted(maps.Keys(s))"},
		{"standalone alias", "import keymaps \"maps\"\n", "slices.Sorted(keymaps.Keys(s))"},
		{"both already present", "import keymaps \"maps\"\nimport keyorder `slices`\n", "keyorder.Sorted(keymaps.Keys(s))"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			out, err := rewrite([]byte("package oas\n\n" + tc.imports + body))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(out, []byte(tc.sorted)) {
				t.Errorf("no %q in\n%s", tc.sorted, out)
			}
			file, err := parser.ParseFile(token.NewFileSet(), "", out, parser.ImportsOnly|parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			counts := make(map[string]int)
			for _, spec := range file.Imports {
				counts[strings.Trim(spec.Path.Value, "\"`")]++
			}
			if counts["maps"] != 1 || counts["slices"] != 1 {
				t.Errorf("imports = %v, want maps and slices once each", counts)
			}
		})
	}
}

func TestRewriteRejectsUnexpectedMapLoopsEvenAlongsideSupportedOnes(t *testing.T) {
	t.Parallel()
	const prefix = `package oas

func encode(s struct{ AdditionalProps map[string]string }, put func(string, string)) {
	for k, elem := range s.AdditionalProps {
		put(k, elem)
	}
}
`
	for _, tc := range []struct{ name, loop string }{
		{"additional properties", `func f(s struct{ AdditionalProps map[int]int }) {
	for k := range (s.AdditionalProps) { _ = k }
}`},
		{"map receiver", `func f(s map[string]string) {
	for k, v := range s { _, _ = k, v }
}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for _, src := range []string{"package oas\n" + tc.loop, prefix + tc.loop} {
				if out, err := rewrite([]byte(src)); !errors.Is(err, errUnsorted) || out != nil {
					t.Errorf("rewrite = %q, %v; want errUnsorted and no output", out, err)
				}
			}
		})
	}
}

func TestRewriteIgnoresTextAndSliceLoops(t *testing.T) {
	t.Parallel()
	src := []byte(`package oas

// for k, elem := range s.AdditionalProps {
const example = "range s.AdditionalProps"
func encode(s struct{ Values []string }) {
	for _, elem := range s.Values { _ = elem }
}
`)
	out, err := rewrite(src)
	if err != nil || !bytes.Equal(out, src) {
		t.Errorf("rewrite changed a file with no map loops: %v\n%s", err, out)
	}
}
