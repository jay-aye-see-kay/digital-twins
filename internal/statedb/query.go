package statedb

import (
	"database/sql"
	"errors"
)

// All are the rows of a query, each as scan has it. That it fails is a fault, and panics as Get
// does. The rows are closed before it returns, which the single connection needs before the next
// statement can run.
func All[T any](db DB, scan func(row *sql.Rows) (T, error), query string, args ...any) []T {
	all, err := collect(db, scan, query, args)
	must(query, err)
	return all
}

func collect[T any](db DB, scan func(row *sql.Rows) (T, error), query string, args []any) (all []T, err error) {
	rows, err := db.c.QueryContext(db.ctx, query, args...)
	if err != nil {
		return nil, err //nolint:wrapcheck // must has the query
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		all = append(all, v)
	}
	return all, rows.Err() //nolint:wrapcheck // as above
}
