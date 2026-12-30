package prproj

import (
	"encoding/json"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// What a write brings on right after it, each a write of the twin's own (docs/projection.md#follow-ups):
// the workflow runs that a push starts, the deletion of a head that landed. Only who sees the
// write can say what those are, so a system works them out and owes them, and the follow-up
// has nothing to ask but what is owed.

func owedFeature() feature {
	return feature{Name: "owed", Tables: []string{
		`CREATE TABLE owed (
		id INTEGER PRIMARY KEY, -- their order
		actor TEXT NOT NULL,
		type TEXT NOT NULL,
		payload TEXT NOT NULL -- as JSON
	) STRICT`,
	}}
}

// owe has the twin do a write by itself, once those that are owed before it are done.
func owe(tx projection.Tx, actor string, p eventlog.Payload) error {
	said, err := json.Marshal(p)
	if err != nil {
		return fmt.Errorf("%w: a %s that is owed: %w", projection.ErrFault, p.EventType(), err)
	}
	tx.Exec(`INSERT INTO owed (actor, type, payload) VALUES (?, ?, ?)`, actor, string(p.EventType()), string(said))
	return nil
}

// owedID is which of those that are owed a write is, the first of any that are alike.
func owedID(db projection.DB, ev eventlog.Event) (id int64, ok bool) {
	if !db.Has(`SELECT 1 FROM owed WHERE actor = ? AND type = ?`, ev.Actor, string(ev.Type())) {
		return 0, false
	}
	said, err := json.Marshal(ev.Payload)
	return id, err == nil && db.Get(`SELECT id FROM owed WHERE actor = ? AND type = ? AND payload = ? ORDER BY id LIMIT 1`, []any{ev.Actor, string(ev.Type()), string(said)}, &id)
}

// runOwed is the owed system, which comes before those that owe something: a write that was
// owed isn't any more, nor is one before it, which was refused. After anybody else's write
// nothing is, as what is owed comes right after its cause.
func runOwed(tx projection.Tx, ev eventlog.Event) error {
	if id, ok := owedID(tx.DB, ev); ok {
		tx.ExecAll(`DELETE FROM owed WHERE id <= ?`, id)
	} else {
		tx.ExecAll(`DELETE FROM owed`)
	}
	return nil
}

// followOwed offers what is owed, of these types.
func followOwed(types eventlog.Types) projection.FollowUp {
	return func(db projection.DB, offer func(eventlog.Draft) (goOn bool)) {
		var d eventlog.Draft
		var typ eventlog.Type
		var said string
		for i := 0; db.Get(`SELECT actor, type, payload FROM owed ORDER BY id LIMIT 1 OFFSET ?`, []any{i}, &d.Actor, &typ, &said); i++ {
			var err error
			if d.Payload, err = types.Payload(typ, []byte(said)); err != nil {
				panic(err) // which owe wrote
			}
			if !offer(d) {
				return
			}
		}
	}
}
