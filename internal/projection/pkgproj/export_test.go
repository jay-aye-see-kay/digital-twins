package pkgproj

import (
	"maps"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// HandledTypes are those with a feature's handler, sorted.
func HandledTypes() []eventlog.Type {
	return slices.Sorted(maps.Keys(wiring(blob.InlineOnly{}).Handlers))
}
