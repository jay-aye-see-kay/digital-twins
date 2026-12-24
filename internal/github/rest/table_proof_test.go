package rest

import (
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/typetable"
)

// TestTableIsTheSafeLists: the table's types are exactly the hand-kept lists',
// each once, before the lists are taken away.
func TestTableIsTheSafeLists(t *testing.T) {
	t.Parallel()
	var got []string
	for _, typ := range typetable.Must().ConstantsSafe() {
		got = append(got, string(typ))
	}
	for name, list := range map[string][]string{"account": accountSafe(), "repository": repoSafe()} {
		if want := slices.Sorted(slices.Values(list)); !slices.Equal(got, want) {
			t.Errorf("the table's types differ from the %s list:\n got %v\nwant %v", name, got, want)
		}
	}
}
