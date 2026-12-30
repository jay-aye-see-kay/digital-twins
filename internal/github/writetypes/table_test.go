package writetypes_test

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/writetypes"
)

// TestEveryWriteTypeHasItsRow: the table has exactly the twin's write types,
// each in its domain's file. A type nobody decided about fails here, naming
// itself and the file its row goes in.
func TestEveryWriteTypeHasItsRow(t *testing.T) {
	t.Parallel()
	table, err := writetypes.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := table.Check(domains.Payloads()); err != nil {
		t.Error(err)
	}
}
