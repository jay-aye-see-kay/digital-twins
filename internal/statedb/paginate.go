package statedb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ErrPageSize means a page size below zero.
var ErrPageSize = errors.New("page size can't be negative")

// ErrPageArgs means PageArgs that can't be combined, or a negative offset.
var ErrPageArgs = errors.New("invalid page arguments")

// PageArgs is one page of a listing, in GraphQL's terms: forward paging is
// first and after, backward paging is last and before, and After and Before
// may both bound the window. Size is first or last. The API layer decides
// what sizes are allowed (GitHub's cap is 100) and that exactly one of first
// and last is given.
type PageArgs struct {
	// Size is the page size, zero or more. Zero is a page with no rows, which
	// still says whether there would have been some.
	Size int
	// Backward takes the last Size rows of the window, still returned in the
	// listing's order, instead of the first.
	Backward bool
	// After keeps only rows after the cursor in the listing's order, and
	// Before only rows before it. Empty means unbounded.
	After, Before string
	// Offset skips this many rows of the window before a forward page, for
	// REST's page and per_page (page n is Offset (n-1)*per_page), which are
	// offsets, not cursors. It can't be combined with Backward, After or
	// Before (ErrPageArgs). Cursors are still returned.
	Offset int
}

// PageInfo says where a page sits in its listing, as GraphQL's pageInfo.
type PageInfo struct {
	// HasNext and HasPrevious: see Paginate for the rule, which is GitHub's.
	HasNext, HasPrevious bool
	// StartCursor and EndCursor are the first and last rows' cursors; empty
	// for an empty page.
	StartCursor, EndCursor string
}

// Paged is one page of rows, in the listing's order.
type Paged[T any] struct {
	Items []T
	// Cursors has the cursor of each item, which a client can pass back as
	// After or Before.
	Cursors []string
	// Total is the number of rows in the whole listing, whatever the window.
	Total int
	// Sum is Spec.Sum added up over the whole listing, whatever the window
	// (0 without one).
	Sum int
	PageInfo
}

// Spec describes a keyset-paged listing to Paginate: one SELECT, ordered by a
// sort key and then the row ID.
type Spec[T any] struct {
	// Select is the column list and From the rest of the statement up to
	// WHERE ("FROM repos r JOIN ..."). Paginate adds the sort key and the row
	// ID as two trailing columns, which Scan receives as part of its dest.
	Select, From string
	// SelectArgs are the bind arguments of Select's placeholders, and Args
	// those of From and then Where, in the order the placeholders appear. A
	// count of the whole listing leaves Select out, so its arguments are kept
	// apart.
	SelectArgs []any
	Where      []string
	Args       []any
	// Key is the SQL expression of the sort key, or empty to order by ID
	// alone. ID is the expression of the row's database ID.
	Key, ID string
	// Key2 is the expression of a second sort key after Key, for an ordering
	// with two. The cursor carries both, and the window compares them as a
	// row value. Key must be set.
	Key2 string
	// CheckKey, if set, says whether a cursor's key suits the ordering (a
	// timestamp, for the time orderings), so a cursor of another ordering is
	// ErrCursor, not a position that means nothing.
	CheckKey func(string) bool
	// NumberKey says Key is a CountKeySQL, whose cursors hold an integer.
	NumberKey bool
	// Sum, if set, is an expression added up over the whole listing, as
	// Paged.Sum (GraphQL's totalDiskUsage).
	Sum        string
	Descending bool
	Page       PageArgs
	// Scan reads one row. It calls scan with the destinations of Select's
	// columns; Paginate appends the key and ID.
	Scan func(scan func(dest ...any) error) (T, error)
}

// Paginate runs the listing: the rows in the window the cursors bound, ordered
// by (sort key, ID), and the page of them.
//
// Cursors may belong to rows that have since gone, or moved: the window is
// the rows after (or before) the position, so a page never fails because a
// cursor's row changed, and rows created or changed between pages appear in the
// pages not yet read, as on GitHub.
//
// HasNext and HasPrevious follow GitHub (observed 2026-11-29 on three
// connections, a small sample): forward, HasNext is whether the window holds
// more than the page, and HasPrevious is whether After was given without
// Before; backward, HasPrevious is whether the window holds more than the
// page, and HasNext is whether Before was given without After.
func Paginate[T any](ctx context.Context, q Querier, s Spec[T]) (Paged[T], error) {
	if s.Page.Size < 0 {
		return Paged[T]{}, fmt.Errorf("%w: %d", ErrPageSize, s.Page.Size)
	}
	if p := s.Page; p.Offset < 0 || (p.Offset > 0 && (p.Backward || p.After != "" || p.Before != "")) {
		return Paged[T]{}, fmt.Errorf("%w: offset %d with backward %v, after %q, before %q", ErrPageArgs, p.Offset, p.Backward, p.After, p.Before)
	}
	query, args, err := s.statement()
	if err != nil {
		return Paged[T]{}, err
	}
	type row struct {
		v         T
		key, key2 string
		id        int64
	}
	rows, err := QueryAll(ctx, q, func(r *sql.Rows) (row, error) {
		var out row
		v, err := s.Scan(func(dest ...any) error {
			dest = append(dest, &out.key)
			if s.Key2 != "" {
				dest = append(dest, &out.key2)
			}
			return r.Scan(append(dest, &out.id)...)
		})
		out.v = v
		return out, err
	}, query, args...)
	if err != nil {
		return Paged[T]{}, err
	}

	more := len(rows) > s.Page.Size
	// A page that has all there is says how many that is.
	total, sum := s.Page.Offset+len(rows), 0
	if more || s.Page.After != "" || s.Page.Before != "" || s.Page.Offset > 0 && len(rows) == 0 || s.Sum != "" {
		if total, sum, err = count(ctx, q, s); err != nil {
			return Paged[T]{}, err
		}
	}
	if more {
		rows = rows[:s.Page.Size]
	}
	if s.Page.Backward {
		reverse(rows)
	}
	page := Paged[T]{Total: total, Sum: sum, Items: make([]T, len(rows)), Cursors: make([]string, len(rows))}
	for i, r := range rows {
		page.Items[i] = r.v
		page.Cursors[i] = Cursor{Key: r.key, Key2: r.key2, HasKey: s.Key != "", HasKey2: s.Key2 != "", Number: s.NumberKey, ID: r.id}.Encode()
	}
	if n := len(page.Cursors); n > 0 {
		page.StartCursor, page.EndCursor = page.Cursors[0], page.Cursors[n-1]
	}
	page.HasNext, page.HasPrevious = s.flags(more)
	return page, nil
}

// flags is PageInfo's HasNext and HasPrevious, given whether the window held
// more rows than the page.
func (s Spec[T]) flags(more bool) (hasNext, hasPrevious bool) {
	if s.Page.Offset > 0 {
		return more, true // an offset page has rows before it
	}
	bothBounds := s.Page.After != "" && s.Page.Before != ""
	if s.Page.Backward {
		return s.Page.Before != "" && !bothBounds, more
	}
	return more, s.Page.After != "" && !bothBounds
}

// statement is the SELECT for the page, with the cursors' bounds in its
// conditions and one row more than the page, which says there is more.
func (s Spec[T]) statement() (string, []any, error) {
	keyed := s.Key != ""
	keyExpr := s.Key
	if !keyed {
		keyExpr = "''"
	}
	keys := []string{keyExpr} // every expression the order and the cursors use, before the ID
	if s.Key2 != "" {
		keys = append(keys, s.Key2)
	}
	forward, back, fwdDir, backDir := ">", "<", "ASC", "DESC"
	if s.Descending {
		forward, back, fwdDir, backDir = "<", ">", "DESC", "ASC"
	}
	conds := append([]string(nil), s.Where...)
	args := append(append([]any(nil), s.SelectArgs...), s.Args...)
	for _, b := range []struct{ cursor, cmp string }{{s.Page.After, forward}, {s.Page.Before, back}} {
		if b.cursor == "" {
			continue
		}
		c, err := DecodeCursor(b.cursor)
		if err != nil {
			return "", nil, err
		}
		if c.HasKey != keyed || c.HasKey2 != (s.Key2 != "") || c.Number != s.NumberKey || (keyed && !s.keysSuit(c)) {
			return "", nil, fmt.Errorf("%w: %q is not a cursor of this ordering", ErrCursor, b.cursor)
		}
		if keyed {
			conds = append(conds, "("+strings.Join(keys, ", ")+", "+s.ID+") "+b.cmp+" ("+strings.Repeat("?, ", len(keys))+"?)")
			args = append(args, c.Key)
			if c.HasKey2 {
				args = append(args, c.Key2)
			}
			args = append(args, c.ID)
		} else {
			conds = append(conds, s.ID+" "+b.cmp+" ?")
			args = append(args, c.ID)
		}
	}
	dir := fwdDir
	if s.Page.Backward {
		dir = backDir // fetch from the far end, then put it back in order
	}
	// keys, ID and dir are fixed by the caller's code, never by a client.
	orderBy := make([]string, 0, len(keys)+1)
	for _, k := range slices.Concat(keys, []string{s.ID}) {
		orderBy = append(orderBy, k+" "+dir)
	}
	query := "SELECT " + s.Select + ", " + strings.Join(keys, ", ") + ", " + s.ID + " " + s.From + where(conds) +
		" ORDER BY " + strings.Join(orderBy, ", ") + " LIMIT ? OFFSET ?"
	return query, append(args, s.Page.Size+1, s.Page.Offset), nil
}

// keysSuit reports whether every key of the cursor passes CheckKey, if set.
func (s Spec[T]) keysSuit(c Cursor) bool {
	if s.CheckKey == nil {
		return true
	}
	return s.CheckKey(c.Key) && (!c.HasKey2 || s.CheckKey(c.Key2))
}

// count is the size of the whole listing: the base conditions, no cursors.
func count[T any](ctx context.Context, q Querier, s Spec[T]) (total, sum int, err error) {
	sumExpr := "0"
	if s.Sum != "" {
		sumExpr = "COALESCE(SUM(" + s.Sum + "), 0)"
	}
	type counts struct{ n, sum int }
	c, err := QueryAll(ctx, q, func(r *sql.Rows) (counts, error) {
		var c counts
		return c, r.Scan(&c.n, &c.sum)
	}, "SELECT COUNT(*), "+sumExpr+" "+s.From+where(s.Where), s.Args...)
	if err != nil {
		return 0, 0, err
	}
	return c[0].n, c[0].sum, nil
}

func where(conds []string) string {
	if len(conds) == 0 {
		return ""
	}
	return " WHERE (" + strings.Join(conds, ") AND (") + ")"
}

func reverse[T any](s []T) {
	for i, j := 0, len(s)-1; i < j; i, j = i+1, j-1 {
		s[i], s[j] = s[j], s[i]
	}
}
