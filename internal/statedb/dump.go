package statedb

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
)

// Dump returns a canonical text dump of every table, or of those named: tables by name, columns
// in schema order, rows sorted by all their columns. Two states that
// are the same give the same dump, which is how the tests compare them.
func (p *State) Dump(ctx context.Context, tables ...string) (string, error) {
	var b strings.Builder
	err := Caught(func() error {
		db := DB{ctx, p.reads}
		if len(tables) == 0 {
			tables = All(db, Column[string], `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
		}
		for _, t := range tables {
			dumpTable(db, &b, t)
		}
		return nil
	})
	return b.String(), err
}

// dumpTable writes one table. The table and column names come from
// sqlite_master and are quoted, not taken from a caller.
func dumpTable(db DB, b *strings.Builder, table string) {
	cols := All(db, Column[string], `SELECT name FROM pragma_table_info(?) ORDER BY cid`, table)
	quoted := make([]string, len(cols))
	order := make([]string, len(cols))
	for i, c := range cols {
		quoted[i], order[i] = quoteIdent(c), strconv.Itoa(i+1)
	}
	query := "SELECT " + strings.Join(quoted, ", ") + " FROM " + quoteIdent(table) + " ORDER BY " + strings.Join(order, ", ")
	b.WriteString("# " + table + " (" + strings.Join(cols, ", ") + ")\n")
	for _, line := range All(db, func(r *sql.Rows) (string, error) {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		err := r.Scan(ptrs...)
		cells := make([]string, len(vals))
		for i, v := range vals {
			cells[i] = formatCell(v)
		}
		return strings.Join(cells, " | "), err
	}, query) {
		b.WriteString(line + "\n")
	}
}

func quoteIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

func formatCell(v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case string:
		return strconv.Quote(x)
	case []byte:
		return "x" + strconv.Quote(string(x))
	case int64:
		return strconv.FormatInt(x, 10)
	default:
		return fmt.Sprint(x)
	}
}
