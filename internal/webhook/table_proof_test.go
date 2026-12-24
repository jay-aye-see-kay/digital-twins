package webhook

import (
	"maps"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/typetable"
)

// TestTableIsTheSilentList: the table's silent types and reasons are exactly
// the hand-kept list's, before the list is taken away.
func TestTableIsTheSilentList(t *testing.T) {
	t.Parallel()
	if got, want := typetable.Must().Silent(), silent(); !maps.Equal(got, want) {
		t.Errorf("the table's silent types differ from silent():\n got %v\nwant %v", got, want)
	}
}
