// Package hookproj is the projection module of hookdomain's events. It keeps
// nothing: what an App answered is no part of GitHub's state, and the webhook
// outbox (internal/webhook), which watches the log beside the projection, holds
// it with the delivery. The module says so, as an event type must have one.
package hookproj

import (
	"context"
	"database/sql"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Module is the projection module of webhook deliveries' attempts.
type Module struct{}

var _ projection.Module = Module{}

// New returns the module.
func New() Module { return Module{} }

// Name implements projection.Module.
func (Module) Name() string { return "hooks" }

// Types implements projection.Module.
func (Module) Types() []eventlog.Type { return []eventlog.Type{hookdomain.TypeDeliveryAttempted} }

// Schema implements projection.Module: none.
func (Module) Schema() []string { return nil }

// Apply implements projection.Module: it changes nothing.
func (Module) Apply(context.Context, *sql.Tx, eventlog.Event) error { return nil }

// Systems implements projection.Module: none.
func (Module) Systems() []projection.System { return nil }
