package feed

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// TestTrim: whatever items there are, whoever reads which feed, and whenever, a feed of the
// items that trim keeps is the feed of all there ever were. A feed is as rest reads one:
// the newest Limit of a repository's, an organisation's, an actor's or all, public or not,
// of the repositories that the viewer can read then and the actors that aren't flagged.
func TestTrim(t *testing.T) {
	t.Parallel()
	for seed := range uint64(40) {
		r := rng.New(seed)
		now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		few := 1 + r.IntN(3) // repositories and actors: few, so that there are more than Limit alike
		gap := []int{1, 60, 3600, 12 * 3600}[r.IntN(4)]
		f := &Feed{full: Limit}
		var all []Item
		for n := range 4000 {
			now = now.Add(time.Duration(r.IntN(gap)) * time.Second)
			i := Item{ID: int64(n + 1), At: now, Visible: now, Repo: int64(r.IntN(few))}
			i.ActorID, i.Org, i.Public = int64(r.IntN(few)), i.Repo%2, r.IntN(4) > 0
			i.Actor = strconv.FormatInt(i.ActorID, 10)
			if r.IntN(3) == 0 {
				i.Visible = now.Add(time.Duration(r.IntN(400*gap)) * time.Second)
			}
			all = append(all, i)
			f.add(i)
			if n%97 != 0 {
				continue
			}
			later := now.Add(time.Duration(r.IntN(100*gap)) * time.Second)
			unread, flagged := int64(r.IntN(few+1)), int64(r.IntN(few+1))
			one, public, kind := int64(r.IntN(few)), r.IntN(2) == 0, r.IntN(4)
			got, want := shown(f.Seen(later), unread, flagged, one, public, kind), shown((&Feed{items: all}).Seen(later), unread, flagged, one, public, kind)
			if !slices.Equal(got, want) {
				t.Fatalf("seed %d, item %d: a feed (kind %d) of %d items, want %d:\n%v\n%v", seed, n, kind, len(got), len(want), got, want)
			}
		}
		if most := (2*2*few*few + 1) * Limit; gap == 1 && len(f.items) > most {
			t.Errorf("seed %d: %d items kept, want %d at most", seed, len(f.items), most)
		}
	}
}

// shown is the IDs of a feed.
func shown(items []Item, unread, flagged, one int64, public bool, kind int) []int64 {
	var ids []int64
	for _, i := range items {
		of := []bool{i.Repo == one, i.Org == one, i.ActorID == one, true}[kind]
		if of && i.Repo != unread && i.ActorID != flagged && (i.Public || !public) && len(ids) < Limit {
			ids = append(ids, i.ID)
		}
	}
	return ids
}
