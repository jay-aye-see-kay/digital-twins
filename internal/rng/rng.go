// Package rng is the twin's seeded random source, the only package allowed to
// use a random number generator (the lint rules ban math/rand and crypto/rand
// elsewhere). Anything that needs randomness takes a *Source as a parameter,
// so the same script and seed give the same run.
//
// The generator is PCG, whose output Go promises not to change. A Source is
// not safe for concurrent use.
package rng

import (
	"fmt"
	"hash/fnv"
	"math/rand/v2"
)

// Source is a deterministic stream of random numbers.
type Source struct {
	seed uint64
	pcg  *rand.PCG
	r    *rand.Rand
}

// New returns a source that gives the same stream for the same seed.
func New(seed uint64) *Source {
	pcg := rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)
	//nolint:gosec // G404: the twin wants a reproducible stream, not a secure one.
	return &Source{seed: seed, pcg: pcg, r: rand.New(pcg)}
}

// Position is how far the stream was drawn from, for GoOn.
func (s *Source) Position() []byte {
	at, err := s.pcg.MarshalBinary()
	if err != nil {
		panic(err) // it never is
	}
	return at
}

// GoOn moves the stream to a Position. An error means it isn't one.
func (s *Source) GoOn(position []byte) error {
	if err := s.pcg.UnmarshalBinary(position); err != nil {
		return fmt.Errorf("a stream's position: %w", err)
	}
	return nil
}

// Seed is the seed the source was made from, to print with a failing run.
func (s *Source) Seed() uint64 { return s.seed }

// Uint64 returns the next 64 random bits.
func (s *Source) Uint64() uint64 { return s.r.Uint64() }

// IntN returns a number in [0, n). It panics if n <= 0, like math/rand/v2.
func (s *Source) IntN(n int) int { return s.r.IntN(n) }

// Shuffle reorders n items with swap, like math/rand/v2's Shuffle.
func (s *Source) Shuffle(n int, swap func(i, j int)) { s.r.Shuffle(n, swap) }

// Fork returns an independent source for a named part of the twin, derived
// from this source's seed and the name only. It doesn't draw from this
// source, so adding randomness to one part doesn't change another's stream.
func (s *Source) Fork(name string) *Source {
	h := fnv.New64a()
	_, _ = h.Write([]byte(name)) // a hash's Write never fails
	return New(s.seed ^ h.Sum64())
}
