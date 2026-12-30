package projection

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// ErrWiring means a module's features don't fit together: a mistake in the
// module's code, not in an event.
var ErrWiring = errors.New("projection features")

// Write is what one type of write comes to: why the state doesn't take one, and what one
// does. Checked and Unchecked make it.
type Write struct {
	// Check is Module.Check for the type, nil for one that is taken whatever it says.
	Check func(db DB, ev eventlog.Event) error
	// Apply is Module.Apply for the type.
	Apply func(tx Tx, ev eventlog.Event) error
}

// Checked is a type of write by its content, P: the rule that takes it or refuses it, beside
// the change that it makes.
func Checked[P eventlog.Payload](check func(db DB, ev eventlog.Event, p P) error, change func(ctx context.Context, tx Tx, ev eventlog.Event, p P) error) Write {
	w := Unchecked(change)
	w.Check = func(db DB, ev eventlog.Event) error {
		p, err := contentOf[P](ev)
		if err != nil {
			return err
		}
		return check(db, ev, p)
	}
	return w
}

// Unchecked is one whose check isn't on the one state yet, so that anything is taken. It goes
// with the last of them (tasks/ready/408-delete-the-log.md).
func Unchecked[P eventlog.Payload](change func(ctx context.Context, tx Tx, ev eventlog.Event, p P) error) Write {
	return Write{Apply: func(tx Tx, ev eventlog.Event) error {
		p, err := contentOf[P](ev)
		if err != nil {
			return err
		}
		return change(tx.Context(), tx, ev, p)
	}}
}

func contentOf[P eventlog.Payload](ev eventlog.Event) (P, error) {
	p, ok := ev.Payload.(P)
	if !ok {
		return p, fmt.Errorf("%w: a %T for %s", ErrFault, ev.Payload, ev.Type())
	}
	return p, nil
}

// Feature is one part of a domain as its module wires it up, declared in the
// feature's own file beside its apply code (card 160). R is the module's
// bump rule: a BumpRule and how it finds its rows. A feature without event
// types of its own, whose rows a system or another feature's applies write,
// has only tables.
type Feature[R any] struct {
	// Name identifies the feature in errors.
	Name string
	// Writes are the feature's types of write.
	Writes map[eventlog.Type]Write
	// Tables is the feature's DDL, in order (Module.Schema).
	Tables []string
	// Bumps is the updatedAt rule of each type in Writes.
	Bumps map[eventlog.Type]R
}

// Wiring is a module's features put together.
type Wiring[R any] struct {
	Writes map[eventlog.Type]Write
	Tables []string
	Bumps  map[eventlog.Type]R
}

// Check is Module.Check: that of the write's type.
func (w Wiring[R]) Check(db DB, ev eventlog.Event) error {
	if check := w.Writes[ev.Type()].Check; check != nil {
		return check(db, ev)
	}
	return nil
}

// Apply is Module.Apply, the same.
func (w Wiring[R]) Apply(tx Tx, ev eventlog.Event) error {
	apply := w.Writes[ev.Type()].Apply
	if apply == nil {
		return fmt.Errorf("%w: no feature handles %s", ErrFault, ev.Type())
	}
	return apply(tx, ev)
}

// Wire puts a module's features together, their tables in the order the
// features are listed. It refuses, naming each: a feature listed twice, an
// event type two features handle, one handled without a bump rule, and a bump
// rule for a type its feature doesn't handle.
func Wire[R any](features []Feature[R]) (Wiring[R], error) {
	w := Wiring[R]{Writes: map[eventlog.Type]Write{}, Bumps: map[eventlog.Type]R{}}
	names, owner := map[string]bool{}, map[eventlog.Type]string{}
	var errs []error
	for _, f := range features {
		if names[f.Name] {
			errs = append(errs, fmt.Errorf("%w: %q is listed twice", ErrWiring, f.Name))
		}
		names[f.Name] = true
		for _, typ := range slices.Sorted(maps.Keys(f.Writes)) {
			if other, dup := owner[typ]; dup {
				errs = append(errs, fmt.Errorf("%w: %s is handled by both %q and %q", ErrWiring, typ, other, f.Name))
			}
			owner[typ] = f.Name
			if _, ok := f.Bumps[typ]; !ok {
				errs = append(errs, fmt.Errorf("%w: %q handles %s but has no bump rule for it", ErrWiring, f.Name, typ))
			}
		}
		for _, typ := range slices.Sorted(maps.Keys(f.Bumps)) {
			if _, ok := f.Writes[typ]; !ok {
				errs = append(errs, fmt.Errorf("%w: %q has a bump rule for %s but doesn't handle it", ErrWiring, f.Name, typ))
			}
		}
		maps.Copy(w.Writes, f.Writes)
		maps.Copy(w.Bumps, f.Bumps)
		w.Tables = append(w.Tables, f.Tables...)
	}
	return w, errors.Join(errs...)
}
