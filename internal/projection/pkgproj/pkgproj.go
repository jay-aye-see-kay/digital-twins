// Package pkgproj is the package domain's part of the SQLite projection
// (docs/packages.md): the packages, versions and tags that pkgdomain's events
// make, and the reads REST and the registries build on (read.go).
//
// An image's labels and what its manifest names are read from the blobs an event
// names, in its tick. That is still a function of the log, as a digest fixes the
// bytes.
package pkgproj

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// ErrPayload means an event's payload isn't the type registered for its event
// type, which the log prevents.
var ErrPayload = errors.New("unexpected payload type")

// New returns the module, which reads manifests and configs from blobs, and takes every
// write: its checks come back in tasks/ready/404-packages-and-harness.md.
func New(blobs blob.Source) projection.Module {
	w := wiring(blobs)
	return projection.Module{
		Name:     "packages",
		Payloads: new(pkgdomain.Domain).Payloads(),
		Schema:   w.Tables,
		Apply:    w.Apply,
		Systems:  systems(w),
	}
}

// wiring is the features put together. It panics on features that don't fit together
// (projection.Wire), a mistake in this package that no input makes.
func wiring(blobs blob.Source) projection.Wiring[rule] {
	w, err := projection.Wire([]projection.Feature[rule]{containerFeature(blobs), npmFeature(), linkFeature(), accessFeature(), deleteFeature()})
	if err != nil {
		panic(fmt.Errorf("pkgproj: %w", err))
	}
	return w
}

// systems are package_roles, which reads the
// organisation module's permissions, so that one is listed first
// (projection.New); and updated_at, by the features' bump rules.
func systems(w projection.Wiring[rule]) []projection.System {
	// A role may follow from this module's writes and the organisation module's.
	from := map[eventlog.Type]bool{}
	for typ := range w.Handlers {
		from[typ] = true
	}
	for _, p := range new(orgdomain.Domain).Payloads() {
		from[p.EventType()] = true
	}
	roles := func(tx projection.Tx, ev eventlog.Event) error {
		if !from[ev.Type()] {
			return nil
		}
		return runRoles(tx.Context(), tx, ev)
	}
	return []projection.System{{Name: "package_roles", Run: roles}, {Name: "updated_at", Run: func(tx projection.Tx, ev eventlog.Event) error {
		r, ok := w.Bumps[ev.Type()]
		if !ok || r.bump == nil {
			return nil // another module's event, or one that bumps nothing
		}
		return r.bump(tx.Context(), tx, ev)
	}}}
}

// rule is a bump rule and what it does, nil for one that bumps nothing.
type rule struct {
	projection.BumpRule

	bump projection.Handler
}

// handle adapts a typed apply function to a handler.
func handle[P eventlog.Payload](f func(ctx context.Context, tx projection.Tx, ev eventlog.Event, p P) error) projection.Handler {
	return func(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
		p, ok := ev.Payload.(P)
		if !ok {
			return fmt.Errorf("%w: %T for %s", ErrPayload, ev.Payload, ev.Type())
		}
		return f(ctx, tx, ev, p)
	}
}

// exec runs a statement and returns how many rows it changed.
func exec(ctx context.Context, tx projection.Tx, query string, args ...any) (int64, error) {
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	return n, nil
}

// packageIDOf finds a package that isn't deleted by packageArgs.
const packageIDOf = `(SELECT p.id FROM packages p JOIN actors o ON o.id = p.owner_id
	WHERE o.login_key = ? AND p.type = ? AND p.name = ? AND p.deleted_at IS NULL)`

func packageArgs(n pkgdomain.Name) []any {
	return []any{orgdomain.Fold(n.Owner), string(n.Kind), n.Name}
}

func ts(ev eventlog.Event) string { return projection.FormatTime(ev.At) }

// parseName is pkgdomain.ParseName for a name the domain has checked.
func parseName(kind pkgdomain.Kind, s string) (pkgdomain.Name, error) {
	n, err := pkgdomain.ParseName(kind, s)
	if err != nil {
		return n, fmt.Errorf("package projection: %w", err)
	}
	return n, nil
}
