package npmdoc

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"crypto/md5" //nolint:gosec // G501: a registry's ETag of a tarball is its MD5
	"encoding/hex"
	"errors"
	"io"
	"strings"
)

// TarballReason is why a tarball can't be read.
type TarballReason string

const (
	// TarballNotGzip isn't gzip, or not to its end.
	TarballNotGzip TarballReason = "not-gzip"
	// TarballNotTar isn't a tar inside its gzip.
	TarballNotTar TarballReason = "not-tar"
	// TarballUnpacked is over the size asked for once it is unpacked.
	TarballUnpacked TarballReason = "unpacked-too-large"
	// TarballStream failed as it was read, with Err.
	TarballStream TarballReason = "stream"
)

// TarballRefusal is one reason.
type TarballRefusal struct {
	Reason TarballReason
	Err    error
}

// Contents is what a registry works out from a tarball.
type Contents struct {
	Dist
	// MD5 is of its bytes, in hexadecimal.
	MD5 string
	// Files is how many it has, and Unpacked their size (npm's description of dist:
	// "the number of files in the tarball, folder excluded").
	Files, Unpacked int64
	// Shrinkwrap is whether it has an npm-shrinkwrap.json at its root.
	Shrinkwrap bool
}

// tally hashes and counts what it reads, and keeps a failure of the stream's own apart
// from what gzip and tar make of its bytes.
type tally struct {
	in     io.Reader
	to     io.Writer
	failed error
}

// Read implements io.Reader.
func (t *tally) Read(p []byte) (int, error) {
	n, err := t.in.Read(p)
	_, _ = t.to.Write(p[:n]) // hashes, which never fail
	if err != nil && !errors.Is(err, io.EOF) {
		t.failed = err
	}
	return n, err //nolint:wrapcheck // the stream's own, for gzip to see
}

// ReadTarball reads all of a tarball, holding none of it. unpacked is the most that its
// files may come to.
func ReadTarball(in io.Reader, unpacked int64) (Contents, *TarballRefusal) {
	dist, sum := NewDistHash(), md5.New() //nolint:gosec // G401: as above
	source := &tally{in: in, to: io.MultiWriter(dist, sum)}
	refuse := func(reason TarballReason, err error) (Contents, *TarballRefusal) {
		if source.failed != nil {
			return Contents{}, &TarballRefusal{Reason: TarballStream, Err: source.failed}
		}
		return Contents{}, &TarballRefusal{Reason: reason, Err: err}
	}
	buffered := bufio.NewReaderSize(source, 64<<10)
	z, err := gzip.NewReader(buffered)
	if err != nil {
		return refuse(TarballNotGzip, err)
	}
	var c Contents
	// One byte more than is allowed tells a tarball that is too large, headers and all.
	bounded := &io.LimitedReader{R: z, N: unpacked + unpacked/8 + 1<<20}
	files := tar.NewReader(bounded)
	for {
		h, err := files.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if bounded.N <= 0 {
				return refuse(TarballUnpacked, nil)
			}
			return refuse(TarballNotTar, err)
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		c.Files++
		c.Unpacked += h.Size
		if c.Unpacked > unpacked {
			return refuse(TarballUnpacked, nil)
		}
		// npm's client takes the first folder off each path, whatever it is called.
		if _, path, _ := strings.Cut(strings.TrimPrefix(h.Name, "./"), "/"); path == "npm-shrinkwrap.json" {
			c.Shrinkwrap = true
		}
	}
	// What follows the tar's end is padding, and what follows the gzip's is hashed too.
	if _, err := io.Copy(io.Discard, bounded); err != nil {
		return refuse(TarballNotGzip, err)
	}
	if bounded.N <= 0 {
		return refuse(TarballUnpacked, nil)
	}
	if _, err := io.Copy(io.Discard, buffered); err != nil {
		return refuse(TarballNotGzip, err)
	}
	c.Dist, c.MD5 = dist.Dist(), hex.EncodeToString(sum.Sum(nil))
	return c, nil
}
