// Package blobtest makes large blobs for tests that measure memory.
package blobtest

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"testing"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// LargeSize is how large a blob a test of memory streams: 1 GiB, or 64 MiB with
// -short, or as many GiB as TWIN_BLOB_GIB says, which can be more than memory
// holds. 10 is the largest layer GitHub takes. It is written to disk.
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
	return 1 << 30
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
