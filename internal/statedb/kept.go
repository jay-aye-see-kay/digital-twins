package statedb

// Kept is what a module keeps in memory of the database between writes and reads, so as not
// to read it again: a repository's git objects, say, which a check, a change and a read then
// all ask. It belongs to one database, one from an image starts with nothing, and a write
// that is rolled back leaves nothing. So a module may keep what the rows of its tables said
// once, if no later write changes them, and has only to find out what is new.
type Kept struct{ by map[any]any }

// KeptBy runs fn with what the database keeps under key, made by fresh where there is none.
func KeptBy[K comparable, V any](db DB, key K, fresh func() *V, fn func(*V)) {
	k := db.c.kept
	v, ok := k.by[key].(*V)
	if !ok {
		v = fresh()
	}
	delete(k.by, key) // it may be half made, if fn panics
	fn(v)
	k.by[key] = v
}

// Forget drops what is kept under the keys for which gone holds.
func Forget[K comparable](tx Tx, gone func(K) bool) {
	for key := range tx.c.kept.by {
		if own, ok := key.(K); ok && gone(own) {
			delete(tx.c.kept.by, key)
		}
	}
}

// Unkept is the state with nothing kept of it yet, for a test to compare what is with what is read
// afresh.
func Unkept(db DB) DB {
	afresh := *db.c
	afresh.kept = &Kept{by: map[any]any{}}
	return DB{db.ctx, &afresh}
}
