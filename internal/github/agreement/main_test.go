package agreement

import (
	"errors"
	"flag"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/optable"
)

// This package's own tests are the checks of the whole suite: coverage over
// every entity, which shard compares each entity, read traces, the
// memo, each change step's own checks, and the tests that compare no entity.
// The entities are compared by the shards' packages (shards.go).
func TestMain(m *testing.M) { Main(m, "", everyWriteSent) }

// errWriteUnsent means a write operation the twin implements was sent by no
// test of this package.
var errWriteUnsent = errors.New("agreement: no writes test sends")

// everyWriteSent is the check that exempts writes from the coverage lists
// (coverage_test.go): every write the twin implements (the operations table's
// rows with events) was sent by some test of this package, a writes test
// (writes_<domain>_test.go) that reads what it did back through both APIs.
// Only a whole run can tell, so with -run, -skip or -list it says nothing.
func everyWriteSent() error {
	for _, name := range []string{"test.run", "test.skip", "test.list"} {
		if f := flag.Lookup(name); f != nil && f.Value.String() != "" {
			return nil
		}
	}
	sent := SentWrites()
	var missing []string
	for op := range optable.Must().Effects() {
		if !slices.Contains(sent, op) {
			missing = append(missing, op)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	slices.Sort(missing)
	return fmt.Errorf("%w %s: send each from a writes test and read back what it did (docs/api-agreement.md)", errWriteUnsent, strings.Join(missing, ", "))
}
