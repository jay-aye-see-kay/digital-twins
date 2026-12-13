package gitmodel

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ErrObject means bytes aren't a well-formed git object of the kind they
// claim, or an object can't be made from what was asked: a tree entry with
// a bad mode or name, a commit without a tree, a tag without a target.
var ErrObject = errors.New("invalid git object")

// The object kinds git stores.
const (
	KindBlob   = "blob"
	KindTree   = "tree"
	KindCommit = "commit"
	KindTag    = "tag"
)

// Mode is a tree entry's mode as git writes it in a tree object.
type Mode string

// The modes git writes. A directory is "40000" in a tree object, though git
// prints it "040000" and the REST API answers "040000".
const (
	ModeFile    Mode = "100644"
	ModeExec    Mode = "100755"
	ModeSymlink Mode = "120000"
	ModeGitlink Mode = "160000"
	ModeTree    Mode = "40000"
)

// ParseMode reads a mode as an API or git prints it: "040000" and "40000"
// are both a directory.
func ParseMode(s string) (Mode, bool) {
	switch Mode(s) {
	case ModeFile, ModeExec, ModeSymlink, ModeGitlink, ModeTree:
		return Mode(s), true
	case "040000":
		return ModeTree, true
	}
	return "", false
}

// Kind is the kind of object an entry with this mode names: a blob for a
// file or symlink, a tree for a directory, a commit for a submodule.
func (m Mode) Kind() string {
	switch m {
	case ModeTree:
		return KindTree
	case ModeGitlink:
		return KindCommit
	case ModeFile, ModeExec, ModeSymlink:
		return KindBlob
	}
	return ""
}

// Padded is the mode as git prints it and the REST API answers it: six
// digits, so a directory is "040000".
func (m Mode) Padded() string {
	if m == ModeTree {
		return "040000"
	}
	return string(m)
}

// HashObject is the git object ID of an object of kind with body.
func HashObject(kind string, body []byte) string { return objectSHA(kind, body) }

// NewObject is the object of kind with body, its ID computed.
func NewObject(kind string, body []byte) Object {
	return Object{Kind: kind, SHA: objectSHA(kind, body), Body: body}
}

// TreeEntry is one entry of a tree object.
type TreeEntry struct {
	Mode Mode
	Name string
	SHA  string
}

// validName reports whether name can be one entry of a tree: not empty, no
// slash or NUL, not "." or "..". git's fsck also refuses ".git", which
// GitHub refuses too (believed).
func validName(name string) bool {
	return name != "" && name != "." && name != ".." && name != ".git" && !strings.ContainsAny(name, "/\x00")
}

// EncodeTree is the body of the tree object holding entries, sorted as git
// sorts them (a directory as if its name ended in a slash). It refuses an
// unknown mode, a bad name, a name twice and an ID that isn't 40 hex digits.
func EncodeTree(entries []TreeEntry) ([]byte, error) {
	sorted := slices.Clone(entries)
	key := func(e TreeEntry) string {
		if e.Mode == ModeTree {
			return e.Name + "/"
		}
		return e.Name
	}
	slices.SortFunc(sorted, func(a, b TreeEntry) int { return strings.Compare(key(a), key(b)) })
	var body []byte
	names := make(map[string]bool, len(sorted))
	for _, e := range sorted {
		if e.Mode.Kind() == "" {
			return nil, fmt.Errorf("%w: mode %q", ErrObject, e.Mode)
		}
		if !validName(e.Name) {
			return nil, fmt.Errorf("%w: entry name %q", ErrObject, e.Name)
		}
		if names[e.Name] { // a file and a directory of one name needn't sort side by side
			return nil, fmt.Errorf("%w: entry %q twice", ErrObject, e.Name)
		}
		names[e.Name] = true
		raw, err := decodeSHA(e.SHA)
		if err != nil {
			return nil, err
		}
		body = append(body, string(e.Mode)+" "+e.Name+"\x00"...)
		body = append(body, raw...)
	}
	return body, nil
}

func decodeSHA(sha string) ([]byte, error) {
	raw, err := hex.DecodeString(sha)
	if err != nil || len(raw) != 20 || strings.ToLower(sha) != sha {
		return nil, fmt.Errorf("%w: object ID %q", ErrObject, sha)
	}
	return raw, nil
}

// ValidSHA reports whether s is a full, lower-case object ID.
func ValidSHA(s string) bool {
	_, err := decodeSHA(s)
	return err == nil
}

// ParseTree reads a tree object's body into its entries, in the order they
// are stored.
func ParseTree(body []byte) ([]TreeEntry, error) {
	var out []TreeEntry
	for len(body) > 0 {
		sp := bytes.IndexByte(body, ' ')
		nul := bytes.IndexByte(body, 0)
		if sp < 0 || nul < sp || len(body) < nul+21 {
			return nil, fmt.Errorf("%w: malformed tree", ErrObject)
		}
		mode, ok := ParseMode(string(body[:sp]))
		if !ok {
			return nil, fmt.Errorf("%w: tree entry mode %q", ErrObject, body[:sp])
		}
		out = append(out, TreeEntry{Mode: mode, Name: string(body[sp+1 : nul]), SHA: hex.EncodeToString(body[nul+1 : nul+21])})
		body = body[nul+21:]
	}
	return out, nil
}

// Header is one header line of a commit or tag object that the parsed view
// has no field for (gpgsig, encoding, mergetag, ...). A multi-line value
// keeps its newlines; on the wire each continuation line starts with a space.
type Header struct {
	Key   string
	Value string
}

// CommitObject is a commit object's parsed fields. Encode gives back the
// exact bytes it was parsed from, provided its signatures are canonical.
type CommitObject struct {
	Tree      string
	Parents   []string
	Author    Signature
	Committer Signature
	// Extra is every header after the committer, in order: gpgsig,
	// encoding, mergetag.
	Extra []Header
	// Message is everything after the blank line, byte for byte.
	Message string
}

// Encode is the commit object's body.
func (c CommitObject) Encode() []byte {
	var b strings.Builder
	b.WriteString("tree " + c.Tree + "\n")
	for _, p := range c.Parents {
		b.WriteString("parent " + p + "\n")
	}
	b.WriteString("author " + c.Author.line() + "\n")
	b.WriteString("committer " + c.Committer.line() + "\n")
	writeHeaders(&b, c.Extra)
	b.WriteString("\n" + c.Message)
	return []byte(b.String())
}

func writeHeaders(b *strings.Builder, hs []Header) {
	for _, h := range hs {
		b.WriteString(h.Key + " " + strings.ReplaceAll(h.Value, "\n", "\n ") + "\n")
	}
}

// ParseCommit reads a commit object's body.
func ParseCommit(body []byte) (CommitObject, error) {
	hs, msg, err := parseHeaders(body)
	if err != nil {
		return CommitObject{}, err
	}
	var c CommitObject
	c.Message = msg
	i := 0
	next := func(key string) (string, bool) {
		if i < len(hs) && hs[i].Key == key {
			i++
			return hs[i-1].Value, true
		}
		return "", false
	}
	tree, ok := next("tree")
	if !ok || !ValidSHA(tree) {
		return CommitObject{}, fmt.Errorf("%w: commit without a tree", ErrObject)
	}
	c.Tree = tree
	for {
		p, ok := next("parent")
		if !ok {
			break
		}
		if !ValidSHA(p) {
			return CommitObject{}, fmt.Errorf("%w: parent %q", ErrObject, p)
		}
		c.Parents = append(c.Parents, p)
	}
	for _, f := range []struct {
		key string
		sig *Signature
	}{{"author", &c.Author}, {"committer", &c.Committer}} {
		v, ok := next(f.key)
		if !ok {
			return CommitObject{}, fmt.Errorf("%w: commit without an %s", ErrObject, f.key)
		}
		if *f.sig, err = ParseSignature(v); err != nil {
			return CommitObject{}, err
		}
	}
	c.Extra = hs[i:]
	return c, nil
}

// TagObject is an annotated tag object's parsed fields.
type TagObject struct {
	Object string
	Type   string
	Tag    string
	// Tagger is nil for a tag without one (git allows it; old tags have
	// none).
	Tagger  *Signature
	Extra   []Header
	Message string
}

// Encode is the tag object's body.
func (t TagObject) Encode() []byte {
	var b strings.Builder
	b.WriteString("object " + t.Object + "\ntype " + t.Type + "\ntag " + t.Tag + "\n")
	if t.Tagger != nil {
		b.WriteString("tagger " + t.Tagger.line() + "\n")
	}
	writeHeaders(&b, t.Extra)
	b.WriteString("\n" + t.Message)
	return []byte(b.String())
}

// ParseTag reads an annotated tag object's body.
func ParseTag(body []byte) (TagObject, error) {
	hs, msg, err := parseHeaders(body)
	if err != nil {
		return TagObject{}, err
	}
	if len(hs) < 3 || hs[0].Key != "object" || hs[1].Key != "type" || hs[2].Key != "tag" || !ValidSHA(hs[0].Value) {
		return TagObject{}, fmt.Errorf("%w: tag without object, type and tag", ErrObject)
	}
	t := TagObject{Object: hs[0].Value, Type: hs[1].Value, Tag: hs[2].Value, Message: msg}
	rest := hs[3:]
	if len(rest) > 0 && rest[0].Key == "tagger" {
		sig, err := ParseSignature(rest[0].Value)
		if err != nil {
			return TagObject{}, err
		}
		t.Tagger = &sig
		rest = rest[1:]
	}
	t.Extra = rest
	return t, nil
}

// parseHeaders splits a commit or tag body into its headers (continuation
// lines folded back into their value) and the message after the blank line.
// A body with no blank line has an empty message.
func parseHeaders(body []byte) ([]Header, string, error) {
	s := string(body)
	var hs []Header
	for s != "" {
		line, rest, found := strings.Cut(s, "\n")
		if !found {
			return nil, "", fmt.Errorf("%w: header line without a newline", ErrObject)
		}
		s = rest
		if line == "" {
			return hs, s, nil
		}
		if line[0] == ' ' {
			if len(hs) == 0 {
				return nil, "", fmt.Errorf("%w: continuation line first", ErrObject)
			}
			hs[len(hs)-1].Value += "\n" + line[1:]
			continue
		}
		key, value, ok := strings.Cut(line, " ")
		if !ok {
			return nil, "", fmt.Errorf("%w: header %q", ErrObject, line)
		}
		hs = append(hs, Header{Key: key, Value: value})
	}
	return hs, "", nil
}

// ParseSignature reads an author, committer or tagger line's value:
// "Name <email> 1700000000 +1030". The zone becomes a fixed zone, so the
// line it writes back is the one it read.
func ParseSignature(v string) (Signature, error) {
	lt := strings.LastIndexByte(v, '<')
	gt := strings.LastIndexByte(v, '>')
	if lt < 1 || gt < lt || v[lt-1] != ' ' {
		return Signature{}, fmt.Errorf("%w: identity %q", ErrObject, v)
	}
	name, email := v[:lt-1], v[lt+1:gt]
	secs, zone, ok := strings.Cut(strings.TrimPrefix(v[gt+1:], " "), " ")
	if !ok {
		return Signature{}, fmt.Errorf("%w: date in %q", ErrObject, v)
	}
	unix, err := strconv.ParseInt(secs, 10, 64)
	if err != nil {
		return Signature{}, fmt.Errorf("%w: date in %q", ErrObject, v)
	}
	offset, ok := parseZone(zone)
	if !ok {
		return Signature{}, fmt.Errorf("%w: zone in %q", ErrObject, v)
	}
	when := time.Unix(unix, 0).In(time.FixedZone("", offset))
	sig := Signature{Name: name, Email: email, When: when}
	if sig.line() != v {
		return Signature{}, fmt.Errorf("%w: identity %q isn't written as git writes one", ErrObject, v)
	}
	return sig, nil
}

func parseZone(z string) (int, bool) {
	if len(z) != 5 || (z[0] != '+' && z[0] != '-') {
		return 0, false
	}
	hh, err1 := strconv.Atoi(z[1:3])
	mm, err2 := strconv.Atoi(z[3:5])
	if err1 != nil || err2 != nil {
		return 0, false
	}
	off := hh*3600 + mm*60
	if z[0] == '-' {
		off = -off
	}
	return off, true
}
