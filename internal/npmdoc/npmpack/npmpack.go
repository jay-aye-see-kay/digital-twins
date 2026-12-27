// Package npmpack makes small npm packages, as npm's client packs them, for
// stories and tests (docs/packages.md#seeding). A tarball is a function of what is
// asked for: every file in one has npm's own fixed date, and its gzip stores the
// bytes as they are, so its hashes are the same on every machine and in every run.
package npmpack

import (
	"archive/tar"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
)

// Modified is when every file last changed: the date `npm pack` gives them.
func Modified() time.Time { return time.Date(1985, time.October, 26, 8, 15, 0, 0, time.UTC) }

// File is a file of a package, its path from the package's root.
type File struct{ Path, Content string }

// Package is a version to publish.
type Package struct {
	// Name is with its scope, if it has one: "@acme/web".
	Name, Version string
	// Fields are the package.json's after its name and version, in order.
	Fields []npmdoc.Member
	// Readme is its README.md, which npm's client puts in the manifest too, or "".
	Readme string
	// Files are beside the package.json.
	Files []File
}

// Packed is a package as a publish has it.
type Packed struct {
	// Manifest is what npm's client sends of the package.json: with _id and dist.
	Manifest json.RawMessage
	Tarball  []byte
}

// Pack makes the package's tarball and manifest. registry is the address the
// tarball is said to be under, which npm's client makes up: a registry serves its
// own.
func (p Package) Pack(registry string) (Packed, error) {
	fields := append([]npmdoc.Member{{Key: "name", Value: p.Name}, {Key: "version", Value: p.Version}}, p.Fields...)
	packageJSON, err := object(fields)
	if err != nil {
		return Packed{}, err
	}
	files := []File{{"package.json", string(packageJSON) + "\n"}}
	if p.Readme != "" {
		files = append(files, File{"README.md", p.Readme})
		fields = append(fields, npmdoc.Member{Key: "readme", Value: p.Readme}, npmdoc.Member{Key: "readmeFilename", Value: "README.md"})
	}
	data, err := Tarball(append(files, p.Files...)...)
	if err != nil {
		return Packed{}, err
	}
	h := npmdoc.NewDistHash()
	_, _ = h.Write(data)
	dist := h.Dist()
	manifest, err := object(append(
		fields,
		npmdoc.Member{Key: "_id", Value: p.Name + "@" + p.Version},
		npmdoc.Member{Key: "dist", Value: struct {
			Integrity string `json:"integrity"`
			Shasum    string `json:"shasum"`
			Tarball   string `json:"tarball"`
		}{dist.Integrity, dist.Shasum, fmt.Sprintf("%s/%s/-/%s-%s.tgz", registry, p.Name, p.Name, p.Version)}},
	))
	if err != nil {
		return Packed{}, err
	}
	return Packed{Manifest: manifest, Tarball: data}, nil
}

// object is a JSON object of the fields in their order.
func object(fields []npmdoc.Member) ([]byte, error) {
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
