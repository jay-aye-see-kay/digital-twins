package pkgproj

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
)

// What npm's registry shows of a manifest beside what was sent, and in which order:
// docs/npm.md, "What is derived".

// Piece is a version in a packument, but for its tarball's address, which is the
// origin's that it is asked of.
type Piece struct {
	// Text is a JSON object, with nothing in its dist's tarball.
	Text string
	// At is where in it the address goes, inside its quotes.
	At int
}

// Person is somebody as a packument has them.
type Person struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// facts are what the registry adds.
type facts struct {
	publisher   Person
	maintainers []Person
	contents    npmdoc.Contents
	// latest is whether it is published as latest, which takes its readmeFilename off.
	latest bool
}

// shown is a version's manifest as the registry has it from then on: its members, and
// theirs, in the registry's order, without those it takes off and with those it adds. Its
// dist has no address. The second is its readme, which is the package's.
func shown(p pkgdomain.VersionPublished, f facts) (npmdoc.Object, string, error) {
	var sent map[string]any
	if err := decode(p.Manifest, &sent); err != nil {
		return nil, "", err
	}
	readme, _ := sent["readme"].(string)
	delete(sent, "readme")
	delete(sent, "files")
	if f.latest {
		delete(sent, "readmeFilename")
	}
	if _, there := sent["directories"]; !there {
		sent["directories"] = map[string]any{}
	}
	sent["_id"] = p.Package + "@" + p.Version
	sent["_npmUser"] = f.publisher
	sent["maintainers"] = f.maintainers
	sent["_hasShrinkwrap"] = f.contents.Shrinkwrap
	sent["dist"] = npmdoc.Object{
		{Key: "shasum", Value: f.contents.Shasum},
		{Key: "tarball", Value: ""},
		{Key: "fileCount", Value: f.contents.Files},
		{Key: "integrity", Value: f.contents.Integrity},
		{Key: "unpackedSize", Value: f.contents.Unpacked},
	}
	o, ok := ordered(sent).(npmdoc.Object)
	if !ok {
		return nil, "", fmt.Errorf("a manifest: %w", npmdoc.ErrNotObject)
	}
	for i := range o {
		raw, err := npmdoc.Encode(o[i].Value)
		if err != nil {
			return nil, "", fmt.Errorf("a manifest's %s: %w", o[i].Key, err)
		}
		o[i].Value = json.RawMessage(raw)
	}
	return arranged(o), readme, nil
}

// arranged is a manifest's members in the order that a packument has them.
func arranged(o npmdoc.Object) npmdoc.Object {
	sortMembers(o)
	return first(o, "name", "version", "keywords", "author", "license", "_id", "maintainers", "contributors", "homepage", "bugs")
}

// saying is a manifest that shown made with a message of its deprecation, or without the
// member for "": npm's registry took it off when it was public [S].
func saying(o npmdoc.Object, message string) npmdoc.Object {
	o = slices.DeleteFunc(o, func(m npmdoc.Member) bool { return m.Key == "deprecated" })
	if message != "" {
		o = append(o, npmdoc.Member{Key: "deprecated", Value: message})
	}
	return arranged(o)
}

func decode(raw json.RawMessage, into any) error {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber() // a number as it was written
	if err := dec.Decode(into); err != nil {
		return fmt.Errorf("a manifest: %w", err)
	}
	return nil
}

// ordered is a value with the members of every object in it by the length of their names,
// and then by their bytes: the order of PostgreSQL's jsonb, which is what npm's
// registry has shown since it moved there (O010, O024, O090).
func ordered(v any) any {
	switch v := v.(type) {
	case map[string]any:
		o := make(npmdoc.Object, 0, len(v))
		for key, value := range v {
			o = append(o, npmdoc.Member{Key: key, Value: ordered(value)})
		}
		sortMembers(o)
		return o
	case []any:
		for i := range v {
			v[i] = ordered(v[i])
		}
	}
	return v
}

func sortMembers(o npmdoc.Object) {
	slices.SortFunc(o, func(a, b npmdoc.Member) int {
		return cmp.Or(cmp.Compare(len(a.Key), len(b.Key)), cmp.Compare(a.Key, b.Key))
	})
}

// first is an object with some members before the others.
func first(o npmdoc.Object, keys ...string) npmdoc.Object {
	out := pick(o, keys...)
	return append(out, slices.DeleteFunc(slices.Clone(o), func(m npmdoc.Member) bool { return slices.Contains(keys, m.Key) })...)
}

// pick is the members with these names, in this order.
func pick(o npmdoc.Object, keys ...string) npmdoc.Object {
	out := make(npmdoc.Object, 0, len(o))
	for _, key := range keys {
		if i := slices.IndexFunc(o, func(m npmdoc.Member) bool { return m.Key == key }); i >= 0 {
			out = append(out, o[i])
		}
	}
	return out
}

// installed is the abbreviated form of a manifest that shown made: the members of npm's
// own list, in its order [R2], which is that of what was seen of it (O003, O095). libc isn't
// in the list, and npm's client reads it.
func installed(full npmdoc.Object) npmdoc.Object {
	out := pick(npmdoc.ForInstall(full, "funding"), "name", "version", "deprecated", "dependencies", "acceptDependencies", "optionalDependencies", "devDependencies",
		"bundleDependencies", "peerDependencies", "peerDependenciesMeta", "bin", "dist", "engines", "hasInstallScript", "funding", "cpu", "os", "libc")
	return out
}

// pieces are a manifest in each form of the packument.
func pieces(manifest npmdoc.Object) (full, short Piece, err error) {
	if full, err = piece(manifest); err != nil {
		return full, short, err
	}
	short, err = piece(installed(manifest))
	return full, short, err
}

// piece writes a manifest, and finds where its address goes.
func piece(o npmdoc.Object) (Piece, error) {
	const mark = `"tarball":"`
	var out strings.Builder
	at := -1
	out.WriteByte('{')
	for i, m := range o {
		if i > 0 {
			out.WriteByte(',')
		}
		member, err := npmdoc.Encode(npmdoc.Object{m})
		if err != nil {
			return Piece{}, fmt.Errorf("a manifest's %s: %w", m.Key, err)
		}
		if m.Key == "dist" {
			// Nothing before it in a dist has a quote or a colon of its own.
			at = out.Len() - 1 + strings.Index(string(member), mark) + len(mark)
		}
		out.Write(member[1 : len(member)-1])
	}
	out.WriteByte('}')
	if at < 0 {
		return Piece{}, fmt.Errorf("a manifest's dist: %w", npmdoc.ErrNotObject)
	}
	return Piece{Text: out.String(), At: at}, nil
}

// ByItself is a version as the registry answers for it alone: with its _id and its version
// last (O010, O028), and its tarball's address.
func (p Piece) ByItself(address string) ([]byte, error) {
	inside, err := Inside(address)
	if err != nil {
		return nil, err
	}
	o, err := npmdoc.ReadObject(json.RawMessage(p.Text[:p.At] + inside + p.Text[p.At:]))
	if err != nil {
		return nil, fmt.Errorf("a version: %w", err)
	}
	sortMembers(o)
	last := pick(o, "_id", "version")
	o = slices.DeleteFunc(o, func(m npmdoc.Member) bool { return m.Key == "_id" || m.Key == "version" })
	return npmdoc.Encode(append(o, last...)) //nolint:wrapcheck // it says what it is
}

// Inside is a text as it is inside the quotes of a JSON string.
func Inside(text string) (string, error) {
	quoted, err := npmdoc.Encode(text)
	if err != nil {
		return "", err //nolint:wrapcheck // it says what it is
	}
	return string(quoted[1 : len(quoted)-1]), nil
}
