package fidelity

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The origin captured URLs start with. Requests are recorded without it.
const githubAPI = "https://api.github.com"

// Normalise turns a capture into a recording (docs/fidelity.md): it numbers
// every ID, node ID, SHA and cursor GitHub gave by first appearance, ranks
// every timestamp, and replaces each with its placeholder, in responses and in
// the requests that send them back. dir is the capture's directory as the
// recording should name it.
func Normalise(c *Capture, dir string) (*Recording, error) {
	n := newNormaliser()
	for _, f := range c.Files {
		if f.Kind != "exchange" {
			continue
		}
		body, err := decodeBody(f.Response.Body)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Base, err)
		}
		if onAPI(f) {
			n.collect("", body)
		} else {
			n.collectStamps(f, body)
		}
		if lm := f.Response.Header(headerLastModified); lm != "" {
			n.collect("", lm)
		}
	}
	n.rankTimes()

	r := &Recording{Header: RecordingHeader{Recording: c.Name, Capture: dir, Synthetic: c.Synthetic}}
	cause := ""
	for _, f := range c.Files {
		if f.Kind == "note" {
			cause = f.Text
			continue
		}
		s, err := n.step(f, cause)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Base, err)
		}
		r.Steps = append(r.Steps, s)
		if s.Origin != OriginAPI {
			continue // it remembers what it gave as it is normalised
		}
		// What this answer gave, a later request may send back.
		body, err := decodeBody(f.Response.Body)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Base, err)
		}
		n.give("", body)
	}
	return r, nil
}

// give marks the database IDs an answer gave, as collect numbers them: from
// then on a request path may send them back.
func (n *normaliser) give(key string, v any) {
	switch v := v.(type) {
	case map[string]any:
		for k, x := range v {
			n.give(k, x)
		}
	case []any:
		for _, e := range v {
			n.give(key, e)
		}
	case json.Number:
		if isIDKey(key) {
			n.given[v.String()] = true
		}
	}
}

type normaliser struct {
	ids, nodes, shas, cursors map[string]int
	// etags numbers GitHub's ETags by their opaque tag (without W/), in the
	// order responses gave them, so a later conditional request can send
	// the twin's tag for the same representation.
	etags   map[string]int
	moments map[int64]bool
	ranks   map[int64]int
	// given holds the database IDs the answers so far gave. A number in a
	// request's path is bound to an ID only if an earlier answer gave it: a
	// request can't send back what GitHub hasn't said yet, so a number it
	// sends first is the request's own (org-users 022 asks for organisation
	// role 1 before GET /users gives mojombo, user 1; issues-rest 062 edits
	// issue 6, a number, not ID 6). Recording version 9.
	given map[string]bool
	// own holds the SHAs a request sent before any answer gave them: the
	// capture's made-up ones (git-rest's 0123456789abcdef... for an object
	// that doesn't exist). Like a number a request sends first, they are the
	// request's own and stay as sent, in the request and in the answers that
	// quote them ("tree.sha 0123... is not a valid blob"), so the twin is
	// asked about the same SHA. Recording version 14.
	own map[string]bool
	// embedded is what embed made of each string.
	embedded map[string]string
	// What the registries gave (normalise_registry.go): upload sessions,
	// numbered, the exchanges that gave a registry token, and the URLs a
	// client can only follow, in order.
	uploads     map[string]int
	tokens      map[int]bool
	followables []followable
}

// onAPI is whether an exchange was sent to the API, not to a registry.
func onAPI(f CaptureFile) bool { return strings.HasPrefix(f.Request.URL, githubAPI) }

func newNormaliser() *normaliser {
	return &normaliser{
		ids: map[string]int{}, nodes: map[string]int{}, shas: map[string]int{}, cursors: map[string]int{}, etags: map[string]int{},
		moments: map[int64]bool{}, ranks: map[int64]int{}, given: map[string]bool{}, own: map[string]bool{}, embedded: map[string]string{},
		uploads: map[string]int{}, tokens: map[int]bool{},
	}
}

func decodeBody(raw json.RawMessage) (any, error) {
	if len(raw) == 0 {
		return nil, nil //nolint:nilnil // no body is JSON null, a value like any other
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("%w: body: %w", ErrCapture, err)
	}
	// One value and nothing after it: a text body that starts like JSON (a
	// commit's SHA as the sha media type, 8787760a...) isn't a number.
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: body: more after the first value", ErrCapture)
	}
	return v, nil
}

// keyDatabaseID is GraphQL's name for a database ID.
const keyDatabaseID = "databaseId"

// isIDKey says whether a number under this key is a database ID.
func isIDKey(key string) bool {
	return key == "id" || strings.HasSuffix(key, "_id") || key == keyDatabaseID || strings.HasSuffix(key, "DatabaseId")
}

// isNodeKey says whether a string under this key may be a node ID.
func isNodeKey(key string) bool {
	return key == "id" || key == "node_id" || strings.HasSuffix(key, "_node_id")
}

func isCursorKey(key string) bool {
	return key == "cursor" || key == "startCursor" || key == "endCursor"
}

func number(m map[string]int, v string) int {
	if k, ok := m[v]; ok {
		return k
	}
	m[v] = len(m) + 1
	return m[v]
}

// collect is the first pass: it numbers what GitHub chose, by first
// appearance (object keys in sorted order), and gathers every moment.
func (n *normaliser) collect(key string, v any) {
	switch v := v.(type) {
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(v)) {
			n.collect(k, v[k])
		}
	case []any:
		for _, e := range v {
			n.collect(key, e)
		}
	case json.Number:
		if isIDKey(key) {
			number(n.ids, v.String())
		}
	case string:
		switch {
		case isCursorKey(key):
			number(n.cursors, v)
		case timeFormat(v) != "":
			if t, err := parseTime(v); err == nil {
				n.moments[t.Unix()] = true
			}
		case shaRE.MatchString(v):
			number(n.shas, v)
		case isNodeKey(key) && isNode(v):
			number(n.nodes, v)
		}
	}
}

// rankTimes gives each distinct moment its dense rank, from 1.
func (n *normaliser) rankTimes() {
	for i, u := range slices.Sorted(maps.Keys(n.moments)) {
		n.ranks[u] = i + 1
	}
}

// value is the second pass over a response body: the normalised value.
func (n *normaliser) value(key string, v any) (any, error) {
	switch v := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for _, k := range slices.Sorted(maps.Keys(v)) {
			x, err := n.value(k, v[k])
			if err != nil {
				return nil, err
			}
			out[k] = x
		}
		return out, nil
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			x, err := n.value(key, e)
			if err != nil {
				return nil, err
			}
			out[i] = x
		}
		return out, nil
	case json.Number:
		if isIDKey(key) {
			return placeholder{class: clsID, key: n.ids[v.String()], tag: tagNum}.String(), nil
		}
		return v, nil
	case string:
		return n.str(key, v)
	}
	return v, nil
}

func (n *normaliser) str(key, v string) (string, error) {
	switch {
	case isCursorKey(key):
		return placeholder{class: clsCursor, key: n.cursors[v]}.String(), nil
	case timeFormat(v) != "":
		return n.moment(v)
	case shaRE.MatchString(v):
		return placeholder{class: clsSHA, key: number(n.shas, v)}.String(), nil
	case isNodeKey(key) && isNode(v):
		return placeholder{class: clsNode, key: n.nodes[v], tag: nodeTag(v)}.String(), nil
	case verbatimKey(key):
		return v, nil
	}
	return n.embed(v)
}

// verbatimKey says whether a string under this key is kept as GitHub wrote
// it, because it holds no ID though its digits may spell one: a label's hex
// colour ("a2eeef" beside an issue status whose id is 2), an App's client ID
// (Iv23liUPkZscxJs1XdUs's 1 is not mojombo's; card 081), a private
// repository's temp_clone_token (a random credential: "...M55L..." is not
// account 55's), and a documentation URL (the 3 of
// https://docs.github.com/v3/search is the API's version, not GitHub's
// account 3). Recording version 8 added the last two.
func verbatimKey(key string) bool {
	switch key {
	case "color", "client_id", "temp_clone_token", "documentation_url":
		return true
	}
	return false
}

func (n *normaliser) moment(v string) (string, error) {
	t, err := parseTime(v)
	if err != nil {
		return "", err
	}
	return placeholder{class: clsTime, key: n.ranks[t.Unix()], tag: timeFormat(v)}.String(), nil
}

// embed replaces SHAs, and digit runs that are known IDs, inside a string
// such as a URL. Other digits (numbers, pages) are kept.
//
// A capture has most strings many times, and what one becomes stays so: the
// IDs are all known before the first step, and a SHA or a cursor keeps the
// number it first gets.
func (n *normaliser) embed(s string) (string, error) {
	if done, ok := n.embedded[s]; ok {
		return done, nil
	}
	done, err := n.embedIDs(s, func(string) bool { return true })
	if err == nil {
		n.embedded[s] = done
	}
	return done, err
}

// embedIDs is embed with only the IDs bindable says may be bound: in a
// request's path, those an earlier answer gave (given).
func (n *normaliser) embedIDs(s string, bindable func(string) bool) (string, error) {
	if strings.Contains(s, "{{") {
		return "", fmt.Errorf("%w: a string contains the placeholder marker: %q", ErrCapture, s)
	}
	// The capture library redacts the caller's address (docs/raw-captures.md);
	// any address matches it.
	s = strings.ReplaceAll(s, "<client ip>", placeholder{class: clsIP}.String())
	// The request ID a message quotes (a rate limit's, "...please include the
	// request ID CE8C:1AE56A:..."), format only, as the
	// X-GitHub-Request-Id header is.
	s = requestIDInRE.ReplaceAllString(s, "request ID "+placeholder{class: clsRequestID}.String())
	// A REST list's keyset cursors in a URL (the issue list's Link, and the
	// requests that follow it), kept URL-encoded as sent. GET /user/repos'
	// before is a timestamp, not a cursor (captured: org-reads), and is kept
	// as the request sent it, as since is.
	s = urlCursorRE.ReplaceAllStringFunc(s, func(m string) string {
		at := strings.IndexByte(m, '=') + 1
		if isTimestamp(m[at:]) {
			return m
		}
		return m[:at] + placeholder{class: clsCursor, key: number(n.cursors, m[at:])}.String()
	})
	s = shaInRE.ReplaceAllStringFunc(s, func(m string) string {
		if n.own[m] {
			return m
		}
		return placeholder{class: clsSHA, key: number(n.shas, m)}.String()
	})
	// Page sizes and page numbers are never IDs, though GitHub's first users
	// have IDs 1 to 3 (per_page=1 would bind to mojombo), and a timestamp's
	// digits aren't either. since stays an ID otherwise: on /users and
	// /organizations it is one.
	s = sinceRE.ReplaceAllStringFunc(s, n.sinceBefore)
	keep := pageParamRE.FindAllStringIndex(s, -1)
	// A digest is content, though its digits may spell an ID.
	keep = append(keep, digestRE.FindAllStringIndex(s, -1)...)
	for _, m := range sinceRE.FindAllStringIndex(s, -1) {
		if isTimestamp(s[m[0]+len("?since=") : m[1]]) {
			keep = append(keep, m)
		}
	}
	return replaceRuns(s, digitsRE, keep, func(m string) (string, bool) {
		k, ok := n.ids[m]
		return placeholder{class: clsID, key: k}.String(), ok && bindable(m)
	}), nil
}

// sinceBefore writes a since that is no ID but one less than a known one as
// that ID's predecessor ({{id:4:pred}}): since is exclusive, so GitHub's
// list starts at that ID, and the replay sends one less than the twin's ID
// for it (org-users 135: GET /users?since=362317377 to start at alpha,
// 362317378). Any other since is left to the ID pass.
func (n *normaliser) sinceBefore(m string) string {
	at := strings.IndexByte(m, '=') + 1
	v := m[at:]
	if _, known := n.ids[v]; known || !allDigits(v) {
		return m
	}
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return m
	}
	k, ok := n.ids[strconv.FormatInt(id+1, 10)]
	if !ok {
		return m
	}
	return m[:at] + placeholder{class: clsID, key: k, tag: tagPred}.String()
}

func allDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return s != ""
}

// replaceRuns replaces each match that sits outside placeholders' braces and
// the spans keep names, and for which f says so, leaving placeholders already
// written alone.
func replaceRuns(s string, re *regexp.Regexp, keep [][]int, f func(string) (string, bool)) string {
	var b strings.Builder
	last := 0
	marks := append(placeholderRE.FindAllStringIndex(s, -1), keep...)
	for _, m := range re.FindAllStringIndex(s, -1) {
		if inside(marks, m) {
			continue
		}
		rep, ok := f(s[m[0]:m[1]])
		if !ok {
			continue
		}
		b.WriteString(s[last:m[0]])
		b.WriteString(rep)
		last = m[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

func inside(marks [][]int, m []int) bool {
	for _, k := range marks {
		if m[0] >= k[0] && m[1] <= k[1] {
			return true
		}
	}
	return false
}

func (n *normaliser) step(f CaptureFile, cause string) (Step, error) {
	s := Step{N: f.N, File: f.Base, Cause: cause, Persona: f.Persona, Kind: KindRead}
	at, err := parseTime(f.Response.Header("date"))
	if err != nil {
		return s, err
	}
	s.At = at.Format(time.RFC3339)
	if !onAPI(f) {
		if s.Origin, s.Request, err = n.registryRequest(f); err != nil {
			return s, err
		}
		if isWrite(f.Request.Method, "", nil) {
			s.Kind = KindWrite
		}
		s.Response, err = n.registryResponse(f, s.Origin)
		return s, err
	}
	if s.Request, err = n.request(f.Request); err != nil {
		return s, err
	}
	if isWrite(f.Request.Method, s.Request.Path, s.Request.Body) {
		s.Kind = KindWrite
	}
	s.Response.Status = f.Response.Status
	if s.Response.Headers, err = n.headers(f.Response.Headers); err != nil {
		return s, err
	}
	body, err := decodeBody(f.Response.Body)
	if err != nil {
		return s, err
	}
	if s.Request.Path == "/meta" {
		s.Response.Body = constants(body)
		return s, nil
	}
	s.Response.Body, err = n.value("", body)
	return s, err
}

// constants normalises GET /meta's body: GitHub-wide constants (keys, address
// ranges, host names), whose digits are never IDs, though many spell one
// ("pipelinesghubeus2", "2a0a:a440::/29" beside user 2). Only the capture
// library's address redaction is replaced.
func constants(v any) any {
	switch v := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, e := range v {
			out[k] = constants(e)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = constants(e)
		}
		return out
	case string:
		return strings.ReplaceAll(v, "<client ip>", placeholder{class: clsIP}.String())
	}
	return v
}

// isWrite says whether a request changes GitHub: any method but GET, or a
// GraphQL mutation. A POST to /graphql that isn't a mutation (a query, or a
// body that isn't one, as validation sends) changes nothing, so it is a read.
func isWrite(method, path string, body any) bool {
	if method == http.MethodGet || method == http.MethodHead {
		return false
	}
	if method == http.MethodPost && strings.HasPrefix(path, "/graphql") {
		q, _ := graphQLQuery(body)
		return strings.HasPrefix(strings.TrimSpace(q), "mutation")
	}
	return true
}

// graphQLQuery is a GraphQL request body's query, or "" if the body isn't one.
func graphQLQuery(body any) (string, bool) {
	m, ok := body.(map[string]any)
	if !ok {
		return "", false
	}
	q, ok := m["query"].(string)
	return q, ok
}

func (n *normaliser) request(r CaptureRequest) (StepRequest, error) {
	out := StepRequest{Method: r.Method}
	path, ok := strings.CutPrefix(r.URL, githubAPI)
	if !ok {
		return out, fmt.Errorf("%w: URL %q isn't on %s", ErrCapture, r.URL, githubAPI)
	}
	n.markOwn(path)
	if r.Body != nil {
		n.markOwn(string(r.Body))
	}
	var err error
	if out.Path, err = n.embedIDs(path, func(id string) bool { return n.given[id] }); err != nil {
		return out, err
	}
	for _, h := range r.Headers {
		switch h[0] {
		case "authorization":
		case "if-none-match":
			out.Headers = append(out.Headers, [2]string{h[0], n.sentETags(h[1])})
		case "if-modified-since":
			out.Headers = append(out.Headers, [2]string{h[0], n.sentDate(h[1])})
		default:
			out.Headers = append(out.Headers, h)
		}
	}
	body, err := decodeBody(r.Body)
	if err != nil {
		return out, err
	}
	out.Body = n.sent("", body)
	return out, nil
}

// sent replaces, in a request body, the cursors and node IDs GitHub gave:
// whole string values, and quoted literals inside a GraphQL query. A number
// under an ID's key (create-invitation's invitee_id) becomes the ID's
// placeholder if an earlier answer gave it, as a number in a path does.
// A SHA an earlier answer gave becomes its
// placeholder too, as one in a path does, so the replay sends the twin's
// own commit (a ref made at the main branch's tip,
// card 107); a SHA no answer gave (one the client worked out) stays. A
// noreply address's ID becomes the ID's placeholder.
func (n *normaliser) sent(key string, v any) any {
	switch v := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			if q, ok := x.(string); ok && k == "query" {
				out[k] = n.inQuery(q)
				continue
			}
			out[k] = n.sent(k, x)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = n.sent(key, x)
		}
		return out
	case json.Number:
		if k, ok := n.ids[v.String()]; ok && isIDKey(key) && n.given[v.String()] {
			return placeholder{class: clsID, key: k, tag: tagNum}.String()
		}
	case string:
		if k, ok := n.cursors[v]; ok {
			return placeholder{class: clsCursor, key: k}.String()
		}
		if k, ok := n.nodes[v]; ok {
			return placeholder{class: clsNode, key: k, tag: nodeTag(v)}.String()
		}
		if k, ok := n.shas[v]; ok && shaRE.MatchString(v) {
			return placeholder{class: clsSHA, key: k}.String()
		}
		if m := noreplyRE.FindStringSubmatch(v); m != nil && n.given[m[1]] {
			// A user's noreply address, which holds their ID (pr-bumps 165:
			// a commit's author): the twin's own address for that user.
			return placeholder{class: clsID, key: n.ids[m[1]]}.String() + v[len(m[1]):]
		}
	}
	return v
}

// markOwn marks the SHAs in a request's path or body that no answer has
// given yet (own).
func (n *normaliser) markOwn(s string) {
	for _, m := range shaInRE.FindAllString(s, -1) {
		if _, ok := n.shas[m]; !ok {
			n.own[m] = true
		}
	}
}

// noreplyRE is a GitHub noreply address with the user's ID in it.
var noreplyRE = regexp.MustCompile(`^([0-9]+)\+[A-Za-z0-9-]+@users\.noreply\.github\.com$`)

var quotedRE = regexp.MustCompile(`"([A-Za-z0-9_=+/-]+)"`)

func (n *normaliser) inQuery(q string) string {
	return quotedRE.ReplaceAllStringFunc(q, func(m string) string {
		if s, ok := n.sent("", m[1:len(m)-1]).(string); ok {
			return `"` + s + `"`
		}
		return m
	})
}

// headers normalises response headers by name (docs/fidelity.md "Headers").
func (n *normaliser) headers(hs [][2]string) ([][2]string, error) {
	var out [][2]string
	for _, h := range hs {
		v, keep, err := n.header(h[0], h[1])
		if err != nil {
			return nil, err
		}
		if keep {
			out = append(out, [2]string{h[0], v})
		}
	}
	return out, nil
}

func (n *normaliser) header(name, v string) (string, bool, error) {
	switch name {
	case headerContentLength, "x-github-edge-region":
		return "", false, nil
	case "date":
		return placeholder{class: clsDate}.String(), true, nil
	case "x-github-request-id":
		return placeholder{class: clsRequestID}.String(), true, nil
	case "x-ratelimit-remaining", "x-ratelimit-used", "x-ratelimit-reset":
		return placeholder{class: clsInt}.String(), true, nil
	case headerETag:
		tag := "strong"
		if strings.HasPrefix(v, "W/") {
			tag = "weak"
		}
		return placeholder{class: clsETag, key: number(n.etags, opaqueTag(v)), tag: tag}.String(), true, nil
	case headerLastModified:
		s, err := n.moment(v)
		return s, true, err
	case "link", headerLocation:
		s, err := n.embed(v)
		return s, true, err
	}
	return v, true, nil
}

// opaqueTag is an ETag without its weakness mark.
func opaqueTag(v string) string { return strings.TrimPrefix(v, "W/") }

// sentETags replaces, in an If-None-Match a capture sent, each ETag a
// response gave with its placeholder, keeping W/ and anything else ("*", a
// tag GitHub never gave).
func (n *normaliser) sentETags(v string) string {
	parts := strings.Split(v, ",")
	for i, p := range parts {
		t := strings.TrimSpace(p)
		weak := strings.HasPrefix(t, "W/")
		k, ok := n.etags[opaqueTag(t)]
		if !ok {
			parts[i] = t
			continue
		}
		parts[i] = placeholder{class: clsETag, key: k}.String()
		if weak {
			parts[i] = "W/" + parts[i]
		}
	}
	return strings.Join(parts, ", ")
}

// sentDate replaces an If-Modified-Since that is one of the capture's
// moments (a Last-Modified it was given) with that moment's placeholder.
// Other dates are kept: they compare the same against any history.
func (n *normaliser) sentDate(v string) string {
	t, err := parseTime(v)
	if err != nil {
		return v
	}
	if k, ok := n.ranks[t.Unix()]; ok {
		return placeholder{class: clsTime, key: k, tag: timeFormat(v)}.String()
	}
	return v
}

// isTimestamp says whether a query value, URL-encoded or not, is a timestamp.
func isTimestamp(v string) bool {
	if u, err := url.QueryUnescape(v); err == nil {
		v = u
	}
	_, err := parseTime(v)
	return err == nil
}
