// Command gen writes the example world's seed to the file it is given: `mise run gen`
// runs it by the go:generate line of the package above.
package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/genfile"
)

// ErrUsage means the command was run with the wrong arguments.
var ErrUsage = errors.New("usage: gen <file>")

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 1 {
		return ErrUsage
	}
	seed, err := world.Base().JSONL()
	if err != nil {
		return fmt.Errorf("tell the example world: %w", err)
	}
	if _, err := genfile.Write(args[0], seed, 0o600); err != nil {
		return err //nolint:wrapcheck // genfile names the file
	}
	return nil
}
