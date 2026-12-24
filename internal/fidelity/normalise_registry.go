package fidelity

import (
	"encoding/base64"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A registry's exchanges are normalised by rules of their own
// (docs/fidelity.md#a-registrys-exchanges). Nearly all a registry says is what
// somebody pushed, so it is kept and compared by value: digests, sizes, tags,
// manifests, a tarball's SHA-1. What GitHub made up for the occasion isn't:
// tokens, the signed URLs of downloads, upload sessions and its own times.

// digestRE is a content digest. It is content wherever it is, over the API too.
var digestRE = regexp.MustCompile(`\bsha256:[0-9a-f]{64}\b`)

var (
	// uploadRE is an upload session's URL: its ID and, after it, any state
	// that a client is to send back unread.
	uploadRE = regexp.MustCompile(`^(.*/blobs/uploads?/)([^/?#]+)(?:\?.+)?$`)
	// ownCredentialRE and givenTokenRE are what a capture writes for the
	// credential it sent: the persona's own, or the registry token an earlier
	// exchange, by its number, gave.
	ownCredentialRE = regexp.MustCompile(`^(Basic|Bearer) <(.+) token>$`)
	givenTokenRE    = regexp.MustCompile(`^Bearer <the token of (\d+)>$`)
	schemeRE        = regexp.MustCompile(`^https?://`)
)

const (
	headerAuthorization = "authorization"
	headerContentLength = "content-length"
	headerETag          = "etag"
	headerLastModified  = "last-modified"
	headerLocation      = "location"
	headerUpload        = "docker-upload-uuid"
	headerDigest        = "docker-content-digest"

	tokenPath    = "/token"
	invalidOwner = "invalid"
)

// followable is a URL a registry gave for a client to go on at: a download's
// redirect, or an upload session.
type followable struct {
	step   int
	origin string
	url    string // as the capture has it, absolute
}

// registryRequest is the origin and the normalised request of an exchange that
// wasn't sent to the API.
func (n *normaliser) registryRequest(f CaptureFile) (string, StepRequest, error) {
	out := StepRequest{Method: f.Request.Method}
	var origin string
	if at, rest, ok := n.follows(f.Request.URL); ok {
		origin, out.Path = at.origin, placeholder{class: clsLocation, key: at.step}.String()+rest
	} else {
		reg, ok := registryAt(f.Request.URL)
		if !ok {
			return "", out, fmt.Errorf("%w: URL %q isn't on %s or a registry, nor one a registry gave", ErrCapture, f.Request.URL, githubAPI)
		}
		origin = reg.origin
		var err error
		if out.Path, err = verbatim(strings.TrimPrefix(f.Request.URL, reg.url)); err != nil {
			return "", out, err
		}
		for _, id := range slices.Sorted(maps.Keys(n.uploads)) {
			out.Path = strings.ReplaceAll(out.Path, id, placeholder{class: clsUpload, key: n.uploads[id]}.String())
		}
	}
	for _, h := range f.Request.Headers {
		v, err := h[1], error(nil)
		switch h[0] {
		case headerAuthorization:
			v, err = n.authorization(f.Persona, h[1])
		case "if-none-match":
			v = n.sentETags(h[1])
		case "if-modified-since":
			v = n.sentDate(h[1])
		}
		if err != nil {
			return "", out, err
		}
		out.Headers = append(out.Headers, [2]string{h[0], v})
	}
	body, err := decodeBody(f.Request.Body)
	if err != nil {
		return "", out, err
	}
	// A digest is of the exact bytes, so a body that was parsed, and would be
	// written again in another form, is refused.
	if _, err := registryBytes(body); err != nil {
		return "", out, err
	}
	out.Body, err = verbatimBody(body)
	return origin, out, err
}

// registryBytes is a registry request's body as it is sent: text as it is, or
// {"base64": "..."} for bytes that aren't text.
func registryBytes(body any) ([]byte, error) {
	switch b := body.(type) {
	case nil:
		return nil, nil
	case string:
		return []byte(b), nil
	case map[string]any:
		if text, ok := b["base64"].(string); ok && len(b) == 1 {
			if raw, err := base64.StdEncoding.DecodeString(text); err == nil {
				return raw, nil
			}
		}
	}
	return nil, fmt.Errorf(`%w: a registry request's body has to be its text, or {"base64": "..."}: parsed, it would have another digest`, ErrCapture)
}

// authorization is the credential of a registry's request, by where it came
// from. Anything else might be a secret, so the error doesn't repeat it.
func (n *normaliser) authorization(persona, v string) (string, error) {
	if m := givenTokenRE.FindStringSubmatch(v); m != nil {
		step, err := strconv.Atoi(m[1])
		if err != nil || !n.tokens[step] {
			return "", fmt.Errorf("%w: exchange %s gave no registry token", ErrCapture, m[1])
		}
		return "Bearer " + placeholder{class: clsToken, key: step}.String(), nil
	}
	m := ownCredentialRE.FindStringSubmatch(v)
	if m == nil || m[2] != persona && (persona != invalidOwner || m[2] != "an invalid") {
		return "", fmt.Errorf("%w: an authorization that is neither %s's own token nor one an exchange gave", ErrCapture, persona)
	}
	return m[1] + " " + placeholder{class: clsCredential}.String(), nil
}

// follows finds the last URL a registry gave that this one is, or continues with
// more of a query.
func (n *normaliser) follows(at string) (followable, string, bool) {
	for _, l := range slices.Backward(n.followables) {
		rest, ok := strings.CutPrefix(at, l.url)
		if ok && (rest == "" || rest[0] == '?' || rest[0] == '&') {
			return l, rest, true
		}
	}
	return followable{}, "", false
}

// registryResponse normalises a registry's answer, and remembers what it gave
// that a later request sends back.
func (n *normaliser) registryResponse(f CaptureFile, origin string) (StepResponse, error) {
	out := StepResponse{Status: f.Response.Status}
	for _, h := range f.Response.Headers {
		v, keep, err := n.registryHeader(f, h[0], h[1])
		if err != nil {
			return out, err
		}
		if keep {
			out.Headers = append(out.Headers, [2]string{h[0], v})
		}
	}
	if location := f.Response.Header(headerLocation); location != "" {
		if err := n.gaveLocation(f, origin, location); err != nil {
			return out, err
		}
	}
	body, err := decodeBody(f.Response.Body)
	if err != nil {
		return out, err
	}
	if m, ok := body.(map[string]any); ok {
		body, err = n.served(f, m)
	} else {
		body, err = verbatimBody(body)
	}
	out.Body = body
	return out, err
}

func (n *normaliser) registryHeader(f CaptureFile, name, v string) (string, bool, error) {
	switch name {
	case headerContentLength:
		// All a HEAD says of the size of what a digest names.
		return v, f.Request.Method == http.MethodHead && f.Response.Header(headerDigest) != "", nil
	case headerETag:
		if digestRE.MatchString(v) {
			return v, true, nil
		}
		return n.header(name, v)
	case "x-github-edge-region", "date", "x-github-request-id", headerLastModified:
		return n.header(name, v)
	case headerUpload:
		return placeholder{class: clsUpload, key: number(n.uploads, v)}.String(), true, nil
	case headerLocation:
		s, err := n.location(f.Response.Status, v)
		return s, true, err
	}
	s, err := verbatim(v)
	return s, true, err
}

// location is a registry's Location: a redirect's is signed, all of it but its
// scheme and the digest of what it leads to, an upload's has the session's ID,
// and any other is by value.
func (n *normaliser) location(status int, v string) (string, error) {
	if strings.Contains(v, "{{") {
		return "", errMarker(v)
	}
	signed := placeholder{class: clsSigned}.String()
	if redirects(status) {
		var b strings.Builder
		last := len(schemeRE.FindString(v))
		b.WriteString(v[:last])
		for _, m := range digestRE.FindAllStringIndex(v, -1) {
			if m[0] > last {
				b.WriteString(signed)
			}
			b.WriteString(v[m[0]:m[1]])
			last = m[1]
		}
		if last < len(v) {
			b.WriteString(signed)
		}
		return b.String(), nil
	}
	if m := uploadRE.FindStringSubmatch(v); m != nil {
		out := m[1] + placeholder{class: clsUpload, key: number(n.uploads, m[2])}.String()
		if strings.Contains(v, "?") {
			out += "?" + signed
		}
		return out, nil
	}
	return verbatim(v)
}

func redirects(status int) bool { return status >= 300 && status < 400 }

// gaveLocation remembers a Location a client can only follow, not write itself.
func (n *normaliser) gaveLocation(f CaptureFile, origin, location string) error {
	if !redirects(f.Response.Status) && !uploadRE.MatchString(location) {
		return nil
	}
	at, err := resolve(f.Request.URL, location)
	if err != nil {
		return err
	}
	n.followables = append(n.followables, followable{f.N, origin, at})
	return nil
}

// resolve is a Location as a client goes to it from a URL.
func resolve(from, location string) (string, error) {
	if schemeRE.MatchString(location) {
		return location, nil // as it is, for the request that follows it is too
	}
	base, err := url.Parse(from)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrCapture, err)
	}
	if strings.HasPrefix(location, "/") && !strings.HasPrefix(location, "//") {
		return base.Scheme + "://" + base.Host + location, nil
	}
	return "", fmt.Errorf("%w: a Location that is neither a URL nor a path from the root: %q", ErrCapture, location)
}

// served normalises a registry's JSON object: the token /token gives and the
// times GitHub stamps are its own, and the rest is content.
func (n *normaliser) served(f CaptureFile, body map[string]any) (any, error) {
	out := make(map[string]any, len(body))
	for _, k := range slices.Sorted(maps.Keys(body)) {
		if asksToken(f.Request.URL) && (k == "token" || k == "access_token") {
			out[k] = placeholder{class: clsToken}.String()
			n.tokens[f.N] = true
			continue
		}
		v, err := verbatimBody(body[k])
		if err != nil {
			return nil, err
		}
		out[k] = v
	}
	for _, s := range stamps(f.Request.URL, body) {
		v, err := n.moment(s.value)
		if err != nil {
			return nil, err
		}
		s.put(out, v)
	}
	return out, nil
}

// asksToken is whether a captured URL is the container registry's /token.
func asksToken(at string) bool {
	path, ok := strings.CutPrefix(at, githubContainer)
	path, _, _ = strings.Cut(path, "?")
	return ok && path == tokenPath
}

// stamp is a time GitHub put in a registry's answer: under a member, or in the
// object that is that member's value.
type stamp struct{ member, key, value string }

func (s stamp) put(body map[string]any, v string) {
	if s.key == "" {
		body[s.member] = v
		return
	}
	body[s.member].(map[string]any)[s.key] = v //nolint:forcetypeassert // stamps found it there
}

// stamps are the times GitHub stamped in a registry's JSON object: when a token
// was issued, and when a packument and each of its versions was published. Any
// other, such as the date in an image's config, was pushed.
func stamps(at string, body map[string]any) []stamp {
	members := []string{"issued_at"}
	if strings.HasPrefix(at, githubNPM+"/") {
		members = []string{"modified", "time"}
	} else if !asksToken(at) {
		return nil
	}
	var out []stamp
	for _, m := range members {
		switch v := body[m].(type) {
		case string:
			if timeFormat(v) != "" {
				out = append(out, stamp{m, "", v})
			}
		case map[string]any:
			for _, k := range slices.Sorted(maps.Keys(v)) {
				if s, ok := v[k].(string); ok && timeFormat(s) != "" {
					out = append(out, stamp{m, k, s})
				}
			}
		}
	}
	return out
}

// collectStamps gathers the moments of a registry's answer (collect).
func (n *normaliser) collectStamps(f CaptureFile, body any) {
	m, _ := body.(map[string]any)
	for _, s := range stamps(f.Request.URL, m) {
		n.collect("", s.value)
	}
}

func errMarker(s string) error {
	return fmt.Errorf("%w: a string contains the placeholder marker: %q", ErrCapture, s)
}

// verbatim is a string kept by value, but for the address the capture library
// redacts.
func verbatim(s string) (string, error) {
	if strings.Contains(s, "{{") {
		return "", errMarker(s)
	}
	return strings.ReplaceAll(s, "<client ip>", placeholder{class: clsIP}.String()), nil
}

func verbatimBody(v any) (any, error) {
	switch v := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			kept, err := verbatimBody(x)
			if err != nil {
				return nil, err
			}
			out[k] = kept
		}
		return out, nil
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			kept, err := verbatimBody(x)
			if err != nil {
				return nil, err
			}
			out[i] = kept
		}
		return out, nil
	case string:
		return verbatim(v)
	}
	return v, nil
}
