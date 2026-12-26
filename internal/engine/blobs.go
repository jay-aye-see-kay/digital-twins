package engine

import (
	"errors"
	"fmt"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// ErrNoBlobs means the twin was made without a blob store (Config.Blobs).
var ErrNoBlobs = errors.New("not implemented: the twin was made without a blob store")

// Blobs is the store of the bytes the log names by digest, or ErrNoBlobs. Every
// blob a recorded event names is in it, an inline one too. Unlike the rest of
// the twin it is used outside Exclusive: never stream a blob inside.
func (s *Shell) Blobs() (*blob.Store, error) {
	if s.blobs == nil {
		return nil, ErrNoBlobs
	}
	return s.blobs, nil
}

// NamedBlobs lists the blobs the log names, recorded events then scheduled, each
// once, where it is first named: with Save, all it takes to move a world.
func (s *Shell) NamedBlobs() ([]blob.Ref, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.healthy(); err != nil {
		return nil, err
	}
	return namedBlobs(s.log.Events(), s.log.Pending()), nil
}

func namedBlobs(logs ...[]eventlog.Event) []blob.Ref {
	refs := []blob.Ref{}
	seen := map[digest.Digest]bool{}
	for _, events := range logs {
		for _, ev := range events {
			n, ok := ev.Payload.(blob.Namer)
			if !ok {
				continue
			}
			for _, r := range n.Blobs() {
				if !seen[r.Digest] {
					seen[r.Digest] = true
					refs = append(refs, r)
				}
			}
		}
	}
	return refs
}

// keeper stores the inline blobs of each event, and a document on offer
// (blob.Store.Offer), before the projection sees it, so that whoever reads a blob need not know which kind it is.
type keeper struct{ store *blob.Store }

// Observe implements eventlog.Observer.
func (k keeper) Observe(ev eventlog.Event) error {
	n, ok := ev.Payload.(blob.Namer)
	if !ok {
		return nil
	}
	for _, r := range n.Blobs() {
		if err := k.store.Keep(r); err != nil {
			return fmt.Errorf("keep an event's blob: %w", err)
		}
	}
	return nil
}
