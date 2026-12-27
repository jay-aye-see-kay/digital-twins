package npmdoc_test

import (
	"bytes"
	"crypto/md5" //nolint:gosec // G501: a registry's ETag
	"encoding/hex"
	"errors"
	"io"
	"testing"
	"testing/iotest"

	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmpack"
)

func TestReadTarball(t *testing.T) {
	t.Parallel()
	data, err := npmpack.Tarball(npmpack.File{Path: "package.json", Content: "{}"}, npmpack.File{Path: "lib/npm-shrinkwrap.json", Content: "12345"})
	if err != nil {
		t.Fatal(err)
	}
	locked, err := npmpack.Tarball(npmpack.File{Path: "npm-shrinkwrap.json", Content: "{}"})
	if err != nil {
		t.Fatal(err)
	}
	hash := func(data []byte) (npmdoc.Dist, string) {
		h, sum := npmdoc.NewDistHash(), md5.Sum(data) //nolint:gosec // G401: likewise
		_, _ = h.Write(data)
		return h.Dist(), hex.EncodeToString(sum[:])
	}
	for name, c := range map[string]struct {
		data []byte
		want npmdoc.Contents
	}{
		"two files, one in a folder":       {data, npmdoc.Contents{Files: 2, Unpacked: 7}},
		"a shrinkwrap":                     {locked, npmdoc.Contents{Files: 1, Unpacked: 2, Shrinkwrap: true}},
		"one byte at a time gives as much": {data, npmdoc.Contents{Files: 2, Unpacked: 7}},
	} {
		c.want.Dist, c.want.MD5 = hash(c.data)
		got, refused := npmdoc.ReadTarball(iotest.OneByteReader(bytes.NewReader(c.data)), 7)
		if refused != nil || got != c.want {
			t.Errorf("%s: %+v, %+v, want %+v", name, got, refused, c.want)
		}
	}
	for name, c := range map[string]struct {
		in   io.Reader
		most int64
		want npmdoc.TarballReason
	}{
		"nothing":             {bytes.NewReader(nil), 7, npmdoc.TarballNotGzip},
		"a text":              {bytes.NewReader([]byte("package")), 7, npmdoc.TarballNotGzip},
		"half of it":          {bytes.NewReader(data[:len(data)/2]), 7, npmdoc.TarballNotTar},
		"another end":         {bytes.NewReader(append(bytes.Clone(data[:len(data)-8]), make([]byte, 8)...)), 7, npmdoc.TarballNotGzip},
		"something after it":  {bytes.NewReader(append(bytes.Clone(data), 'x')), 7, npmdoc.TarballNotGzip},
		"over the most":       {bytes.NewReader(data), 6, npmdoc.TarballUnpacked},
		"a stream that fails": {io.MultiReader(bytes.NewReader(data[:20]), iotest.ErrReader(io.ErrClosedPipe)), 7, npmdoc.TarballStream},
	} {
		if _, refused := npmdoc.ReadTarball(c.in, c.most); refused == nil || refused.Reason != c.want || c.want == npmdoc.TarballStream && !errors.Is(refused.Err, io.ErrClosedPipe) {
			t.Errorf("%s: %+v, want %s", name, refused, c.want)
		}
	}
}
