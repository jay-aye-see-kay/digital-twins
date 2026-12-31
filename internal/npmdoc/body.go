package npmdoc

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
)

// A publish is one JSON document, with the tarball in it as base64, and the
// statement of its provenance beside it as text, if it has one (libnpmpublish).

// BodyReason is why a body can't be read.
type BodyReason string

const (
	// BodyMalformed isn't JSON. Err says how, or is nil where nothing more is known.
	BodyMalformed BodyReason = "malformed"
	// BodyCutShort ends before the document does.
	BodyCutShort BodyReason = "cut-short"
	// BodyTrailing has something after the document.
	BodyTrailing BodyReason = "trailing"
	// BodyTwice has a Member twice in an object on the way to an attachment: which of
	// two tarballs is meant can't be said.
	BodyTwice BodyReason = "member-twice"
	// BodyShape is a Member of another shape than npm's client sends. Err says how.
	BodyShape BodyReason = "shape"
	// BodyNotBase64 is an attachment that isn't.
	BodyNotBase64 BodyReason = "not-base64"
	// BodyAttachments has more of them than Limits.Attachments.
	BodyAttachments BodyReason = "attachments"
	// BodyAttachment is one of Limits.Attachment bytes or more.
	BodyAttachment BodyReason = "attachment-too-large"
	// BodyRest is over Limits.Rest without its attachments.
	BodyRest BodyReason = "rest-too-large"
	// BodyStream failed as it was read, with Err: the client's connection.
	BodyStream BodyReason = "stream"
	// BodyStore is the blob store's failure, Err.
	BodyStore BodyReason = "store"
)

// BodyRefusal is one reason, with what it is of.
type BodyRefusal struct {
	Reason BodyReason
	Member string
	Err    error
}

// Limits are what a registry takes in a body.
type Limits struct {
	// Attachments is how many may have data. One more is refused as its data begins.
	Attachments int
	// Attachment is the size each has to be smaller than.
	Attachment int64
	// Rest is the most that may be held: all that isn't base64.
	Rest int
	// Text is whether the attachment of a name is text and not base64, as Provenance
	// says of npm's client's. nil is that none is.
	Text func(name string) bool
}

// Provenance is whether an attachment's name is the one npm's client gives a
// Sigstore bundle (libnpmpublish), whose data is the bundle's JSON as text.
func Provenance(name string) bool { return strings.HasSuffix(name, ".sigstore") }

// Document is a body that was read. Its attachments are uploads (blob.Upload), which are a
// blob each once a write has taken it, so end with Cancel, which leaves those that are.
type Document struct {
	// Members are all but _attachments, as sent.
	Members map[string]json.RawMessage
	// Attachments are in the order they came.
	Attachments []*Attachment
}

// Attachment is a file sent in a body: a tarball, or a bundle.
type Attachment struct {
	Name string
	// Length is what the body says of its size, nil for nothing. Of text, npm's client
	// says the length of a JavaScript string, which isn't always its size.
	Length *int64
	// Size and Dist are worked out from its bytes.
	Size int64
	Dist Dist

	data *blob.Upload // nil if it has none
	hash *DistHash
}

// HasData is whether it was sent with any: what isn't has no more than its name and
// its length.
func (a *Attachment) HasData() bool { return a.data != nil }

// Ref brings its bytes to a write. It has to have data.
func (a *Attachment) Ref() blob.Ref { return a.data.Ref() }

// Cancel removes the attachments that no write has taken.
func (d *Document) Cancel() { cancel(d.Attachments) }

func cancel(all []*Attachment) {
	for _, a := range all {
		if a.data != nil {
			_ = a.data.Cancel() // the twin's own fault, which whoever wrote has met too
		}
	}
}

// Member reads a member of the document into a value, which it leaves as it is if
// there is none.
func (d *Document) Member(key string, into any) *BodyRefusal {
	raw, ok := d.Members[key]
	if !ok {
		return nil
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return &BodyRefusal{Reason: BodyShape, Member: key, Err: err}
	}
	return nil
}

// Read reads a body as a stream: its attachments go to the store as they come,
// wherever in the document they are, and only the rest is held. Call it without the
// twin's lock. What is refused leaves nothing in the store.
func Read(in io.Reader, store blob.Store, limits Limits) (*Document, *BodyRefusal) {
	b := &reader{in: bufio.NewReaderSize(in, 64<<10), store: store, limits: limits}
	doc, err := b.read()
	if err != nil {
		cancel(b.attachments)
		return nil, b.refused
	}
	return doc, nil
}

// errRefused says that reader.refused has the reason. No caller of the package sees
// it.
var errRefused = errors.New("refused")

// reader copies a document to rest as it reads it, but for the attachments' data.
type reader struct {
	in     *bufio.Reader
	store  blob.Store
	limits Limits
	rest   bytes.Buffer

	attachments []*Attachment
	taken       int // those with data
	refused     *BodyRefusal
}

func (b *reader) fail(reason BodyReason, err error) error {
	b.refused = &BodyRefusal{Reason: reason, Err: err}
	return errRefused
}

func (b *reader) read() (*Document, error) {
	if err := b.document(); err != nil {
		return nil, err
	}
	doc := &Document{Attachments: b.attachments}
	if err := json.Unmarshal(b.rest.Bytes(), &doc.Members); err != nil {
		return nil, b.fail(BodyMalformed, err)
	}
	var said map[string]struct {
		Length *int64 `json:"length"`
	}
	if refused := doc.Member("_attachments", &said); refused != nil {
		b.refused = refused
		return nil, errRefused
	}
	delete(doc.Members, "_attachments")
	for _, a := range doc.Attachments {
		a.Length = said[a.Name].Length
	}
	return doc, nil
}

// document reads the whole body. It finds the attachments, at _attachments.*.data, by
// the structure alone; that the rest is well formed is Read's to check, as every
// byte of it is copied.
func (b *reader) document() error {
	err := b.object(func(key string) error {
		if key != "_attachments" {
			return b.value()
		}
		return b.object(func(name string) error {
			a := &Attachment{Name: name}
			b.attachments = append(b.attachments, a)
			return b.object(func(key string) error {
				if key != "data" {
					return b.value()
				}
				return b.data(a)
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
	return b.fail(BodyTrailing, nil)
}

// next takes a byte. A body that ends there is malformed.
func (b *reader) next() (byte, error) {
	c, err := b.in.ReadByte()
	switch {
	case errors.Is(err, io.EOF):
		return 0, b.fail(BodyCutShort, nil)
	case err != nil:
		return 0, b.fail(BodyStream, err)
	}
	return c, nil
}

// keep copies a byte to the rest.
func (b *reader) keep(c byte) error {
	if b.rest.Len() >= b.limits.Rest {
		return b.fail(BodyRest, nil)
	}
	return b.rest.WriteByte(c) //nolint:wrapcheck // a buffer's never fails
}

// peek skips white space, and is the byte after it, still to be read. The error at
// the body's end is io.EOF.
func (b *reader) peek() (byte, error) {
	for {
		c, err := b.in.ReadByte()
		switch {
		case errors.Is(err, io.EOF):
			return 0, io.EOF
		case err != nil:
			return 0, b.fail(BodyStream, err)
		case c == ' ', c == '\t', c == '\n', c == '\r':
			continue
		}
		return c, b.in.UnreadByte() //nolint:wrapcheck // it follows a ReadByte, so never fails
	}
}

// punctuation keeps the next byte after white space, which has to be one of want.
func (b *reader) punctuation(want string) (byte, error) {
	c, err := b.peek()
	if err != nil && !errors.Is(err, io.EOF) {
		return 0, err
	}
	if err != nil || strings.IndexByte(want, c) < 0 {
		return 0, b.fail(BodyMalformed, nil)
	}
	_, _ = b.in.ReadByte() // the one peeked at
	return c, b.keep(c)
}

// object reads an object, giving value each member's key. A key that is there
// twice is refused: which of two tarballs is meant can't be said.
func (b *reader) object(value func(key string) error) error {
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
			return b.fail(BodyMalformed, err)
		}
		if seen[key] {
			b.refused = &BodyRefusal{Reason: BodyTwice, Member: key}
			return errRefused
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
func (b *reader) restOfString() error {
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
func (b *reader) value() error {
	for depth := 0; ; {
		c, err := b.peek()
		if errors.Is(err, io.EOF) || err == nil && depth == 0 && (c == ',' || c == '}' || c == ']') {
			return b.fail(BodyMalformed, nil) // where a value should be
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
func (b *reader) restOfWord() error {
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

// data reads an attachment's data, and leaves an empty string in the rest.
func (b *reader) data(a *Attachment) error {
	if b.taken == b.limits.Attachments {
		return b.fail(BodyAttachments, nil)
	}
	b.taken++
	var err error
	if b.limits.Text != nil && b.limits.Text(a.Name) {
		err = b.text(a)
	} else {
		err = b.base64(a)
	}
	if err != nil {
		return err
	}
	if err := a.data.Flush(); err != nil {
		return b.fail(BodyStore, err)
	}
	a.Size, a.Dist = a.data.Size(), a.hash.Dist()
	return nil
}

// begin opens an attachment in the store.
func (b *reader) begin(a *Attachment) error {
	var err error
	if a.data, err = b.store.Upload(); err != nil {
		return b.fail(BodyStore, err)
	}
	a.hash = NewDistHash()
	return nil
}

// text sends a string to the store as it is. It is held first, as part of the rest,
// so that is what bounds it.
func (b *reader) text(a *Attachment) error {
	from := b.rest.Len()
	if _, err := b.punctuation(`"`); err != nil {
		return err
	}
	if err := b.restOfString(); err != nil {
		return err
	}
	var s string
	switch raw := b.rest.Bytes()[from:]; {
	case !utf8.Valid(raw): // which encoding/json would put right in silence
		return b.fail(BodyMalformed, nil)
	default:
		if err := json.Unmarshal(raw, &s); err != nil {
			return b.fail(BodyMalformed, err)
		}
	}
	if err := b.begin(a); err != nil {
		return err
	}
	if _, err := io.WriteString(io.MultiWriter(a.data, a.hash), s); err != nil {
		return b.fail(BodyStore, err)
	}
	b.rest.Truncate(from)
	b.rest.WriteString(`""`)
	return nil
}

// base64 decodes a string to the store as it comes.
func (b *reader) base64(a *Attachment) error {
	if _, err := b.punctuation(`"`); err != nil {
		return err
	}
	if err := b.begin(a); err != nil {
		return err
	}
	encoded := &stringReader{body: b}
	n, err := io.Copy(io.MultiWriter(a.data, a.hash), io.LimitReader(base64.NewDecoder(base64.StdEncoding, encoded), b.limits.Attachment))
	var corrupt base64.CorruptInputError
	switch {
	case errors.Is(err, errRefused):
		return errRefused // stringReader's own, through io.Copy
	case errors.As(err, &corrupt), errors.Is(err, io.ErrUnexpectedEOF):
		return b.fail(BodyNotBase64, nil)
	case err != nil:
		return b.fail(BodyStore, err)
	case n == b.limits.Attachment:
		return b.fail(BodyAttachment, nil)
	}
	// The decoder stops at the padding, whatever follows it.
	if _, err := encoded.Read(make([]byte, 1)); err == nil {
		return b.fail(BodyNotBase64, nil)
	} else if !errors.Is(err, io.EOF) {
		return err
	}
	return b.keep('"')
}

// stringReader is what a JSON string of base64 says, up to its closing quote. It
// has no use for an escape of what base64 doesn't have, but some clients escape
// what it does: "/" and "+".
type stringReader struct {
	body *reader
	done bool
}

// Read implements io.Reader.
func (s *stringReader) Read(p []byte) (int, error) {
	n := 0
	for !s.done {
		if n += s.plain(p[n:]); n == len(p) {
			break
		}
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
			return n, s.body.fail(BodyMalformed, nil)
		}
		p[n] = c
		n++
	}
	if n == 0 && s.done {
		return 0, io.EOF
	}
	return n, nil
}

// plain reads what is there already up to the first character that isn't itself: nearly
// all of a tarball's text, for which a call for each would take most of a publish's time.
func (s *stringReader) plain(p []byte) int {
	in := s.body.in
	ready, _ := in.Peek(min(len(p), in.Buffered())) // no more than there is, so it never fails
	n := 0
	for n < len(ready) && ready[n] > ' ' && ready[n] != '"' && ready[n] != '\\' {
		n++
	}
	copy(p, ready[:n])
	_, _ = in.Discard(n)
	return n
}

// escape is the character of an escape, after its backslash.
func (s *stringReader) escape() (byte, error) {
	c, err := s.body.next()
	if err != nil || c == '/' {
		return c, err
	}
	if c != 'u' {
		return 0, s.body.fail(BodyNotBase64, nil)
	}
	var hex [4]byte
	for i := range hex {
		if hex[i], err = s.body.next(); err != nil {
			return 0, err
		}
	}
	code, err := strconv.ParseUint(string(hex[:]), 16, 7)
	if err != nil {
		return 0, s.body.fail(BodyNotBase64, nil)
	}
	return byte(code), nil
}
