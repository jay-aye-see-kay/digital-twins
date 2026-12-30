package feed

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// TestNoFeedMissesWhatGoes: whatever items there are, whoever reads which feed, and whenever, a feed
// of the items that are kept is the feed of all there ever were.
func TestNoFeedMissesWhatGoes(t *testing.T) {
	t.Parallel()
	for seed := range uint64(8) {
		r := rng.New(seed)
		now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		few, gap := 1+r.IntN(2), []int{1, 60, 3600, 12 * 3600}[seed%4] // so that there are more than Limit alike
		state, err := projection.New(Module())
		if err != nil {
			t.Fatal(err)
		}
		f, later := &Feed{state: state}, now
		state.Bind(func() time.Time { return later })
		var all []Item
		for n := range 2500 {
			now = now.Add(time.Duration(r.IntN(gap)) * time.Second)
			i := Item{ID: int64(n + 1), At: now, Visible: now, Repo: int64(1 + r.IntN(few))}
			i.ActorID, i.Org, i.Public = int64(1+r.IntN(few)), 1+i.Repo%2, r.IntN(4) > 0
			i.Actor = strconv.FormatInt(i.ActorID, 10)
			if r.IntN(3) == 0 {
				i.Visible = now.Add(time.Duration(r.IntN(400*gap)) * time.Second)
			}
			all = append(all, i)
			if err := state.Atomically(func(tx projection.Tx) error { return add(tx, []Item{i}) }); err != nil {
				t.Fatal(err)
			}
			if n%97 != 0 {
				continue
			}
			later = now.Add(time.Duration(r.IntN(100*gap)) * time.Second)
			one := int64(1 + r.IntN(few))
			of := []Of{{Repo: one}, {Org: one}, {Actor: one}, {}}[r.IntN(4)]
			of.Public = r.IntN(2) == 0
			who := viewer{unread: int64(r.IntN(few + 2)), flagged: int64(r.IntN(few + 2))}
			if got, want := who.reads(t, f, of), who.of(all, of, later); !slices.Equal(got, want) {
				t.Fatalf("seed %d, item %d: %+v has %d items, want %d:\n%v\n%v", seed, n, of, len(got), len(want), got, want)
			}
		}
		if gap == 1 { // when nothing goes for its age
			kept, toCome := 0, 0
			if err := state.Ask(t.Context(), func(db projection.DB) error {
				db.Get(`SELECT count(*), count(*) FILTER (WHERE visible > ?) FROM feed_items`, []any{projection.FormatTime(now)}, &kept, &toCome)
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if most := 2*few*few*Limit + toCome; kept > most {
				t.Errorf("seed %d: %d items kept, want %d at most", seed, kept, most)
			}
		}
		if err := state.Close(); err != nil {
			t.Error(err)
		}
	}
}

// viewer is who can't read one of the repositories, while one of the actors is flagged. They read a
// feed as rest does: the newest Limit of what they can see.
type viewer struct{ unread, flagged int64 }

func (v viewer) sees(i Item) bool { return i.Repo != v.unread && i.ActorID != v.flagged }

func (v viewer) reads(t *testing.T, f *Feed, of Of) (ids []int64) {
	t.Helper()
	for before := int64(0); ; {
		page, err := f.Seen(t.Context(), of, before)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range page {
			if before = i.ID; len(ids) < Limit && v.sees(i) {
				ids = append(ids, i.ID)
			}
		}
		if len(page) < Limit {
			return ids
		}
	}
}

func (v viewer) of(all []Item, of Of, now time.Time) (ids []int64) {
	for _, i := range slices.Backward(all) {
		in := (of.Repo == 0 || of.Repo == i.Repo) && (of.Org == 0 || of.Org == i.Org) && (of.Actor == 0 || of.Actor == i.ActorID) && (i.Public || !of.Public)
		if in && v.sees(i) && len(ids) < Limit && !i.Visible.After(now) && !i.At.Before(now.Add(-Window)) {
			ids = append(ids, i.ID)
		}
	}
	return ids
}
