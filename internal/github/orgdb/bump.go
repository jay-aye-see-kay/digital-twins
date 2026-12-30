package orgdb

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// bump is one row an event moves updated_at on: the table, its lookup column
// and the value to look for.
type bump struct {
	table  table
	column column
	value  any
}

// table and column name the tables and lookup columns a bump can use. They
// are typed constants, never taken from a write, so they are safe in the
// statement.
type (
	table  string
	column string
)

// bumpsNothing is the Bumps of a rule that moves no updated_at.
const bumpsNothing = "nothing"

const (
	tblActors        table = "actors"
	tblRepos         table = "repos"
	tblInstallations table = "installations"
	tblApps          table = "apps"

	loginKey    column = "login_key"
	fullNameKey column = "full_name_key"
	idColumn    column = "id"
	slugKey     column = "slug_key"
)

// rule is a bump rule and the row it names. row is nil for a rule that
// bumps nothing.
type rule struct {
	statedb.BumpRule
	row func(tx statedb.Tx, p write.Payload) bump
}

// rowOf is a rule's row by the payload that its type has.
func rowOf[P write.Payload](f func(tx statedb.Tx, p P) bump) func(statedb.Tx, write.Payload) bump {
	return func(tx statedb.Tx, p write.Payload) bump {
		return f(tx, p.(P)) //nolint:forcetypeassert // it is found by its type
	}
}

// none is a rule that bumps nothing, believed for the reason given.
func none(why string) rule {
	return rule{Bumps: bumpsNothing, Status: statedb.Believed, Source: why}
}

// on is a believed rule that bumps the one row f names.
func on[P write.Payload](bumps, source string, f func(P) bump) rule {
	return rule{
		Bumps: bumps, Status: statedb.Believed, Source: source,
		row: rowOf(func(_ statedb.Tx, p P) bump { return f(p) }),
	}
}

// BumpRules is the one table from write type to the rows whose updated_at it
// moves (card 013). Every organisation-domain write type has a row, so a new
// write type can't forget its rule. Creating
// a row sets its updated_at to created_at without a bump, so creations bump
// nothing here.
//
// Everything is believed, from docs/domain.md: the captures of 2026-11-29
// were about pull requests, and the organisation's own questions (4 and 8:
// what a push, a membership or a repository change bumps) are open.
//
// Each feature declares its own write types' rules, beside their applies; this
// is all of them, for the tests that observe each rule through the APIs.
func BumpRules() map[write.Type]statedb.BumpRule {
	out := map[write.Type]statedb.BumpRule{}
	for _, f := range features() {
		for _, c := range f.writes {
			out[c.Payload.WriteType()] = c.bumps.BumpRule
		}
	}
	return out
}

func actorBump(login string) bump   { return bump{tblActors, loginKey, key(login)} }
func repoBump(fullName string) bump { return bump{tblRepos, fullNameKey, key(fullName)} }

// runBumps returns the updated_at system: it sets updated_at to the write's
// time on the row the write's rule in the table names. Times never decrease as the sequence
// rises, so updated_at never goes backwards. A time later than the write is a column of its own
// (repos.set_up_at), which reads take the later of once it is reached.
func runBumps(table map[write.Type]rule) func(statedb.Tx, write.Write) {
	return func(tx statedb.Tx, w write.Write) {
		if r := table[w.Type()]; r.row != nil { // or it bumps nothing
			b := r.row(tx, w.Payload)
			tx.ExecAll("UPDATE "+string(b.table)+" SET updated_at = ? WHERE "+string(b.column)+" = ?", ts(w), b.value)
		}
	}
}
