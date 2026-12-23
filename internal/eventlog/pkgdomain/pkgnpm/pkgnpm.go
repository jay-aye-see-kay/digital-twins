// Package pkgnpm makes small npm packages, as the publish of each, for stories
// and tests (docs/packages.md#seeding). A tarball is a function of what is asked
// for: every file in one has npm's own fixed date, and its gzip stores the bytes
// as they are, so its hashes are the same on every machine and in every run.
package pkgnpm

import (
	"archive/tar"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
)

// Modified is when every file last changed: the date `npm pack` gives them.
func Modified() time.Time { return time.Date(1985, time.October, 26, 8, 15, 0, 0, time.UTC) }

// Field is a member of a package.json.
type Field struct {
	Key   string
	Value any
}

// File is a file of a package, its path from the package's root.
type File struct{ Path, Content string }

// Package is a version to publish.
type Package struct {
	// Name is with its scope: "@acme/web".
	Name, Version string
	// Fields are the package.json's after its name and version, in order.
	Fields []Field
	// Files are beside the package.json.
	Files []File
}

// Publish is the publish of the package, as npm's client sends one, with the
// dist-tags given.
func (p Package) Publish(tags ...string) (pkgdomain.NPMVersionPublished, error) {
	fields := append([]Field{{"name", p.Name}, {"version", p.Version}}, p.Fields...)
	packageJSON, err := object(fields)
	if err != nil {
		return pkgdomain.NPMVersionPublished{}, err
	}
	data, err := Tarball(append([]File{{"package.json", string(packageJSON) + "\n"}}, p.Files...)...)
	if err != nil {
		return pkgdomain.NPMVersionPublished{}, err
	}
	h := pkgdomain.NewDistHash()
	_, _ = h.Write(data)
	dist := h.Dist()
	manifest, err := object(append(
		fields,
		Field{"_id", p.Name + "@" + p.Version},
		Field{"dist", struct {
			Integrity string `json:"integrity"`
			Shasum    string `json:"shasum"`
			// The client makes it up: the registry serves its own.
			Tarball string `json:"tarball"`
		}{dist.Integrity, dist.Shasum, fmt.Sprintf("http://npm.pkg.github.com/%s/-/%s-%s.tgz", p.Name, p.Name, p.Version)}},
	))
	if err != nil {
		return pkgdomain.NPMVersionPublished{}, err
	}
	return pkgdomain.NPMVersionPublished{Package: p.Name, Version: p.Version, Manifest: manifest, Tags: tags, Tarball: blob.NewRef(data)}, nil
}

// object is a JSON object of the fields in their order.
func object(fields []Field) ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, f := range fields {
		if i > 0 {
			b.WriteByte(',')
		}
		key, err := json.Marshal(f.Key)
		if err != nil {
			return nil, fmt.Errorf("package.json: %w", err)
		}
		value, err := json.Marshal(f.Value)
		if err != nil {
			return nil, fmt.Errorf("package.json's %s: %w", f.Key, err)
		}
		b.Write(key)
		b.WriteByte(':')
		b.Write(value)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// Tarball is a gzipped tar of the files, under package/ as npm has them.
func Tarball(files ...File) ([]byte, error) {
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, f := range files {
		if err := w.WriteHeader(&tar.Header{
			Typeflag: tar.TypeReg, Name: "package/" + strings.TrimPrefix(f.Path, "/"), Size: int64(len(f.Content)), Mode: 0o644,
			ModTime: Modified(), Format: tar.FormatUSTAR,
		}); err != nil {
			return nil, fmt.Errorf("tarball with %q: %w", f.Path, err)
		}
		if _, err := w.Write([]byte(f.Content)); err != nil {
			return nil, fmt.Errorf("tarball with %q: %w", f.Path, err)
		}
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("tarball: %w", err)
	}
	return stored(b.Bytes()), nil
}

// stored is the data as gzip (RFC 1952) with no compression: DEFLATE's stored
// blocks (RFC 1951, 3.2.4). It is written here and not by compress/gzip, whose
// output may change between versions of Go, and a tarball's hashes with it.
func stored(data []byte) []byte {
	const (
		maxBlock  = 1<<16 - 1
		unknownOS = 255
	)
	// The magic number, DEFLATE, no flags, no time, no extra flags.
	out := []byte{0x1f, 0x8b, 8, 0, 0, 0, 0, 0, 0, unknownOS}
	for rest := data; ; {
		block := rest[:min(len(rest), maxBlock)]
		rest = rest[len(block):]
		var final byte
		if len(rest) == 0 {
			final = 1
		}
		size := uint16(len(block)) //nolint:gosec // G115: maxBlock at most
		out = append(out, final)
		out = binary.LittleEndian.AppendUint16(out, size)
		out = binary.LittleEndian.AppendUint16(out, ^size)
		out = append(out, block...)
		if final == 1 {
			break
		}
	}
	out = binary.LittleEndian.AppendUint32(out, crc32.ChecksumIEEE(data))
	return binary.LittleEndian.AppendUint32(out, uint32(len(data))) //nolint:gosec // G115: RFC 1952 has it modulo 2^32
}
