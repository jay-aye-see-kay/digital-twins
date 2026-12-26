package control

import (
	"net/http"
	"strings"
	"time"

	"github.com/opencontainers/go-digest"
)

// BlobPath is where one blob is, its digest following
// (docs/packages.md#the-blob-store).
const BlobPath = "/_twin/blobs/"

type blobJSON struct {
	Digest digest.Digest `json:"digest"`
	Size   int64         `json:"size"`
	Inline bool          `json:"inline"`
}

// blobs lists what the log names, so a harness knows what to move with it.
func (c *control) blobs(w http.ResponseWriter, _ *http.Request) {
	refs, err := c.twin.NamedBlobs()
	if err != nil {
		Fail(w, err)
		return
	}
	out := make([]blobJSON, 0, len(refs))
	for _, r := range refs {
		out = append(out, blobJSON{Digest: r.Digest, Size: r.Size, Inline: r.Inline()})
	}
	WriteJSON(w, http.StatusOK, struct {
		Blobs []blobJSON `json:"blobs"`
	}{out})
}

func requestDigest(r *http.Request) digest.Digest {
	return digest.Digest(strings.TrimPrefix(r.URL.Path, BlobPath))
}

// getBlob streams a blob out, or a Range of it. The twin isn't locked.
func (c *control) getBlob(w http.ResponseWriter, r *http.Request) {
	store, err := c.twin.Blobs()
	if err != nil {
		Fail(w, err)
		return
	}
	d := requestDigest(r)
	f, err := store.Open(d)
	if err != nil {
		Fail(w, err)
		return
	}
	defer f.Close() //nolint:errcheck // a read-only file
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("ETag", `"`+d.String()+`"`)
	http.ServeContent(w, r, "", time.Time{}, f)
}

// putBlob streams a blob in, of any size. The twin isn't locked.
func (c *control) putBlob(w http.ResponseWriter, r *http.Request) {
	store, err := c.twin.Blobs()
	if err != nil {
		Fail(w, err)
		return
	}
	d := requestDigest(r)
	if err := store.Put(d, r.ContentLength, r.Body); err != nil {
		Fail(w, err)
		return
	}
	size, err := store.Stat(d)
	if err != nil {
		Fail(w, err)
		return
	}
	WriteJSON(w, http.StatusCreated, struct {
		Digest digest.Digest `json:"digest"`
		Size   int64         `json:"size"`
	}{d, size})
}
