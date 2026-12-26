package npmdoc

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The pieces of a packument, from npm's own description of its two forms
// (github.com/npm/registry, docs/responses/package-metadata.md). Which members the
// top of each has is a registry's own.

// The media types of a packument's two forms.
const (
	MediaFull  = "application/json"
	MediaShort = "application/vnd.npm.install-v1+json"
)

// WantsShort is whether a request's Accept headers ask for the abbreviated form:
// they name it, and don't prefer JSON. Whatever else they say gets the full form.
func WantsShort(accept []string) bool {
	quality := map[string]float64{}
	for item := range strings.SplitSeq(strings.Join(accept, ","), ",") {
		media, params, err := mime.ParseMediaType(item)
		if err != nil {
			continue
		}
		q := 1.0
		if s, ok := params["q"]; ok {
			if q, err = strconv.ParseFloat(s, 64); err != nil {
				continue
			}
		}
		quality[media] = q
	}
	short := quality[MediaShort]
	return short > 0 && short >= quality[MediaFull]
}

// Object is a JSON object whose members have an order.
type Object []Member

// Member is a member of one. Its value is anything encoding/json takes.
type Member struct {
	Key   string
	Value any
}

// MarshalJSON implements json.Marshaler. Write a document with Encode, which
// json.Marshal would escape.
func (o Object) MarshalJSON() ([]byte, error) {
	var out bytes.Buffer
	out.WriteByte('{')
	for i, m := range o {
		if i > 0 {
			out.WriteByte(',')
		}
		key, err := Encode(m.Key)
		if err != nil {
			return nil, err
		}
		value, err := Encode(m.Value)
		if err != nil {
			return nil, err
		}
		out.Write(key)
		out.WriteByte(':')
		out.Write(value)
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

// Encode is a value as JSON, with <, > and & as they are.
func Encode(v any) ([]byte, error) {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, fmt.Errorf("encode: %w", err)
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}

// ErrNotObject means what should be a JSON object isn't one. ReadManifest has
// refused such a manifest, so it is a fault of the twin's.
var ErrNotObject = errors.New("not a JSON object")

// ReadObject reads an object's members, in their order.
func ReadObject(raw json.RawMessage) (Object, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if start, err := dec.Token(); err != nil || start != json.Delim('{') {
		return nil, errors.Join(ErrNotObject, err)
	}
	var o Object
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil, errors.Join(ErrNotObject, err)
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, errors.Join(ErrNotObject, err)
		}
		o = append(o, Member{Key: fmt.Sprint(key), Value: value})
	}
	return o, nil
}

// Get is the value of a member that ReadObject read, nil for none.
func (o Object) Get(key string) json.RawMessage {
	for _, m := range slices.Backward(o) { // the last wins, as in any reader
		if m.Key == key {
			raw, _ := m.Value.(json.RawMessage)
			return raw
		}
	}
	return nil
}

// Only is the members with these names, in the object's order.
func (o Object) Only(keys ...string) Object {
	return slices.DeleteFunc(slices.Clone(o), func(m Member) bool { return !slices.Contains(keys, m.Key) })
}

// With is the object with a member's value replaced, or added at its end.
func (o Object) With(key string, value any) Object {
	out := slices.DeleteFunc(slices.Clone(o), func(m Member) bool { return m.Key == key })
	at := slices.IndexFunc(o, func(m Member) bool { return m.Key == key })
	if at < 0 {
		at = len(out)
	}
	return slices.Insert(out, at, Member{Key: key, Value: value})
}

// Published is a version's manifest as it was published, but for its tarball's
// address, which is the registry's: the client made that one up.
func Published(manifest json.RawMessage, tarball string) (Object, error) {
	o, err := ReadObject(manifest)
	if err != nil {
		return nil, fmt.Errorf("its manifest: %w", err)
	}
	dist, err := ReadObject(o.Get("dist"))
	if err != nil {
		return nil, fmt.Errorf("its dist: %w", err)
	}
	return o.With("dist", dist.With("tarball", tarball)), nil
}

// ForInstall is what the abbreviated form has of a manifest: the members an install
// needs, those a registry has beside them, and hasInstallScript if one of its
// scripts would run. acceptDependencies and libc aren't in npm's description, and
// its client reads them (believed). directories and _hasShrinkwrap are in it, and
// npm's registry was seen to leave them out (docs/npm.md#what-is-derived), so a
// registry that has them names them.
func ForInstall(manifest Object, also ...string) Object {
	out := manifest.Only(append([]string{
		"name", "version", "deprecated", "dependencies", "optionalDependencies", "devDependencies", "bundleDependencies",
		"peerDependencies", "peerDependenciesMeta", "acceptDependencies", "bin", "dist", "engines", "os", "cpu", "libc",
	}, also...)...)
	if hasInstallScript(manifest.Get("scripts")) {
		out = append(out, Member{Key: "hasInstallScript", Value: true})
	}
	return out
}

// hasInstallScript is whether an install runs one of the package's scripts.
func hasInstallScript(raw json.RawMessage) bool {
	var scripts map[string]any
	if json.Unmarshal(raw, &scripts) != nil {
		return false // none, or nothing npm would run
	}
	for _, name := range []string{"preinstall", "install", "postinstall"} {
		if s, _ := scripts[name].(string); s != "" {
			return true
		}
	}
	return false
}

// Time is a time as a packument has it.
func Time(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }
