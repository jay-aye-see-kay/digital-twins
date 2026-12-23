package npm

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
)

// A publish is one JSON document, with the tarball in it as base64
// (libnpmpublish). It is read as a stream: the tarball is decoded into the blob
// store as it comes, wherever in the document it is, and only the rest is held.

// maxRest is the most of a publish that isn't its tarball: a manifest, with room
// for what goes round it.
const maxRest = pkgdomain.MaxDocument + 64<<10

var (
	// ErrBody means the body isn't a publish: not JSON, not in a publish's shape,
	// or saying two things of its tarball.
	ErrBody = errors.New("not an npm publish")
	// errSyntax ends the reading of what can't be JSON.
	errSyntax = fmt.Errorf("%w: malformed JSON", ErrBody)
)

// Publish is what a publish's body says, whose tarball is in the blob store.
type Publish struct {
	// Name is the package's, with its scope.
	Name    string
	Version string
	// Manifest is the version's, as sent.
	Manifest json.RawMessage
	// Tags are the dist-tags, in byte order.
	Tags []string
	// Tarball is its bytes, which have been checked against the manifest's dist.
	Tarball blob.Ref
	// Members are all of the document's but _attachments, as sent: access is one.
	Members map[string]json.RawMessage
}

// Event is the publish as the log has it.
func (p Publish) Event() pkgdomain.NPMVersionPublished {
	return pkgdomain.NPMVersionPublished{Package: p.Name, Version: p.Version, Manifest: p.Manifest, Tags: p.Tags, Tarball: p.Tarball}
}

// ReadPublish reads the body of a publish to the package that its URL names,
// sending its tarball to the store. It holds
// what isn't the tarball, a little over pkgdomain.MaxDocument at most, so call it
// without the twin's lock. Unless it returns no error the store is as it was.
//
// The error is ErrBody; blob.ErrCut, if reading failed; blob.ErrStore;
// pkgdomain.ErrTooLarge; pkgdomain.ErrManifest, for a manifest that isn't its
// version's or its tarball's; or pkgdomain.ErrDeclined, for what the twin doesn't
// take, such as a body with no tarball (npm deprecate and unpublish, K15).
func ReadPublish(r io.Reader, store *blob.Store, to pkgdomain.Name) (Publish, error) {
	b := &bodyReader{in: bufio.NewReaderSize(r, 64<<10), store: store}
	defer b.cancel()
	if err := b.document(); err != nil {
		return Publish{}, err
	}
	return b.publish(to)
}

// bodyReader copies a document to rest as it reads it, but for the tarball.
type bodyReader struct {
	in    *bufio.Reader
	store *blob.Store
	rest  bytes.Buffer

	tarball *blob.Upload // nil until there is one
	dist    pkgdomain.Dist
}

func (b *bodyReader) cancel() {
	if b.tarball != nil {
		b.tarball.Cancel()
	}
}

func declined(format string, args ...any) error {
	return fmt.Errorf("%w: %w", pkgdomain.ErrDeclined, fmt.Errorf(format, args...)) //nolint:err113 // the reason, beside its sentinel
}

// publish makes sense of what document read.
func (b *bodyReader) publish(to pkgdomain.Name) (Publish, error) {
	var out Publish
	if err := json.Unmarshal(b.rest.Bytes(), &out.Members); err != nil {
		return out, fmt.Errorf("%w: %w", ErrBody, err)
	}
	var attachments map[string]struct {
		Length *int64 `json:"length"`
	}
	if err := member(out.Members, "_attachments", &attachments); err != nil {
		return out, err
	}
	delete(out.Members, "_attachments")
	switch {
	case len(attachments) > 1:
		return out, declined("a publish with %d attachments, as with provenance", len(attachments))
	case b.tarball == nil:
		return out, declined("an npm document with no tarball, as deprecate and unpublish send (K15)")
	}
	for _, a := range attachments {
		if a.Length != nil && *a.Length != b.tarball.Size() {
			return out, fmt.Errorf("%w: its tarball is %d bytes, and its length says %d", ErrBody, b.tarball.Size(), *a.Length)
		}
	}
	var (
		versions map[string]json.RawMessage
		tags     map[string]string
	)
	if err := errors.Join(member(out.Members, "name", &out.Name), member(out.Members, "versions", &versions), member(out.Members, "dist-tags", &tags)); err != nil {
		return out, err
	}
	if len(versions) != 1 {
		return out, declined("a publish of %d versions at once", len(versions))
	}
	for out.Version, out.Manifest = range versions { // the one
	}
	out.Tags = slices.Sorted(maps.Keys(tags))
	for _, tag := range out.Tags {
		if tags[tag] != out.Version {
			return out, declined("a publish of version %s that puts the tag %s on %s", out.Version, tag, tags[tag])
		}
	}
	contents, err := pkgdomain.ReadNPM(out.Name, out.Version, out.Manifest)
	if err != nil {
		return out, fmt.Errorf("npm publish: %w", err)
	}
	if out.Name != to.String() {
		return out, fmt.Errorf("%w of %s: it is of %s", ErrBody, to, out.Name)
	}
	if err := contents.Dist.Check(b.dist); err != nil {
		return out, fmt.Errorf("npm publish: %w", err)
	}
	digest := b.tarball.Digest()
	if err := b.tarball.Commit(digest); err != nil {
		return out, fmt.Errorf("npm publish: %w", err)
	}
	if out.Tarball, err = b.store.Ref(digest); err != nil {
		return out, fmt.Errorf("npm publish: %w", err)
	}
	return out, nil
}

// member reads a member of the document into a value, which it leaves as it is if
// there is none.
func member(all map[string]json.RawMessage, key string, into any) error {
	raw, ok := all[key]
	if !ok {
		return nil
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("%w: its %s: %w", ErrBody, key, err)
	}
	return nil
}

// document reads the whole body. It finds the tarball, at _attachments.*.data, by
// the structure alone; that the rest is well formed is publish's to check, as
// every byte of it is copied.
func (b *bodyReader) document() error {
	err := b.object(func(key string) error {
		if key != "_attachments" {
			return b.value()
		}
		return b.object(func(string) error {
			return b.object(func(key string) error {
				if key != "data" {
					return b.value()
				}
				return b.data()
			})
		})
	})
	if err != nil {
		return err
	}
	switch _, err := b.peek(); {
	case errors.Is(err, io.EOF):
		return nil
	case err != nil:
		return err
	}
	return fmt.Errorf("%w: something after the document", ErrBody)
}

// next takes a byte. A body that ends there is malformed.
func (b *bodyReader) next() (byte, error) {
	c, err := b.in.ReadByte()
	switch {
	case errors.Is(err, io.EOF):
		return 0, fmt.Errorf("%w: it ends too soon", ErrBody)
	case err != nil:
		return 0, fmt.Errorf("%w: npm publish: %w", blob.ErrCut, err)
	}
	return c, nil
}

// keep copies a byte to the rest.
func (b *bodyReader) keep(c byte) error {
	if b.rest.Len() >= maxRest {
		return declined("a publish of over %d bytes beside its tarball", maxRest)
	}
	return b.rest.WriteByte(c) //nolint:wrapcheck // a buffer's never fails
}

// peek skips white space, and is the byte after it, still to be read. The error at
// the body's end is io.EOF.
func (b *bodyReader) peek() (byte, error) {
	for {
		c, err := b.in.ReadByte()
		switch {
		case errors.Is(err, io.EOF):
			return 0, io.EOF
		case err != nil:
			return 0, fmt.Errorf("%w: npm publish: %w", blob.ErrCut, err)
		case c == ' ', c == '\t', c == '\n', c == '\r':
			continue
		}
		return c, b.in.UnreadByte() //nolint:wrapcheck // it follows a ReadByte, so never fails
	}
}

// punctuation keeps the next byte after white space, which has to be one of want.
func (b *bodyReader) punctuation(want string) (byte, error) {
	c, err := b.peek()
	if err != nil && !errors.Is(err, io.EOF) {
		return 0, err
	}
	if err != nil || strings.IndexByte(want, c) < 0 {
		return 0, errSyntax
	}
	_, _ = b.in.ReadByte() // the one peeked at
	return c, b.keep(c)
}

// object reads an object, giving value each member's key. A key that is there
// twice is refused: which of two tarballs is meant can't be said.
func (b *bodyReader) object(value func(key string) error) error {
	if _, err := b.punctuation("{"); err != nil {
		return err
	}
	if c, err := b.peek(); err == nil && c == '}' {
		_, err := b.punctuation("}")
		return err
	}
	seen := map[string]bool{}
	for {
		from := b.rest.Len()
		if _, err := b.punctuation(`"`); err != nil {
			return err
		}
		if err := b.restOfString(); err != nil {
			return err
		}
		var key string
		if err := json.Unmarshal(b.rest.Bytes()[from:], &key); err != nil {
			return fmt.Errorf("%w: %w", ErrBody, err)
		}
		if seen[key] {
			return fmt.Errorf("%w: %q is there twice", ErrBody, key)
		}
		seen[key] = true
		if _, err := b.punctuation(":"); err != nil {
			return err
		}
		if err := value(key); err != nil {
			return err
		}
		switch c, err := b.punctuation(",}"); {
		case err != nil:
			return err
		case c == '}':
			return nil
		}
	}
}

// restOfString copies a string whose opening quote has been read.
func (b *bodyReader) restOfString() error {
	for escaped := false; ; {
		c, err := b.next()
		if err != nil {
			return err
		}
		if err := b.keep(c); err != nil {
			return err
		}
		switch {
		case escaped:
			escaped = false
		case c == '\\':
			escaped = true
		case c == '"':
			return nil
		}
	}
}

// value copies a value of any kind, by its brackets and strings.
func (b *bodyReader) value() error {
	for depth := 0; ; {
		c, err := b.peek()
		if errors.Is(err, io.EOF) || err == nil && depth == 0 && (c == ',' || c == '}' || c == ']') {
			return errSyntax // where a value should be
		}
		if err != nil {
			return err
		}
		_, _ = b.in.ReadByte()
		if err := b.keep(c); err != nil {
			return err
		}
		switch c {
		case '{', '[':
			depth++
		case '}', ']':
			depth--
		case '"':
			err = b.restOfString()
		case ',', ':':
		default:
			err = b.restOfWord()
		}
		if err != nil {
			return err
		}
		if depth == 0 {
			return nil
		}
	}
}

// restOfWord copies what is left of a number or a literal.
func (b *bodyReader) restOfWord() error {
	for {
		c, err := b.next()
		if err != nil {
			return err
		}
		switch c {
		case ' ', '\t', '\n', '\r', ',', ':', '{', '}', '[', ']', '"':
			return b.in.UnreadByte() //nolint:wrapcheck // it follows a ReadByte, so never fails
		}
		if err := b.keep(c); err != nil {
			return err
		}
	}
}

// data sends an attachment's data to the store, and leaves an empty string in the
// rest. Only the tarball's is base64, so a second is refused before it is read.
func (b *bodyReader) data() error {
	if b.tarball != nil {
		return declined("a publish with two attachments, as with provenance")
	}
	if _, err := b.punctuation(`"`); err != nil {
		return err
	}
	var err error
	if b.tarball, err = b.store.Upload(); err != nil {
		return fmt.Errorf("npm publish: %w", err)
	}
	encoded := &stringReader{body: b}
	hash := pkgdomain.NewDistHash()
	n, err := io.Copy(io.MultiWriter(b.tarball, hash), io.LimitReader(base64.NewDecoder(base64.StdEncoding, encoded), pkgdomain.MaxTarball))
	var corrupt base64.CorruptInputError
	switch {
	case errors.Is(err, ErrBody), errors.Is(err, blob.ErrCut):
		return err //nolint:wrapcheck // stringReader's own, through io.Copy
	case errors.As(err, &corrupt), errors.Is(err, io.ErrUnexpectedEOF):
		return fmt.Errorf("%w: its tarball isn't base64", ErrBody)
	case err != nil:
		return fmt.Errorf("npm publish: %w", err)
	case n == pkgdomain.MaxTarball:
		return fmt.Errorf("npm publish: %w: a tarball of %d bytes or more", pkgdomain.ErrTooLarge, n)
	}
	// The decoder stops at the padding, whatever follows it.
	if _, err := encoded.Read(make([]byte, 1)); err == nil {
		return fmt.Errorf("%w: its tarball isn't base64", ErrBody)
	} else if !errors.Is(err, io.EOF) {
		return err
	}
	b.dist = hash.Dist()
	return b.keep('"')
}

// stringReader is what a JSON string of base64 says, up to its closing quote. It
// has no use for an escape of what base64 doesn't have, but some clients escape
// what it does: "/" and "+".
type stringReader struct {
	body *bodyReader
	done bool
}

// Read implements io.Reader.
func (s *stringReader) Read(p []byte) (int, error) {
	n := 0
	for n < len(p) && !s.done {
		c, err := s.body.next()
		if err != nil {
			return n, err
		}
		switch c {
		case '"':
			s.done = true
			continue
		case '\\':
			if c, err = s.escape(); err != nil {
				return n, err
			}
		}
		if c <= ' ' { // the decoder would skip a line's end, which a string can't have
			return n, errSyntax
		}
		p[n] = c
		n++
	}
	if n == 0 && s.done {
		return 0, io.EOF
	}
	return n, nil
}

// escape is the character of an escape, after its backslash.
func (s *stringReader) escape() (byte, error) {
	c, err := s.body.next()
	if err != nil || c == '/' {
		return c, err
	}
	if c != 'u' {
		return 0, fmt.Errorf("%w: its tarball isn't base64", ErrBody)
	}
	var hex [4]byte
	for i := range hex {
		if hex[i], err = s.body.next(); err != nil {
			return 0, err
		}
	}
	code, err := strconv.ParseUint(string(hex[:]), 16, 7)
	if err != nil {
		return 0, fmt.Errorf("%w: its tarball isn't base64", ErrBody)
	}
	return byte(code), nil
}
