package webhook

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/writetypes"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// silent are the write types that cause none of the webhook events the twin
// serves, each with why: the rows of the write type table that say so
// (internal/github/writetypes, where a new type's row goes). One whose reason
// names another webhook event moves to that event's family when the twin
// serves it.
func silent() (map[write.Type]string, error) {
	t, err := writetypes.Load()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrCatalogue, err)
	}
	return t.Silent(), nil
}

// catalogueOf is the catalogue of the twin's families and silent types, for a
// twin with these write types.
func catalogueOf(types []write.Type) (*catalogue, error) {
	quiet, err := silent()
	if err != nil {
		return nil, err
	}
	return newCatalogue(families(), quiet, types)
}
