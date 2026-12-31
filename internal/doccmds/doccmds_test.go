package doccmds_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/doccmds"
)

func TestRead(t *testing.T) {
	t.Parallel()
	doc := filepath.Join(t.TempDir(), "doc.md")
	const text = "# D\n\n    not this\n\n## A twin\n\nText.\n\n    docker run x\n    go run ./cmd/a-twin\n\n### More\n\n    curl a\n    go run ./cmd/a-twin --example-world --clock-step 0\n    curl b\n\n## Another\n\n    curl c\n"
	if err := os.WriteFile(doc, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	steps := doccmds.Read(t, doc, "## A twin", "a-twin", "docker ")
	want := []doccmds.Step{{Args: []string{}, Script: "curl a\n"}, {Args: []string{"--example-world", "--clock-step", "0"}, Script: "curl b\n"}}
	if !reflect.DeepEqual(steps, want) {
		t.Errorf("read %+v\nwant %+v", steps, want)
	}
}
