package typetable_test

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/typetable"
)

// TestEveryEventTypeHasItsRow: the table has exactly the twin's event types,
// each in its domain's file. A type nobody decided about fails here, naming
// itself and the file its row goes in.
func TestEveryEventTypeHasItsRow(t *testing.T) {
	t.Parallel()
	table, err := typetable.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := table.Check(domains.Payloads()); err != nil {
		t.Error(err)
	}
}
