package projection

import (
	"context"
	"database/sql"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Tableless is a module for event types that change no table, as an event type must
// have a module: what they say is kept by the log's domains, or by an observer
// beside the projection.
func Tableless(name string, types ...eventlog.Type) Module { return tableless{name, types} }

type tableless struct {
	name  string
	types []eventlog.Type
}

func (m tableless) Name() string                                       { return m.name }
func (m tableless) Types() []eventlog.Type                             { return m.types }
func (tableless) Schema() []string                                     { return nil }
func (tableless) Apply(context.Context, *sql.Tx, eventlog.Event) error { return nil }
func (tableless) Systems() []System                                    { return nil }
