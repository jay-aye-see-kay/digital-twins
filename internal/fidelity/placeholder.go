package fidelity

import (
	"encoding/base64"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// A placeholder stands in a recording for a value GitHub chose: an ID, a node
// ID, a SHA, a timestamp, a cursor, or a per-request header value. It is
// written {{class:key:tag}} inside a JSON string (docs/fidelity.md):
//
//	{{id:3}}           the 3rd distinct database ID, inside a string (a URL)
//	{{id:3:num}}       the same ID, as a whole JSON number
//	{{id:3:pred}}      one less than the 3rd ID, in a request: an exclusive
//	                   since that GitHub's list starts after (since=N-1)
//	{{node:5:PR}}      the 5th distinct node ID; GitHub's type prefix was PR
//	{{node:6:legacy-User}}  the 6th, a legacy node ID ("04:User1", base64)
//	                   of the type User
//	{{sha:2}}          the 2nd distinct commit or object SHA
//	{{time:17:iso}}    the 17th distinct moment, in chronological order, as
//	                   ISO 8601 with Z and whole seconds
//	{{cursor:4}}       the 4th distinct connection cursor
//	{{etag:2:strong}}  the 2nd distinct ETag (by its tag without W/), strong
//	                   or weak; {{etag:2}} in an If-None-Match a capture sent
//	{{date}}           an HTTP date header (format only)
//	{{int}}            an integer that varies per request (format only)
//	{{request-id}}     GitHub's request ID (format only)
//
// and, on a registry's origin (normalise_registry.go):
//
//	{{upload:1}}       the 1st distinct upload session's ID
//	{{signed}}         a part of a signed URL, or of an upload's state (any text)
//	{{token}}          the registry token /token gave (any); {{token:12}} in a
//	                   request, the one step 12 gave
//	{{credential}}     in a request, the persona's GitHub token
//	{{location:12}}    in a request, the URL in step 12's Location
//
// Keys of id, node, sha, cursor and etag are numbered by first appearance in the
// capture, so "the same ID in two places" survives normalisation. Time keys
// are dense ranks, so order and equality survive and values don't.
type placeholder struct {
	class string
	key   int
	tag   string
}

// Placeholder classes.
const (
	clsID        = "id"
	clsNode      = "node"
	clsSHA       = "sha"
	clsTime      = "time"
	clsCursor    = "cursor"
	clsETag      = "etag"
	clsDate      = "date"
	clsInt       = "int"
	clsRequestID = "request-id"
	clsIP        = "ip" // the capture library's "<client ip>" redaction
	// The registries'.
	clsUpload     = "upload"
	clsSigned     = "signed"
	clsToken      = "token"
	clsCredential = "credential"
	clsLocation   = "location"

	tagNum  = "num"
	tagPred = "pred" // one less than the ID, in a request's since
)

// Timestamp formats a time placeholder records.
const (
	fmtISO         = "iso"           // 2026-11-29T04:01:39Z
	fmtISOMillis   = "iso-ms"        // 2026-11-29T04:01:39.000Z
	fmtISOOffset   = "iso-offset"    // 2026-11-29T15:01:39+11:00
	fmtISOMsOffset = "iso-ms-offset" // 2026-11-29T15:01:39.000+11:00
	fmtHTTP        = "http"          // Sun, 29 Nov 2026 04:01:39 GMT
)

func (p placeholder) String() string {
	var b strings.Builder
	b.WriteString("{{")
	b.WriteString(p.class)
	if p.key > 0 {
		b.WriteString(":" + strconv.Itoa(p.key))
	}
	if p.tag != "" {
		b.WriteString(":" + p.tag)
	}
	b.WriteString("}}")
	return b.String()
}

var (
	placeholderRE = regexp.MustCompile(`\{\{([a-z-]+)(?::(\d+))?(?::([A-Za-z-]+))?\}\}`)
	wholeRE       = regexp.MustCompile(`^` + placeholderRE.String() + `$`)
	isoRE         = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})$`)
	httpDateRE    = regexp.MustCompile(`^[A-Z][a-z]{2}, \d{2} [A-Z][a-z]{2} \d{4} \d{2}:\d{2}:\d{2} GMT$`)
	shaRE         = regexp.MustCompile(`^[0-9a-f]{40}$`)
	shaInRE       = regexp.MustCompile(`\b[0-9a-f]{40}\b`)
	digitsRE      = regexp.MustCompile(`\d+`)
	urlCursorRE   = regexp.MustCompile(`[?&](?:after|before)=[^&>]+`)
	pageParamRE   = regexp.MustCompile(`[?&](?:per_page|page)=\d+`)
	sinceRE       = regexp.MustCompile(`[?&]since=[^&>]+`)
	nodeRE        = regexp.MustCompile(`^([A-Za-z]+)_[A-Za-z0-9_=-]+$`)
	requestIDRE   = regexp.MustCompile(`^[0-9A-F]+(:[0-9A-F]+)+$`)
	requestIDInRE = regexp.MustCompile(`\brequest ID [0-9A-F]+(?::[0-9A-F]+)+\b`)
	intRE         = regexp.MustCompile(`^-?\d+$`)
	etagRE        = regexp.MustCompile(`^(W/)?"[^"]*"$`)
	ipRE          = regexp.MustCompile(`^[0-9A-Fa-f.:]+$`)
)

// tagLegacy starts the tag of a legacy node ID's placeholder: legacy- and
// the type the ID names (recording version 9).
const tagLegacy = "legacy-"

// isNode says whether a string looks like a node ID, in the current format
// or the legacy one.
func isNode(s string) bool {
	_, legacy := legacyNodeType(s)
	return legacy || nodeRE.MatchString(s)
}

// nodeTag is a node ID's placeholder tag: its type prefix (PR), or, for a
// legacy ID, legacy- and its type (legacy-User).
func nodeTag(s string) string {
	if t, ok := legacyNodeType(s); ok {
		return tagLegacy + t
	}
	return nodeRE.FindStringSubmatch(s)[1]
}

// legacyNodeType is the type a legacy node ID names: GitHub's IDs from
// before 2021 are standard base64 of "0", the type name's length, ":", the
// type and the rest ("MDQ6VXNlcjE=" is "04:User1", "MDEyOk9yZ2FuaXphdGlvbjgx"
// "012:Organization81", "MDY6Q29tbWl0..." "06:Commit<repository>:<sha>").
// GitHub's oldest accounts and old commits keep them (card 086).
func legacyNodeType(s string) (string, bool) {
	if !legacyRE.MatchString(s) {
		return "", false
	}
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return "", false
	}
	m := legacyBodyRE.FindSubmatch(raw)
	if m == nil || string(m[1]) != strconv.Itoa(len(m[2])) {
		return "", false
	}
	return string(m[2]), true
}

var (
	legacyRE     = regexp.MustCompile(`^MD[A-Za-z0-9+/]+=*$`)
	legacyBodyRE = regexp.MustCompile(`^0(\d+):([A-Z][A-Za-z]*)`)
)

// parseWhole reports the placeholder a whole string is, if it is one.
func parseWhole(s string) (placeholder, bool) {
	m := wholeRE.FindStringSubmatch(s)
	if m == nil {
		return placeholder{}, false
	}
	return fromMatch(m), true
}

func fromMatch(m []string) placeholder {
	p := placeholder{class: m[1], tag: m[3]}
	if m[2] != "" {
		p.key, _ = strconv.Atoi(m[2])
	}
	return p
}

// timeFormat names the format of a timestamp string, or "" if it isn't one.
func timeFormat(s string) string {
	if m := isoRE.FindStringSubmatch(s); m != nil {
		switch {
		case m[1] == "" && m[2] == "Z":
			return fmtISO
		case m[2] == "Z":
			return fmtISOMillis
		case m[1] == "":
			return fmtISOOffset
		default:
			return fmtISOMsOffset
		}
	}
	if httpDateRE.MatchString(s) {
		return fmtHTTP
	}
	return ""
}

// parseTime reads a timestamp in any format timeFormat names.
func parseTime(s string) (time.Time, error) {
	if httpDateRE.MatchString(s) {
		t, err := time.Parse(time.RFC1123, s)
		if err != nil {
			return t, fmt.Errorf("%w: %q: %w", ErrCapture, s, err)
		}
		return t.UTC(), nil
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return t, fmt.Errorf("%w: %q: %w", ErrCapture, s, err)
	}
	return t.UTC(), nil
}
