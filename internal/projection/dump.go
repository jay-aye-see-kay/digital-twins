package projection

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
)

// Dump returns a canonical text dump of every table, or of those named: tables by name, columns
// in schema order, rows sorted by all their columns. Two projections of the
// same events give the same dump however they were built, which is how the
// tests compare an incremental run with a rebuild.
func (p *Projection) Dump(ctx context.Context, tables ...string) (string, error) {
	if len(tables) == 0 {
		var err error
		if tables, err = QueryAll(ctx, p.db, scanString,
			`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`); err != nil {
			return "", err
		}
	}
	var b strings.Builder
	for _, t := range tables {
		if err := p.dumpTable(ctx, &b, t); err != nil {
			return "", err
		}
	}
	return b.String(), nil
}

func scanString(r *sql.Rows) (string, error) {
	var s string
	if err := r.Scan(&s); err != nil {
		return "", fmt.Errorf("scan: %w", err)
	}
	return s, nil
}

// dumpTable writes one table. The table and column names come from
// sqlite_master and are quoted, not taken from a caller.
func (p *Projection) dumpTable(ctx context.Context, b *strings.Builder, table string) error {
	cols, err := QueryAll(ctx, p.db, scanString, `SELECT name FROM pragma_table_info(?) ORDER BY cid`, table)
	if err != nil {
		return err
	}
	quoted := make([]string, len(cols))
	order := make([]string, len(cols))
	for i, c := range cols {
		quoted[i], order[i] = quoteIdent(c), strconv.Itoa(i+1)
	}
	query := "SELECT " + strings.Join(quoted, ", ") + " FROM " + quoteIdent(table) + " ORDER BY " + strings.Join(order, ", ")
	b.WriteString("# " + table + " (" + strings.Join(cols, ", ") + ")\n")
	rows, err := QueryAll(ctx, p.db, func(r *sql.Rows) (string, error) {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := r.Scan(ptrs...); err != nil {
			return "", fmt.Errorf("scan: %w", err)
		}
		cells := make([]string, len(vals))
		for i, v := range vals {
			cells[i] = formatCell(v)
		}
		return strings.Join(cells, " | "), nil
	}, query)
	if err != nil {
		return err
	}
	for _, line := range rows {
		b.WriteString(line + "\n")
	}
	return nil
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
