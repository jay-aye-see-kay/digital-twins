package rng_test

import (
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

func draw(s *rng.Source, n int) []uint64 {
	out := make([]uint64, n)
	for i := range out {
		out[i] = s.Uint64()
	}
	return out
}

func TestSameSeedSameStream(t *testing.T) {
	a, b := draw(rng.New(42), 20), draw(rng.New(42), 20)
	if !slices.Equal(a, b) {
		t.Fatalf("streams differ:\n%v\n%v", a, b)
	}
	if slices.Equal(a, draw(rng.New(43), 20)) {
		t.Fatal("different seeds gave the same stream")
	}
	if rng.New(42).Seed() != 42 {
		t.Fatal("Seed does not return the seed")
	}
}

func TestIntNAndShuffleRepeat(t *testing.T) {
	run := func() ([]int, []int) {
		s := rng.New(7)
		ns := make([]int, 0, 10)
		for range 10 {
			n := s.IntN(100)
			if n < 0 || n >= 100 {
				t.Fatalf("IntN(100) = %d", n)
			}
			ns = append(ns, n)
		}
		xs := []int{1, 2, 3, 4, 5, 6, 7, 8}
		s.Shuffle(len(xs), func(i, j int) { xs[i], xs[j] = xs[j], xs[i] })
		return ns, xs
	}
	n1, x1 := run()
	n2, x2 := run()
	if !slices.Equal(n1, n2) || !slices.Equal(x1, x2) {
		t.Fatal("a second source of the same seed differed")
	}
}

func TestForkIsIndependentOfTheParentsDraws(t *testing.T) {
	fresh := rng.New(1)
	used := rng.New(1)
	draw(used, 50) // drawing from the parent must not shift a fork

	if !slices.Equal(draw(fresh.Fork("orgs"), 10), draw(used.Fork("orgs"), 10)) {
		t.Fatal("a fork depends on the parent's draws")
	}
	if slices.Equal(draw(fresh.Fork("orgs"), 10), draw(fresh.Fork("prs"), 10)) {
		t.Fatal("forks with different names share a stream")
	}
}

// A change to the stream would silently change every seeded world, so the
// first values for a story are pinned.
func TestStreamIsPinned(t *testing.T) {
	got := draw(rng.New(1), 3)
	want := []uint64{0x8707a01d6329783f, 0x7df1bd4a477b564, 0xaef8fc52ab960cb2}
	if !slices.Equal(got, want) {
		t.Fatalf("stream for seed 1 = %#v", got)
	}
}
