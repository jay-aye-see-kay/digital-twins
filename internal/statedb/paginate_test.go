package statedb_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// items is ten rows, id 1 to 10, with a name that sorts backwards (j, i, ...).
func items(t *testing.T) statedb.DB {
	t.Helper()
	p, err := statedb.New(statedb.Module{Name: "items", Schema: []string{`CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT NOT NULL, grp TEXT NOT NULL)`}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Error(err)
		}
	})
	p.Bind(func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) })
	if err := p.Atomically(func(tx statedb.Tx) error {
		for i := 1; i <= 10; i++ {
			grp := "odd"
			if i%2 == 0 {
				grp = "even"
			}
			tx.Exec(`INSERT INTO items VALUES (?, ?, ?)`, i, string(rune('a'+10-i)), grp)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return readDB(t, p)
}

// spec lists the items, tagging each with the argument bound in the Select,
// so the count (which has no Select) must not receive it.
func spec(key string, page statedb.PageArgs) statedb.Spec[string] {
	return statedb.Spec[string]{
		Select: "name || ?", SelectArgs: []any{"!"}, From: "FROM items",
		Where: []string{"grp = ?"}, Args: []any{"even"},
		Key: key, ID: "id", Page: page,
		Scan: func(scan func(dest ...any) error) (string, error) {
			var s string
			return s, scan(&s)
		},
	}
}

func TestPaginate(t *testing.T) {
	t.Parallel()

	ctx, db := context.Background(), items(t)
	run := func(s statedb.Spec[string]) statedb.Paged[string] {
		t.Helper()
		p, err := statedb.Paginate(ctx, db, s)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	// Even IDs are 2, 4, 6, 8 and 10, whose names are i, g, e, c and a.
	all := run(spec("", statedb.PageArgs{Size: 10}))
	if want := []string{"i!", "g!", "e!", "c!", "a!"}; !slices.Equal(all.Items, want) || all.Total != 5 || all.HasNext || all.HasPrevious {
		t.Errorf("by ID: %v total %d %+v", all.Items, all.Total, all.PageInfo)
	}
	// Ordered by name, the other way round from the ID.
	byName := run(spec("name", statedb.PageArgs{Size: 2}))
	if want := []string{"a!", "c!"}; !slices.Equal(byName.Items, want) || !byName.HasNext || byName.Total != 5 {
		t.Errorf("by name: %v %+v", byName.Items, byName.PageInfo)
	}
	nextPage := spec("name", statedb.PageArgs{Size: 2, After: byName.EndCursor})
	if next := run(nextPage); !slices.Equal(next.Items, []string{"e!", "g!"}) || !next.HasNext || !next.HasPrevious {
		t.Errorf("by name, next: %v %+v", next.Items, next.PageInfo)
	}
	d := spec("id", statedb.PageArgs{Size: 2})
	d.Descending = true
	if got := run(d); !slices.Equal(got.Items, []string{"a!", "c!"}) {
		t.Errorf("descending by id: %v", got.Items)
	}

	// A cursor of the other shape is refused, and a size below zero.
	if _, err := statedb.Paginate(ctx, db, spec("name", statedb.PageArgs{Size: 1, After: all.EndCursor})); !errors.Is(err, statedb.ErrCursor) {
		t.Errorf("an ID cursor for a keyed ordering: %v", err)
	}
	if _, err := statedb.Paginate(ctx, db, spec("", statedb.PageArgs{Size: 1, After: byName.EndCursor})); !errors.Is(err, statedb.ErrCursor) {
		t.Errorf("a keyed cursor for the ID ordering: %v", err)
	}
	if _, err := statedb.Paginate(ctx, db, spec("", statedb.PageArgs{Size: -1})); !errors.Is(err, statedb.ErrPageSize) {
		t.Errorf("negative size: %v", err)
	}
	checked := spec("name", statedb.PageArgs{Size: 1, After: statedb.Cursor{Key: "x", HasKey: true, ID: 1}.Encode()})
	checked.CheckKey = func(k string) bool { return k != "x" }
	if _, err := statedb.Paginate(ctx, db, checked); !errors.Is(err, statedb.ErrCursor) {
		t.Errorf("a key the ordering rejects: %v", err)
	}
	// The window is where the cursors say, whatever happened to their rows.
	gone := spec("", statedb.PageArgs{Size: 10, After: statedb.Cursor{ID: 5}.Encode()})
	if got := run(gone); !slices.Equal(got.Items, []string{"e!", "c!", "a!"}) {
		t.Errorf("after an ID with no row: %v", got.Items)
	}
}

func TestPaginateOffset(t *testing.T) {
	t.Parallel()

	ctx, db := context.Background(), items(t)
	run := func(s statedb.Spec[string]) statedb.Paged[string] {
		t.Helper()
		p, err := statedb.Paginate(ctx, db, s)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	all := run(spec("", statedb.PageArgs{Size: 10}))
	// REST pages: page 2 of 2 per page, and what it refuses.
	page2 := run(spec("", statedb.PageArgs{Size: 2, Offset: 2}))
	if !slices.Equal(page2.Items, []string{"e!", "c!"}) || !page2.HasNext || !page2.HasPrevious || page2.Total != 5 {
		t.Errorf("offset page: %v %+v", page2.Items, page2.PageInfo)
	}
	if last := run(spec("", statedb.PageArgs{Size: 2, Offset: 4})); !slices.Equal(last.Items, []string{"a!"}) || last.HasNext {
		t.Errorf("last offset page: %v %+v", last.Items, last.PageInfo)
	}
	for _, bad := range []statedb.PageArgs{{Size: 1, Offset: -1}, {Size: 1, Offset: 1, Backward: true}, {Size: 1, Offset: 1, After: all.EndCursor}} {
		if _, err := statedb.Paginate(ctx, db, spec("", bad)); !errors.Is(err, statedb.ErrPageArgs) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}

// TestTheTotalIsOfTheWholeListing, whichever page of it is asked for. It is counted only where the
// page doesn't say it.
func TestTheTotalIsOfTheWholeListing(t *testing.T) {
	t.Parallel()
	db := items(t)
	asked := 0
	statedb.Watch(db, func(string, []any) { asked++ })
	third := statedb.Cursor{ID: 6}.Encode()
	for size := range 7 {
		for offset := range 8 {
			for _, page := range []statedb.PageArgs{
				{Size: size, Offset: offset}, {Size: size, Backward: true},
				{Size: size, After: third}, {Size: size, Before: third}, {Size: size, Backward: true, After: third, Before: third},
			} {
				got, err := statedb.Paginate(t.Context(), db, spec("", page))
				if err != nil || got.Total != 5 {
					t.Errorf("%+v: a total of %d, %v", page, got.Total, err)
				}
			}
		}
	}
	asked = 0
	summed := spec("", statedb.PageArgs{Size: 5})
	if _, err := statedb.Paginate(t.Context(), db, summed); err != nil || asked != 1 {
		t.Errorf("a whole listing took %d queries, %v", asked, err)
	}
	summed.Sum = "id"
	if got, err := statedb.Paginate(t.Context(), db, summed); err != nil || got.Sum != 30 || got.Total != 5 {
		t.Errorf("a sum of %d over %d, %v", got.Sum, got.Total, err)
	}
}

// TestPaginatePositions pins GitHub's position cursors, as observed on a
// pull request's ten changed files (2026-11-29, cli/cli#15100).
func TestPaginatePositions(t *testing.T) {
	t.Parallel()
	ten := []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	c := statedb.PositionCursor
	for _, tc := range []struct {
		name       string
		page       statedb.PageArgs
		want       []int
		next, prev bool
	}{
		{"first", statedb.PageArgs{Size: 3}, []int{1, 2, 3}, true, false},
		{"after", statedb.PageArgs{Size: 3, After: c(2)}, []int{3, 4, 5}, true, true},
		{"after zero", statedb.PageArgs{Size: 2, After: c(0)}, []int{1, 2}, true, false},
		{"after the end", statedb.PageArgs{Size: 2, After: c(10)}, nil, false, true},
		{"last", statedb.PageArgs{Size: 2, Backward: true}, []int{9, 10}, false, true},
		{"last before", statedb.PageArgs{Size: 2, Backward: true, Before: c(5)}, []int{3, 4}, true, true},
		{"last after", statedb.PageArgs{Size: 20, Backward: true, After: c(2)}, []int{3, 4, 5, 6, 7, 8, 9, 10}, false, false},
		{"first before", statedb.PageArgs{Size: 10, Before: c(5)}, []int{1, 2, 3, 4}, false, false},
		{"first before, more", statedb.PageArgs{Size: 2, Before: c(5)}, []int{1, 2}, true, false},
		// With both bounds the Before row is included.
		{"both", statedb.PageArgs{Size: 10, After: c(1), Before: c(5)}, []int{2, 3, 4, 5}, false, true},
		{"both, last", statedb.PageArgs{Size: 3, Backward: true, After: c(1), Before: c(5)}, []int{3, 4, 5}, true, true},
		{"both, zero", statedb.PageArgs{Size: 10, After: c(0), Before: c(5)}, []int{1, 2, 3, 4, 5}, false, false},
		{"both, empty", statedb.PageArgs{Size: 2, After: c(2), Before: c(2)}, nil, false, true},
		{"zero size", statedb.PageArgs{}, nil, true, false},
		{"zero size backward", statedb.PageArgs{Backward: true}, nil, false, true},
		{"padded cursor", statedb.PageArgs{Size: 2, After: "MQ=="}, []int{2, 3}, true, true},
	} {
		got, err := statedb.PaginatePositions(ten, tc.page)
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if !slices.Equal(got.Items, tc.want) || got.HasNext != tc.next || got.HasPrevious != tc.prev || got.Total != 10 {
			t.Errorf("%s: %v next %v prev %v total %d; want %v next %v prev %v", tc.name, got.Items, got.HasNext, got.HasPrevious, got.Total, tc.want, tc.next, tc.prev)
		}
		for i, cursor := range got.Cursors {
			if n, err := statedb.DecodePosition(cursor); err != nil || n != got.Items[i] {
				t.Errorf("%s: cursor %d is %q (%d, %v), want position %d", tc.name, i, cursor, n, err, got.Items[i])
			}
		}
	}
	if c(1) != "MQ" || c(10) != "MTA" {
		t.Errorf("cursors %q, %q; want MQ, MTA (observed)", c(1), c(10))
	}
	for _, bad := range []string{"garbage!", "-1", "LTE", "YQ"} {
		if _, err := statedb.PaginatePositions(ten, statedb.PageArgs{Size: 1, After: bad}); !errors.Is(err, statedb.ErrCursor) {
			t.Errorf("after %q: %v; want ErrCursor", bad, err)
		}
	}
	// An offset is REST's page: rows after it, with HasPrevious; it can't be
	// mixed with a cursor.
	got, err := statedb.PaginatePositions(ten, statedb.PageArgs{Size: 3, Offset: 8})
	if err != nil || !slices.Equal(got.Items, []int{9, 10}) || !got.HasPrevious || got.HasNext || got.Total != 10 {
		t.Errorf("offset 8: %+v, %v", got, err)
	}
	if got, err := statedb.PaginatePositions(ten, statedb.PageArgs{Size: 3, Offset: 20}); err != nil || len(got.Items) != 0 {
		t.Errorf("offset past the end: %+v, %v", got, err)
	}
	if _, err := statedb.PaginatePositions(ten, statedb.PageArgs{Size: 1, Offset: 1, After: c(2)}); !errors.Is(err, statedb.ErrPageArgs) {
		t.Errorf("offset with after: %v", err)
	}
}

// A keyed cursor with two sort keys, as GitHub's reviews have.
func TestPaginateTwoKeys(t *testing.T) {
	t.Parallel()
	db := items(t)
	s := spec("grp", statedb.PageArgs{Size: 2})
	s.Key2 = "name"
	first, err := statedb.Paginate(t.Context(), db, s)
	if err != nil {
		t.Fatal(err)
	}
	// Every row has the same first key, so the second key (the name, which
	// runs backwards from the ID) orders the page.
	if want := []string{"a!", "c!"}; !slices.Equal(first.Items, want) {
		t.Errorf("first page %v, want %v", first.Items, want)
	}
	c, err := statedb.DecodeCursor(first.EndCursor)
	if err != nil || !c.HasKey2 || !c.HasKey {
		t.Fatalf("cursor %+v, %v: want a key and one more", c, err)
	}
	s.Page = statedb.PageArgs{Size: 10, After: first.EndCursor}
	rest, err := statedb.Paginate(t.Context(), db, s)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(first.Items) + len(rest.Items); got != 5 || rest.HasNext {
		t.Errorf("two pages hold %d rows (rest has next %v); want all 5", got, rest.HasNext)
	}
	// A one-key cursor is not a cursor of this ordering.
	one := statedb.Cursor{Key: "even", HasKey: true, ID: 2}.Encode()
	s.Page = statedb.PageArgs{Size: 1, After: one}
	if _, err := statedb.Paginate(t.Context(), db, s); !errors.Is(err, statedb.ErrCursor) {
		t.Errorf("one-key cursor: %v; want ErrCursor", err)
	}
}
