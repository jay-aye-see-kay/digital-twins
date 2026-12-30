package statedb

import "github.com/jay-aye-see-kay/digital-twins/internal/write"

// Change is one type of write: why the state doesn't take one, and what one does. Checked
// makes it.
type Change struct {
	// Payload is the zero value of its content.
	Payload write.Payload
	// Check and Apply are nil for a type that has none.
	Check func(db DB, w write.Write) error
	Apply func(tx Tx, w write.Write)
}

// Checked is the type of write whose content is P. Its check is why the state doesn't take one,
// which has its time and its number: an error that wraps write.ErrInvalid, ErrReference, ErrExists
// or ErrNotAllowed. It only asks. Its change changes the rows for one that the check took. So it
// has no error: what goes wrong there is a fault, and panics. Either may be nil.
func Checked[P write.Payload](check func(db DB, w write.Write, p P) error, change func(tx Tx, w write.Write, p P)) Change {
	var none P
	c := Change{Payload: none}
	if check != nil {
		c.Check = func(db DB, w write.Write) error { return check(db, w, w.Payload.(P)) } //nolint:forcetypeassert // it is found by its type
	}
	if change != nil {
		c.Apply = func(tx Tx, w write.Write) { change(tx, w, w.Payload.(P)) } //nolint:forcetypeassert // as above
	}
	return c
}
