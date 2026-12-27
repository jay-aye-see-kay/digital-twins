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
	dir := t.TempDir()
	doc := filepath.Join(dir, "doc.md")
	const text = "# D\n\n    not this\n\n## A twin\n\nText.\n\n    cat > w.jsonl <<'END'\n    {}\n    END\n\n    docker run x\n    go run ./cmd/a-twin -seed-file w.jsonl\n\n### More\n\n    curl a\n    go run ./cmd/a-twin -seed-file cmd/x.jsonl -clock step\n    curl b\n\n## Another\n\n    curl c\n"
	for name, content := range map[string]string{doc: text, filepath.Join(dir, "w.jsonl"): "{}\n"} {
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	steps := doccmds.Read(t, doc, "## A twin", "a-twin", "docker ")
	want := []doccmds.Step{
		{Before: "cat > w.jsonl <<'END'\n{}\nEND\n", Args: []string{"-seed-file", "w.jsonl"}, Script: "curl a\n"},
		{Args: []string{"-seed-file", "cmd/x.jsonl", "-clock", "step"}, Script: "curl b\n"},
	}
	if !reflect.DeepEqual(steps, want) {
		t.Errorf("read %+v\nwant %+v", steps, want)
	}
	if got := steps[0].In(dir, "root"); got[1] != filepath.Join(dir, "w.jsonl") {
		t.Errorf("a seed that a script made is %s", got[1])
	}
	if got := steps[1].In(dir, "root"); got[1] != filepath.Join("root", "cmd", "x.jsonl") || steps[1].Args[1] != "cmd/x.jsonl" {
		t.Errorf("the repository's is %s", got[1])
	}
}
