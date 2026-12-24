package rest

import (
	"cmp"
	"errors"
	"net/http"
	"slices"
	"strings"
)

// Media types: what a REST request asks for in Accept
// (docs/rest-pull-requests.md#media-types). GitHub serves the default JSON
// for its default types, and for some operations other representations
// chosen by a "param" in its own media type, application/vnd.github.v3.diff
// say. The twin parses Accept on every request it serves: the default is
// served as before, a param the twin implements for the operation is
// served, and any other GitHub media type is the twin's 501, so a consumer
// never gets JSON it didn't ask for.

// errTextBody is what an operation returns after putting a text
// representation (a pull request's diff or patch) on the exchange: the
// generated server can only write JSON, so apiError writes it instead.
var errTextBody = errors.New("text representation")

// opPullsGet is GET /repos/{owner}/{repo}/pulls/{pull_number}, and
// opPullsList GET /repos/{owner}/{repo}/pulls.
const (
	opPullsGet  = "pulls/get"
	opPullsList = "pulls/list"
)

// The issue reads that serve mediaRaw and mediaFull.
const (
	opIssuesGet          = "issues/get"
	opIssuesGetParent    = "issues/get-parent"
	opIssuesList         = "issues/list"
	opIssuesListForOrg   = "issues/list-for-org"
	opIssuesListForRepo  = "issues/list-for-repo"
	opIssuesListForUser  = "issues/list-for-authenticated-user"
	opIssuesListSub      = "issues/list-sub-issues"
	opIssuesListBlockers = "issues/list-dependencies-blocked-by"
	opIssuesListBlocked  = "issues/list-dependencies-blocking"
)

// The params the twin serves as text, on opPullsGet.
const (
	mediaDiff  = "diff"
	mediaPatch = "patch"
	mediaSHA   = "sha"
)

// mediaStar is the star media type (application/vnd.github.star+json), which
// adds when each star was made to the lists of stars (card 069): each item
// is {starred_at, user} or {starred_at, repo}, written past the encoder.
const mediaStar = "star"

// The operations that serve mediaStar.
const (
	opStargazers      = "activity/list-stargazers-for-repo"
	opStarredByViewer = "activity/list-repos-starred-by-authenticated-user"
	opStarredByUser   = "activity/list-repos-starred-by-user"
)

// servesStar is whether the operation serves mediaStar.
func servesStar(opID string) bool {
	switch opID {
	case opStargazers, opStarredByViewer, opStarredByUser:
		return true
	}
	return false
}

// The params that choose which representations of a comment's body an issue
// comment carries (card 094, captured: media-types 54 and 55): raw is body
// (the default), text is body_text, html is body_html, and full is all
// three.
const (
	mediaRaw  = "raw"
	mediaText = "text"
	mediaHTML = "html"
	mediaFull = "full"
)

// servesBody is whether the operation serves a body param: all four on the
// issue comment operations and a pull request's reads (card 270; captured:
// media-types 47 to 51), and raw and full on an issue's reads. An issue's
// text and html stay 501: a comment then leaves body out and a pull request
// keeps it (both captured), and nothing says which an issue does.
func servesBody(p, opID string) bool {
	switch p {
	case mediaRaw, mediaText, mediaHTML, mediaFull:
	default:
		return false
	}
	switch opID {
	case opIssuesGetComment, opIssuesListComments, opIssuesListCommentsRepo, opIssuesCreateComment, opIssuesUpdateComment, opIssuesPinComment,
		opPullsGet, opPullsList:
		return true
	case opIssuesGet, opIssuesGetParent, opIssuesList, opIssuesListForOrg, opIssuesListForRepo, opIssuesListForUser,
		opIssuesListSub, opIssuesListBlockers, opIssuesListBlocked:
		return p == mediaRaw || p == mediaFull
	}
	return false
}

// githubMedia is the prefix of GitHub's own media types.
const githubMedia = "application/vnd.github"

// mediaChoice is what a request's Accept asks of an operation.
type mediaChoice struct {
	// param is the text representation served: mediaDiff or mediaPatch on a
	// pull request, "" for the operation's JSON.
	param string
	// header is X-GitHub-Media-Type, which GitHub builds from the Accept it
	// read, whatever it then served (captured, card 042): the API version,
	// the params joined by dots (previews included), and the format suffix.
	header string
	// contentType is a text representation's Content-Type: the media ranges
	// as asked for, without their parameters, joined by commas.
	contentType string
	// bodies are the body params (raw, text, html, full) an operation that
	// serves them was asked for, in the order asked.
	bodies []string
	// unsupported names the media type to put in the twin's 501.
	unsupported string
	// notAcceptable is set when GitHub answers 415: no range it can read.
	notAcceptable bool
}

// negotiate reads a request's Accept headers for an operation. Each media
// range is read without its parameters (charset, q). What GitHub does, as
// captured on the test org (docs/rest-pull-requests.md#media-types):
//
//   - JSON, */* and application/* are acceptable, and so are GitHub's own
//     types; with none of these in the header (text/html alone) it is a 415.
//   - application/vnd.github[.v3].<param>[+json|+xml] names a param. All the
//     params of all the ranges count together: a diff or a patch anywhere
//     in the header is served as text (the first one named) on a pull
//     request, and ignored (the JSON) on operations that have none.
//   - A preview, application/vnd.github.<name>-preview, is ignored for what
//     is served, but echoed in the media type header. So are v4 and an xml
//     format: the body stays JSON.
//   - sha on a pull request is JSON.
//
// The twin serves the body params (raw, text, html, full) where servesBody
// says, and not a param that changes the
// body anywhere else, nor one it has never seen GitHub answer: that is the
// 501, so a consumer never gets JSON it didn't ask for.
func negotiate(accept []string, opID string) mediaChoice {
	var a acceptRanges
	for _, value := range accept {
		for raw := range strings.SplitSeq(value, ",") {
			raw, _, _ = strings.Cut(raw, ";")
			if raw = strings.TrimSpace(raw); raw != "" && !a.add(raw) {
				return mediaChoice{unsupported: raw}
			}
		}
	}
	var c mediaChoice
	if len(a.ranges) > 0 && !a.sawGitHub && !a.sawAnyType && !a.sawJSON {
		c.notAcceptable, c.header = true, "unknown"
		return c
	}
	c.readParams(a, opID)
	version, format := a.version, a.format
	if version == "" {
		version = "v3"
	}
	c.header = "github." + version
	if len(a.tokens) > 0 {
		c.header += "; param=" + strings.Join(a.tokens, ".")
	}
	if !a.sawGitHub && (len(a.ranges) == 0 || a.sawAnyType) {
		format = "json"
	}
	if format != "" {
		c.header += "; format=" + format
	}
	c.contentType = strings.Join(a.ranges, ",")
	return c
}

// readParams reads the params of all the ranges for an operation: the text
// representation it serves, the body params, or the first param it doesn't
// serve (unsupported, while the header is still built).
func (c *mediaChoice) readParams(a acceptRanges, opID string) {
	for _, p := range a.tokens {
		switch {
		case strings.HasSuffix(p, "-preview"):
		case p == mediaSHA && opID == opPullsGet:
		case servesParam(p, opID):
			if c.param == "" {
				c.param = p
			}
		case p == mediaDiff || p == mediaPatch:
			// Ignored where not served: GitHub answers JSON (captured
			// media-types 063, the rate limit).
		case servesBody(p, opID):
			c.bodies = append(c.bodies, p)
		default:
			// The header is still built: a search refuses the media type
			// only after its query (refuseMedia).
			if c.unsupported == "" {
				c.unsupported = a.owner[p]
			}
		}
	}
}

// servesParam is whether an operation serves a media type's param as its
// representation, the first one asked for winning.
func servesParam(p, opID string) bool {
	switch p {
	case mediaDiff, mediaPatch:
		return opID == opPullsGet || opID == opReposGetCommit || opID == opReposCompare
	case mediaSHA:
		return opID == opReposGetCommit // the commit's SHA (card 109; captured media-types 056)
	case mediaRaw:
		// A blob's bytes (card 108; captured git-rest 084), a file's (card
		// 111; 285).
		return opID == opGitGetBlob || opID == opReposGetContent || opID == opReposGetReadme || opID == opReposGetReadmeD
	case mediaObject:
		return opID == opReposGetContent // a directory as an object (card 111; 286)
	case mediaStar:
		return servesStar(opID)
	}
	return false
}

// acceptRanges is what the media ranges of an Accept said, together.
type acceptRanges struct {
	ranges     []string
	tokens     []string          // every param, previews included
	owner      map[string]string // the range each param came from
	version    string
	format     string
	sawGitHub  bool
	sawAnyType bool // */* or application/*
	sawJSON    bool
}

// add reads one media range, and reports false for one of GitHub's the twin
// can't read.
func (a *acceptRanges) add(raw string) bool {
	a.ranges = append(a.ranges, raw)
	t := strings.ToLower(raw)
	switch {
	case t == "*/*" || t == "application/*":
		a.sawAnyType = true
	case t == "application/json":
		a.sawJSON = true
	case strings.HasPrefix(t, githubMedia):
		a.sawGitHub = true
		v, ps, f, ok := parseGitHubMedia(t)
		if !ok {
			return false
		}
		if a.version == "" {
			a.version = v
		}
		if a.format == "" {
			a.format = f
		}
		if a.owner == nil {
			a.owner = map[string]string{}
		}
		for _, p := range ps {
			if !slices.Contains(a.tokens, p) {
				a.tokens = append(a.tokens, p)
				a.owner[p] = raw
			}
		}
	}
	return true
}

// parseGitHubMedia reads one of GitHub's media types (lower case, no
// parameters): its API version if it names one (v3, v4), its params (a
// preview first, then what it asks for), its format suffix, and false for
// one the twin can't read.
func parseGitHubMedia(t string) (version string, params []string, format string, ok bool) {
	rest := strings.TrimPrefix(t, githubMedia)
	if i := strings.LastIndexByte(rest, '+'); i >= 0 {
		format = rest[i+1:]
		if format != "json" && format != "xml" {
			return "", nil, "", false
		}
		rest = rest[:i]
	}
	if rest == "" {
		return "", nil, format, true
	}
	if !strings.HasPrefix(rest, ".") {
		return "", nil, "", false
	}
	parts := strings.Split(rest[1:], ".")
	if isAPIVersion(parts[0]) {
		version, parts = parts[0], parts[1:]
	}
	// A preview, then at most one param.
	if len(parts) > 2 || len(parts) == 2 && !strings.HasSuffix(parts[0], "-preview") {
		return "", nil, "", false
	}
	if slices.Contains(parts, "") {
		return "", nil, "", false
	}
	return version, parts, format, true
}

// isAPIVersion says whether a media type's part names an API version (v3,
// v4), which GitHub reads as the media type's version.
func isAPIVersion(s string) bool {
	if len(s) < 2 || s[0] != 'v' {
		return false
	}
	for _, c := range s[1:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// mediaWriter puts X-GitHub-Media-Type on every response of an operation
// after Accept was read, an error's too, and an API's 301 with its JSON body
// (captured: git-rest 657), but not another redirect's (captured: a 302 has
// none) or a 304's (conditional.go).
type mediaWriter struct {
	http.ResponseWriter
	header string
}

func (w *mediaWriter) WriteHeader(code int) {
	if (code < http.StatusMultipleChoices || code >= http.StatusBadRequest || code == http.StatusMovedPermanently) && w.Header().Get("X-Github-Media-Type") == "" {
		w.Header().Set("X-Github-Media-Type", w.header)
	}
	w.ResponseWriter.WriteHeader(code)
}

// writeMediaNotImplemented is the twin's 501 for a media type: the
// operation's not-implemented body, naming the media type.
func writeMediaNotImplemented(w http.ResponseWriter, op operation, media string) {
	writeJSON(w, http.StatusNotImplemented, errorBody{
		Message:          "not implemented: media type " + media,
		DocumentationURL: op.docs,
		Operation:        op.id,
		Status:           "501",
	})
}

// textBody is a body an operation writes itself, past the generated
// server's encoder: a pull request's diff or patch, GET /zen's and
// GET /octocat's text, and the JSON of GET /rate_limit and GET /meta, whose
// keys and order the generated types can't hold.
type textBody struct {
	contentType string // the whole Content-Type header
	body        string
	// link is the Link header of a page; status is 200 when zero, and a 204
	// has no body or Content-Type.
	link   string
	status int
}

// write sends it with its Content-Type; X-GitHub-Media-Type is the
// mediaWriter's. The caching headers are added after, as for JSON
// (conditional.go).
func (b *textBody) write(w http.ResponseWriter) {
	if b.link != "" {
		w.Header().Set("Link", b.link)
	}
	if b.status == http.StatusNoContent {
		w.WriteHeader(b.status)
		return
	}
	w.Header().Set("Content-Type", b.contentType)
	w.WriteHeader(cmp.Or(b.status, http.StatusOK))
	_, _ = w.Write([]byte(b.body))
}
