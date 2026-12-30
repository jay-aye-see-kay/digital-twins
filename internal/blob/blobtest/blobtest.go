// Package blobtest has a state for tests of who stores blobs, and large ones for tests that
// measure memory.
package blobtest

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// LargeSize is how large a blob a test of memory streams: 256 MiB, or 64 MiB with
// -short, or as many GiB as TWIN_BLOB_GIB says, which can be more than memory
// holds once a state can be on disk (tasks/ready/410-snapshots.md). 10 is the largest layer GitHub takes.
func LargeSize(t *testing.T) int64 {
	t.Helper()
	if gib := os.Getenv("TWIN_BLOB_GIB"); gib != "" {
		n, err := strconv.ParseInt(gib, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return n << 30
	}
	if testing.Short() {
		return 64 << 20
	}
	return 256 << 20
}

// Pattern is a stream of bytes that takes no room: blocks of noise, each with
// its number. Read it to send it, or write to it to check what came back.
type Pattern struct {
	block     []byte
	off, size int64
}

// NewPattern is a pattern of that many bytes.
func NewPattern(size int64) *Pattern {
	p := &Pattern{block: make([]byte, 64<<10), size: size}
	r := rng.New(1)
	for i := 0; i < len(p.block); i += 8 {
		binary.LittleEndian.PutUint64(p.block[i:], r.Uint64())
	}
	return p
}

// rest is what follows of the current block.
func (p *Pattern) rest() []byte {
	n := int64(len(p.block))
	binary.LittleEndian.PutUint64(p.block, uint64(p.off/n)) //nolint:gosec // G115: an offset isn't negative
	from := p.off % n
	return p.block[from:min(n, from+p.size-p.off)]
}

// Read implements io.Reader.
func (p *Pattern) Read(b []byte) (int, error) {
	if p.off == p.size {
		return 0, io.EOF
	}
	n := copy(b, p.rest())
	p.off += int64(n)
	return n, nil
}

var errPattern = errors.New("not the pattern's bytes")

// Write implements io.Writer, and fails on what isn't the pattern's next bytes.
func (p *Pattern) Write(b []byte) (int, error) {
	written := 0
	for len(b) > 0 {
		want := p.rest()
		n := min(len(want), len(b))
		if n == 0 || !bytes.Equal(b[:n], want[:n]) {
			return written, fmt.Errorf("%w: at %d", errPattern, p.off)
		}
		p.off += int64(n)
		written += n
		b = b[n:]
	}
	return written, nil
}

// PatternDigest is the digest of a pattern of that many bytes.
func PatternDigest(t *testing.T, size int64) digest.Digest {
	t.Helper()
	d, err := digest.FromReader(NewPattern(size))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// State is a state with blobs and nothing else, for as long as a test.
type State struct {
	blob.Store

	tb    testing.TB
	mu    sync.Mutex
	state *projection.Projection
}

// New is an empty one.
func New(tb testing.TB) *State {
	tb.Helper()
	p, err := projection.New(projection.Module{Name: "blobs", Schema: blob.Tables()})
	if err != nil {
		tb.Fatal(err)
	}
	p.Bind(func() time.Time { return time.Time{} })
	tb.Cleanup(func() {
		if err := p.Close(); err != nil {
			tb.Error(err)
		}
	})
	s := &State{tb: tb, state: p}
	s.Store = blob.NewStore(func(ask func(db projection.DB) error) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		return p.Ask(tb.Context(), ask) //nolint:wrapcheck // for the test to see
	}, s.Change)
	return s
}

// Change does something to the state as one transaction.
func (s *State) Change(fn func(tx projection.Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.Atomically(fn) //nolint:wrapcheck // for the test to see
}

// Keep has a write name these.
func (s *State) Keep(refs ...blob.Ref) error {
	return s.Change(func(tx projection.Tx) error {
		for _, r := range refs {
			if err := blob.Keep(tx, r); err != nil {
				return err //nolint:wrapcheck // for the test to see
			}
		}
		return nil
	})
}

// Count is how many blobs there are, whole or not.
func (s *State) Count() (n int) {
	s.tb.Helper()
	if err := s.Source(func(db projection.DB) error { n = Count(db); return nil }); err != nil {
		s.tb.Fatal(err)
	}
	return n
}

// Count is how many blobs a state has, whole or not.
func Count(db projection.DB) (n int) {
	db.Get(`SELECT count(*) FROM blobs`, nil, &n)
	return n
}

// Peak is how much more of Go's heap was in use at once while do ran than before it. The rows
// of a state in memory are SQLite's, and not in it. A test that asks isn't parallel, as one
// beside it would be measured too.
func Peak(do func()) uint64 {
	defer debug.SetGCPercent(debug.SetGCPercent(10))
	inUse := func() uint64 {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	runtime.GC()
	before, peak := inUse(), uint64(0)
	done, over := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(over)
		for {
			peak = max(peak, inUse())
			select {
			case <-done:
				return
			default:
				time.Sleep(time.Millisecond) //nolint:forbidigo // it samples the process, which is real
			}
		}
	}()
	do()
	close(done)
	<-over
	return peak - min(peak, before)
}
