package webhook

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/typetable"
)

// silent are the event types that cause none of the webhook events the twin
// serves, each with why: the rows of the event type table that say so
// (internal/eventlog/typetable, where a new type's row goes). One whose reason
// names another webhook event moves to that event's family when the twin
// serves it.
func silent() (map[eventlog.Type]string, error) {
	t, err := typetable.Load()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrCatalogue, err)
	}
	return t.Silent(), nil
}

// catalogueOf is the catalogue of the twin's families and silent types, for a
// log of these event types.
func catalogueOf(types []eventlog.Type) (*catalogue, error) {
	quiet, err := silent()
	if err != nil {
		return nil, err
	}
	return newCatalogue(families(), quiet, types)
}
