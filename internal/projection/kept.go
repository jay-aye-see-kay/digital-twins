package projection

import (
	"context"
	"database/sql"
	"sync"
)

// Kept is what a module keeps in memory of the database between ticks and reads, so as not
// to read it again. It belongs to one database and goes with it: a rebuild's database
// starts with what its own ticks kept, one from an image with nothing, and a tick that is
// rolled back leaves nothing. So a module may keep what the rows of its tables said once,
// if no later tick changes them, and has only to find out what is new.
type Kept struct {
	mu sync.Mutex
	by map[any]any
}

type keptKey struct{}

// KeptBy runs fn with what the database behind q keeps under key, made by fresh where there
// is none, while no other goroutine is in KeptBy for it. q is a tick's transaction, with the
// tick's context, or what Projection.Read returned. A traced request gets a fresh one that
// nothing keeps, since its trace has to have every row that its answer came from.
func KeptBy[K comparable, V any](ctx context.Context, q Querier, key K, fresh func() *V, fn func(*V) error) error {
	k := keptOf(ctx, q)
	if k == nil {
		return fn(fresh())
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	v, ok := k.by[key].(*V)
	if !ok {
		v = fresh()
	}
	if err := fn(v); err != nil {
		delete(k.by, key) // it may be half made
		return err
	}
	k.by[key] = v
	return nil
}

// Forget drops what is kept under the keys for which gone holds.
func Forget[K comparable](ctx context.Context, tx *sql.Tx, gone func(K) bool) {
	k := keptOf(ctx, tx)
	if k == nil {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	for key := range k.by {
		if own, ok := key.(K); ok && gone(own) {
			delete(k.by, key)
		}
	}
}

func keptOf(ctx context.Context, q Querier) *Kept {
	if c, ok := q.(*stmtCache); ok {
		if c.slot.current() != nil {
			return nil
		}
		return c.kept
	}
	k, _ := ctx.Value(keptKey{}).(*Kept)
	return k
}

func (k *Kept) drop() {
	k.mu.Lock()
	defer k.mu.Unlock()
	clear(k.by)
}
