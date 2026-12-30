package statedb_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

func dump(t *testing.T, p *statedb.State) string {
	t.Helper()
	out, err := p.Dump(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestAProjectionFromAnImage: a state made from an image has the rows and
// the sequence the first one had, reads and writes as it does, and shares
// nothing with it: a write applied to one isn't in the other, nor in a second
// state made from the same image.
func TestAProjectionFromAnImage(t *testing.T) {
	t.Parallel()
	first := newState(t, users("img"))
	defer first.Close() //nolint:errcheck // a test
	for i, login := range []string{"alice", "bob"} {
		if err := do(first, newUser(int64(i+1), login)); err != nil {
			t.Fatal(err)
		}
	}
	img, err := first.Image(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	from := func() *statedb.State {
		t.Helper()
		p, err := statedb.FromImage(img, users("img"))
		if err != nil {
			t.Fatal(err)
		}
		p.Bind(func() time.Time { return time.Time{} })
		t.Cleanup(func() {
			if err := p.Close(); err != nil {
				t.Error(err)
			}
		})
		return p
	}
	second := from()
	if second.Applied() != 2 || dump(t, second) != dump(t, first) || count(t, second, "img_users") != 2 {
		t.Errorf("made from the image: applied %d, rows:\n%s\nwant:\n%s", second.Applied(), dump(t, second), dump(t, first))
	}
	before := dump(t, first)
	if err := do(second, newUser(3, "carol")); err != nil {
		t.Fatal(err)
	}
	if count(t, second, "img_users") != 3 || count(t, first, "img_users") != 2 || dump(t, first) != before {
		t.Error("the first state saw the second one's write")
	}
	third := from()
	if dump(t, third) != before {
		t.Error("a later state from the image saw an earlier one's write")
	}
	if err := do(first, newUser(3, "carol")); err != nil {
		t.Fatal(err)
	}
	if dump(t, first) != dump(t, second) {
		t.Error("the same write leaves other rows in the image's state than in the first")
	}

}

// TestAnImageIsItsModules: an image starts no state of other modules, and
// none is made of nothing.
func TestAnImageIsItsModules(t *testing.T) {
	t.Parallel()
	first := newState(t, users("a"))
	defer first.Close() //nolint:errcheck // a test
	img, err := first.Image(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := statedb.FromImage(img, users("b")); !errors.Is(err, statedb.ErrImage) {
		t.Errorf("other modules: %v", err)
	}
	if _, err := statedb.FromImage(nil, users("a")); !errors.Is(err, statedb.ErrImage) {
		t.Errorf("no image: %v", err)
	}
	if _, err := statedb.FromImage(statedb.ImageOf([]byte("no database, but longer than a header of a hundred bytes, which SQLite looks at first, and finds it isn't one")), users("a")); !errors.Is(err, statedb.ErrImage) {
		t.Errorf("bytes that are no image: %v", err)
	}
	if _, err := statedb.FromImage(img, users("a"), users("a")); !errors.Is(err, write.ErrDuplicateType) {
		t.Errorf("two modules of one type: %v", err)
	}
}

// TestEveryNewStartsEmpty: the first state of a set of modules and the
// ones after, which copy its tables, start with the same rows and none of what
// was written to one before. Modules whose schema fails fail every time.
func TestEveryNewStartsEmpty(t *testing.T) {
	t.Parallel()
	m := users("blank") // no other test's, so the first here is the first
	var want string
	for i := range 3 {
		p := newState(t, m)
		got := dump(t, p)
		if i == 0 {
			want = got
		}
		if got != want || p.Applied() != 0 {
			t.Errorf("state %d starts at write %d with:\n%s\nwant:\n%s", i+1, p.Applied(), got, want)
		}
		if err := do(p, newUser(1, "alice")); err != nil {
			t.Fatal(err)
		}
		if n := count(t, p, "blank_users"); n != 1 {
			t.Errorf("state %d has %d users, want 1", i+1, n)
		}
		if err := p.Close(); err != nil {
			t.Error(err)
		}
	}
	for range 2 {
		if _, err := statedb.New(users("not a name")); !errors.Is(err, statedb.ErrDatabase) {
			t.Errorf("a schema that doesn't parse: %v", err)
		}
	}
}
