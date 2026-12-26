package npmdoc

import (
	"bytes"
	"crypto/sha1" //nolint:gosec // G505: npm's shasum is SHA-1
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// ManifestReason is why a manifest, or a part of one, can't be read.
type ManifestReason string

const (
	// ManifestNotUTF8 is a manifest with bytes that aren't UTF-8.
	ManifestNotUTF8 ManifestReason = "not-utf-8"
	// ManifestMalformed isn't JSON, or isn't an object: Err says how.
	ManifestMalformed ManifestReason = "malformed"
	// ManifestNull is null where an object should be, which Err wouldn't say. Got is
	// it.
	ManifestNull ManifestReason = "null"
	// ManifestOther is of another package or version: Member is "name" or "version",
	// with Got and Want.
	ManifestOther ManifestReason = "of-another"
	// ManifestNotText is a Member that isn't a string.
	ManifestNotText ManifestReason = "not-text"
	// ManifestRepository is a repository that is neither a string nor an object.
	ManifestRepository ManifestReason = "repository-shape"
	// ManifestNoDist has no dist.
	ManifestNoDist ManifestReason = "no-dist"
	// ManifestNoHash has a dist without one of its two hashes.
	ManifestNoHash ManifestReason = "no-hash"
	// ManifestShasum is a shasum, Got, that isn't a SHA-1.
	ManifestShasum ManifestReason = "bad-shasum"
	// ManifestIntegrity is an integrity, Got, that isn't one hash by SHA-512: another
	// algorithm's, several, or one with options.
	ManifestIntegrity ManifestReason = "other-integrity"
	// ManifestIntegrityHash is an integrity, Got, that says SHA-512 and isn't one.
	ManifestIntegrityHash ManifestReason = "bad-integrity"
)

// ManifestRefusal is one reason, with what it is of.
type ManifestRefusal struct {
	Reason ManifestReason
	// Member is a name in the manifest: "description", or "repository.url".
	Member string
	// Got is what is there: a value of JSON as it was sent, or a hash's text. It is
	// "" for a member that isn't there.
	Got  string
	Want string
	Err  error
}

// Manifest is a version's package.json as npm's client sends it, by its members'
// exact names. It can have anything in it, so each member is read by itself, and a
// twin reads those it has a use for.
type Manifest map[string]json.RawMessage

// ReadManifest reads a manifest, whose name and version have to be those given.
func ReadManifest(raw json.RawMessage, name, version string) (Manifest, *ManifestRefusal) {
	if !utf8.Valid(raw) {
		return nil, &ManifestRefusal{Reason: ManifestNotUTF8}
	}
	m, refused := members(raw)
	if refused != nil {
		return nil, refused
	}
	for _, f := range []struct{ key, want string }{{"name", name}, {"version", version}} {
		if got, ok := text(m[f.key]); !ok || got != f.want {
			return nil, &ManifestRefusal{Reason: ManifestOther, Member: f.key, Got: string(m[f.key]), Want: f.want}
		}
	}
	return m, nil
}

// Text is a member that is a string, "" if it isn't there.
func (m Manifest) Text(key string) (string, *ManifestRefusal) {
	raw, there := m[key]
	if !there {
		return "", nil
	}
	s, ok := text(raw)
	if !ok {
		return "", &ManifestRefusal{Reason: ManifestNotText, Member: key}
	}
	return s, nil
}

// RepositoryURL is the address in the manifest's repository: a string, or an
// object's url. A package.json may have either, or neither, which is "".
func (m Manifest) RepositoryURL() (string, *ManifestRefusal) {
	raw := m["repository"]
	if raw == nil || string(raw) == "null" {
		return "", nil
	}
	if s, ok := text(raw); ok {
		return s, nil
	}
	in, refused := members(raw)
	if refused != nil {
		return "", &ManifestRefusal{Reason: ManifestRepository}
	}
	if in["url"] == nil {
		return "", nil
	}
	s, ok := text(in["url"])
	if !ok {
		return "", &ManifestRefusal{Reason: ManifestNotText, Member: "repository.url"}
	}
	return s, nil
}

// Dist reads the manifest's dist, which npm's client always sends with both hashes
// (libnpmpublish).
func (m Manifest) Dist() (Dist, *ManifestRefusal) {
	raw := m["dist"]
	if raw == nil {
		return Dist{}, &ManifestRefusal{Reason: ManifestNoDist}
	}
	in, refused := members(raw)
	if refused != nil {
		return Dist{}, refused
	}
	shasum, hasSum := text(in["shasum"])
	integrity, hasIntegrity := text(in["integrity"])
	if !hasSum || !hasIntegrity {
		return Dist{}, &ManifestRefusal{Reason: ManifestNoHash}
	}
	if sum, err := hex.DecodeString(shasum); err != nil || len(sum) != sha1.Size {
		return Dist{}, &ManifestRefusal{Reason: ManifestShasum, Got: shasum}
	}
	encoded, ok := strings.CutPrefix(integrity, integrityPrefix)
	if !ok || strings.ContainsAny(encoded, " ?") {
		return Dist{}, &ManifestRefusal{Reason: ManifestIntegrity, Got: integrity}
	}
	if sum, err := base64.StdEncoding.DecodeString(encoded); err != nil || len(sum) != sha512.Size {
		return Dist{}, &ManifestRefusal{Reason: ManifestIntegrityHash, Got: integrity}
	}
	return Dist{Shasum: shasum, Integrity: integrity}, nil
}

// text is a JSON string's value.
func text(raw json.RawMessage) (string, bool) {
	var s *string
	if raw == nil || json.Unmarshal(raw, &s) != nil || s == nil {
		return "", false
	}
	return *s, true
}

// members are a JSON object's, by their exact names.
func members(raw json.RawMessage) (Manifest, *ManifestRefusal) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, &ManifestRefusal{Reason: ManifestMalformed, Err: err}
	}
	if m == nil {
		return nil, &ManifestRefusal{Reason: ManifestNull, Got: string(bytes.TrimSpace(raw))}
	}
	return m, nil
}
