package projection_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

func dump(t *testing.T, p *projection.Projection) string {
	t.Helper()
	out, err := p.Dump(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestAProjectionFromAnImage: a projection made from an image has the rows and
// the sequence the first one had, reads and ticks as it does, and shares
// nothing with it: an event applied to one isn't in the other, nor in a second
// projection made from the same image.
func TestAProjectionFromAnImage(t *testing.T) {
	t.Parallel()
	first := newProjection(t, userModule{name: "img"})
	defer first.Close() //nolint:errcheck // a test
	for i, login := range []string{"alice", "bob"} {
		if err := first.Observe(userEvent(int64(i+1), login)); err != nil {
			t.Fatal(err)
		}
	}
	img, err := first.Image(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if img.Applied() != 2 {
		t.Errorf("the image has applied %d events, want 2", img.Applied())
	}
	from := func() *projection.Projection {
		t.Helper()
		p, err := projection.FromImage(img, userModule{name: "img"})
		if err != nil {
			t.Fatal(err)
		}
		p.Bind(func() (time.Time, error) { return time.Time{}, nil })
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
	if err := second.Observe(userEvent(2, "carol")); !errors.Is(err, projection.ErrOutOfOrder) {
		t.Errorf("repeating a sequence number: %v", err)
	}
	if err := second.Observe(userEvent(3, "carol")); err != nil {
		t.Fatal(err)
	}
	if count(t, second, "img_users") != 3 || count(t, first, "img_users") != 2 || dump(t, first) != before {
		t.Error("the first projection saw the second one's event")
	}
	third := from()
	if dump(t, third) != before {
		t.Error("a later projection from the image saw an earlier one's event")
	}
	if err := first.Observe(userEvent(3, "carol")); err != nil {
		t.Fatal(err)
	}
	if dump(t, first) != dump(t, second) {
		t.Error("the same event leaves other rows in the image's projection than in the first")
	}

	// A rebuild of one made from an image is a rebuild.
	if err := third.Rebuild([]eventlog.Event{userEvent(1, "dana")}); err != nil {
		t.Fatal(err)
	}
	if third.Applied() != 1 || count(t, third, "img_users") != 1 {
		t.Errorf("rebuilt: applied %d, %d users", third.Applied(), count(t, third, "img_users"))
	}
}

// TestAnImageIsItsModules: an image starts no projection of other modules, and
// none is made of nothing.
func TestAnImageIsItsModules(t *testing.T) {
	t.Parallel()
	first := newProjection(t, userModule{name: "a"})
	defer first.Close() //nolint:errcheck // a test
	img, err := first.Image(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := projection.FromImage(img, userModule{name: "b"}); !errors.Is(err, projection.ErrImage) {
		t.Errorf("other modules: %v", err)
	}
	if _, err := projection.FromImage(nil, userModule{name: "a"}); !errors.Is(err, projection.ErrImage) {
		t.Errorf("no image: %v", err)
	}
	if _, err := projection.FromImage(&projection.Image{}, userModule{name: "a"}); !errors.Is(err, projection.ErrImage) {
		t.Errorf("an empty image: %v", err)
	}
	if _, err := projection.FromImage(img, userModule{name: "a"}, userModule{name: "a"}); !errors.Is(err, projection.ErrDuplicateType) {
		t.Errorf("two modules of one type: %v", err)
	}
}

// TestEveryRebuildStartsEmpty: a rebuild starts from the tables as New makes
// them, the first time and, from their image, every time after: each leaves the
// rows a new projection has of the same events, and none of the rebuild before.
func TestEveryRebuildStartsEmpty(t *testing.T) {
	t.Parallel()
	p := newProjection(t, userModule{name: "a"})
	defer p.Close() //nolint:errcheck // a test
	for _, logins := range [][]string{{"alice", "bob"}, {"carol"}, {}, {"dana", "erin", "fay"}} {
		events := make([]eventlog.Event, len(logins))
		want := newProjection(t, userModule{name: "a"})
		for i, login := range logins {
			events[i] = userEvent(int64(i+1), login)
			if err := want.Observe(events[i]); err != nil {
				t.Fatal(err)
			}
		}
		if err := p.Rebuild(events); err != nil {
			t.Fatal(err)
		}
		if p.Applied() != int64(len(logins)) || dump(t, p) != dump(t, want) {
			t.Errorf("rebuilt from %v: applied %d, rows:\n%s\nwant:\n%s", logins, p.Applied(), dump(t, p), dump(t, want))
		}
		if err := want.Close(); err != nil {
			t.Error(err)
		}
	}
}
