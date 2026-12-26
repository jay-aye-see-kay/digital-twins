package main

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/spec"
	"github.com/jay-aye-see-kay/digital-twins/internal/restdesc"
)

const specs = "../../../../specs/npm"

// The committed table is what the descriptions make.
func TestTableIsUpToDate(t *testing.T) {
	t.Parallel()
	api, err := spec.Load(specs)
	if err != nil {
		t.Fatal(err)
	}
	got, err := routeTable(api)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("../routes_gen.go")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Error("routes_gen.go is out of date: run `mise run gen`")
	}
}

// An endpoint with no source makes no table.
func TestAnEndpointNeedsASource(t *testing.T) {
	t.Parallel()
	npm, err := restdesc.Load(specs + "/npm.json")
	if err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(specs + "/ours.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ours, err := restdesc.Parse([]byte(strings.Replace(string(text), "      x-from: D17\n", "", 1)))
	if err != nil {
		t.Fatal(err)
	}
	api, err := spec.Join(npm, ours)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := routeTable(api); !errors.Is(err, errNoSource) {
		t.Errorf("getKeys with no source: %v", err)
	}
}
