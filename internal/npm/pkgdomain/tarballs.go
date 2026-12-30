package pkgdomain

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
)

// maxUnpacked is what a tarball may come to once unpacked: the twin's own bound, so that a
// small file can't keep it busy for ever.
const maxUnpacked = 4 << 30

// Tarballs are what the tarballs of publishes have in them. A publish names the bytes alone, so
// what follows from them (how many files, their size) is worked out here, once for each
// digest: before the twin is held, for one that is being published, and as a seed is
// done for the rest. It is safe for concurrent use.
type Tarballs struct {
	from blob.Source

	mu   sync.Mutex
	read map[digest.Digest]npmdoc.Contents
}

// NewTarballs reads tarballs from a source: the twin's store, or blob.InlineOnly.
func NewTarballs(from blob.Source) *Tarballs {
	return &Tarballs{from: from, read: map[digest.Digest]npmdoc.Contents{}}
}

// Read is what a tarball has in it. The error is ErrTarball for one that npm's client
// couldn't unpack, eventlog.ErrReference for one that isn't there, or the store's own.
func (t *Tarballs) Read(r blob.Ref) (npmdoc.Contents, error) {
	if err := t.from.Check(r); errors.Is(err, blob.ErrMissing) {
		return npmdoc.Contents{}, fmt.Errorf("%w: %w", eventlog.ErrReference, err)
	} else if errors.Is(err, blob.ErrStore) {
		return npmdoc.Contents{}, err //nolint:wrapcheck // it says what it is
	} else if err != nil {
		return npmdoc.Contents{}, fmt.Errorf("%w: %w", eventlog.ErrInvalid, err)
	}
	t.mu.Lock()
	c, known := t.read[r.Digest]
	t.mu.Unlock()
	if known {
		return c, nil
	}
	in, err := t.open(r)
	if err != nil {
		return npmdoc.Contents{}, err
	}
	defer in.Close() //nolint:errcheck // it is only read
	c, refused := npmdoc.ReadTarball(in, maxUnpacked)
	if refused != nil {
		return npmdoc.Contents{}, tarballRefusal(*refused)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.read[r.Digest] = c
	return c, nil
}

func (t *Tarballs) open(r blob.Ref) (io.ReadCloser, error) {
	if store, ok := t.from.(interface {
		Open(d digest.Digest) (*os.File, error)
	}); ok && !r.Inline() {
		return store.Open(r.Digest) //nolint:wrapcheck // it says what it is
	}
	data, err := t.from.Bytes(r)
	if err != nil {
		return nil, err //nolint:wrapcheck // likewise
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func tarballRefusal(r npmdoc.TarballRefusal) error {
	switch r.Reason {
	case npmdoc.TarballNotGzip:
		return fmt.Errorf("%w: %w: it isn't gzip: %w", eventlog.ErrInvalid, ErrTarball, r.Err)
	case npmdoc.TarballNotTar:
		return fmt.Errorf("%w: %w: it isn't a tar: %w", eventlog.ErrInvalid, ErrTarball, r.Err)
	case npmdoc.TarballUnpacked:
		return fmt.Errorf("%w: %w: a tarball of over %d bytes unpacked", eventlog.ErrInvalid, ErrNotImplemented, int64(maxUnpacked))
	case npmdoc.TarballStream:
	}
	return fmt.Errorf("%w: a tarball: %w", blob.ErrStore, r.Err)
}
