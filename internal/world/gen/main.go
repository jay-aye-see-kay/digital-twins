// Command gen writes the base world's seed file and each boundary story's
// from the stories that tell them: `go run ./gen .` writes base.jsonl and
// stories/<name>.jsonl into the directory given. go generate runs it in the
// package above, and so does `mise run gen`. A story's file is its own events
// under a header that extends base.jsonl (world.StoryFile), so a change to
// the base world rewrites base.jsonl alone. `go run ./internal/world/gen
// -full <directory>` writes each story whole, the base world's events and
// then its own, for a tool that reads one file and can't join two: don't
// write that into internal/world, whose files are the deltas. A seed file is written only when
// its content changes (internal/genfile), so Go's cached results of the tests
// that read it survive a regeneration with nothing changed.
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jay-aye-see-kay/digital-twins/internal/genfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// ErrUsage means the command was run with the wrong arguments.
var ErrUsage = errors.New("usage: gen [-full] <directory>")

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	full := len(args) > 0 && args[0] == "-full"
	if full {
		args = args[1:]
	}
	if len(args) != 1 {
		return ErrUsage
	}
	dir := args[0]
	base, err := world.Base().JSONL()
	if err != nil {
		return fmt.Errorf("tell the base world: %w", err)
	}
	if err := write(filepath.Join(dir, "base.jsonl"), base); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, "stories"), 0o750); err != nil { //nolint:gosec // G703: the directory is the argument go generate gives it
		return fmt.Errorf("make the stories directory: %w", err)
	}
	for _, s := range world.Stories() {
		seed, err := storySeed(s.Name, full)
		if err != nil {
			return err
		}
		if err := write(filepath.Join(dir, "stories", s.Name+".jsonl"), seed); err != nil {
			return err
		}
	}
	return nil
}

// storySeed is a story's file: its own events under a header that extends
// the base world's, or, in full, the base world and the story as one seed.
func storySeed(name string, full bool) ([]byte, error) {
	if !full {
		seed, err := world.StoryFile(name)
		if err != nil {
			return nil, fmt.Errorf("tell %s: %w", name, err)
		}
		return seed, nil
	}
	w, err := world.Tell(name)
	if err != nil {
		return nil, fmt.Errorf("tell %s: %w", name, err)
	}
	seed, err := w.JSONL()
	if err != nil {
		return nil, fmt.Errorf("tell %s: %w", name, err)
	}
	return seed, nil
}

// write writes a seed file.
func write(path string, seed []byte) error {
	if _, err := genfile.Write(path, seed, 0o600); err != nil {
		return err //nolint:wrapcheck // genfile names the file
	}
	return nil
}
