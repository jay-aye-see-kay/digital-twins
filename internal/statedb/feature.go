package statedb

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// ErrWiring means a module's features don't fit together: a mistake in the
// module's code, not in a write.
var ErrWiring = errors.New("projection features")

// Change is what one type of write comes to: why the state doesn't take one, and what one
// does. Checked makes it.
type Change struct {
	// Check is Module.Check for the type.
	Check func(db DB, w write.Write) error
	// Apply is Module.Apply for the type.
	Apply func(tx Tx, w write.Write) error
}

// Checked is a type of write by its content, P: the rule that takes it or refuses it, beside
// the change that it makes.
func Checked[P write.Payload](check func(db DB, w write.Write, p P) error, change func(ctx context.Context, tx Tx, w write.Write, p P) error) Change {
	return Change{
		Check: func(db DB, w write.Write) error {
			p, err := contentOf[P](w)
			if err != nil {
				return err
			}
			return check(db, w, p)
		},
		Apply: func(tx Tx, w write.Write) error {
			p, err := contentOf[P](w)
			if err != nil {
				return err
			}
			return change(tx.Context(), tx, w, p)
		},
	}
}

func contentOf[P write.Payload](w write.Write) (P, error) {
	p, ok := w.Payload.(P)
	if !ok {
		return p, fmt.Errorf("%w: a %T for %s", ErrFault, w.Payload, w.Type())
	}
	return p, nil
}

// Feature is one part of a domain as its module wires it up, declared in the
// feature's own file beside its apply code (card 160). R is the module's
// bump rule: a BumpRule and how it finds its rows. A feature without write
// types of its own, whose rows a system or another feature's applies write,
// has only tables.
type Feature[R any] struct {
	// Name identifies the feature in errors.
	Name string
	// Writes are the feature's types of write.
	Writes map[write.Type]Change
	// Tables is the feature's DDL, in order (Module.Schema).
	Tables []string
	// Bumps is the updatedAt rule of each type in Writes.
	Bumps map[write.Type]R
}

// Wiring is a module's features put together.
type Wiring[R any] struct {
	Writes map[write.Type]Change
	Tables []string
	Bumps  map[write.Type]R
}

// Check is Module.Check: that of the write's type.
func (w Wiring[R]) Check(db DB, wr write.Write) error {
	if check := w.Writes[wr.Type()].Check; check != nil {
		return check(db, wr)
	}
	return nil
}

// Apply is Module.Apply, the same.
func (w Wiring[R]) Apply(tx Tx, wr write.Write) error {
	apply := w.Writes[wr.Type()].Apply
	if apply == nil {
		return fmt.Errorf("%w: no feature handles %s", ErrFault, wr.Type())
	}
	return apply(tx, wr)
}

// Wire puts a module's features together, their tables in the order the
// features are listed. It refuses, naming each: a feature listed twice, a
// write type two features handle, one handled without a bump rule, and a bump
// rule for a type its feature doesn't handle.
func Wire[R any](features []Feature[R]) (Wiring[R], error) {
	w := Wiring[R]{Writes: map[write.Type]Change{}, Bumps: map[write.Type]R{}}
	names, owner := map[string]bool{}, map[write.Type]string{}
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
