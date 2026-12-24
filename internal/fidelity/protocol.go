package fidelity

import (
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
)

// protocolMilestone is the milestone the registries' protocols belong to.
const protocolMilestone = 8

// protocolRequest is a request of a registry's protocol that docs/packages.md has
// in scope. No description of GitHub's lists them, so this does.
type protocolRequest struct {
	origin string
	id     string
	method string
	path   *regexp.Regexp // of the path and query
	accept string         // only a request whose Accept has it, if set; "!" and it, one whose hasn't
	// answers are the statuses above 399 that a viewer who may gets all the same.
	answers []int
	// anyone is that nobody is refused it, so there is no refusal to record.
	anyone bool
	// appends are the events it causes, as an operation's in the operations table:
	// the lab leaves out the acts a replayed request makes (claimed).
	appends []eventlog.Type
}

const mediaShortPackument = "application/vnd.npm.install-v1+json"

// protocolRequests lists what is in scope, by registry. The first that matches is
// the request's.
func protocolRequests() []protocolRequest {
	const (
		repo    = `^/v2/.+/`
		upload  = repo + `blobs/uploads?/[^/?]+(\?|$)`
		pkg     = `(@|%40)[^/%]+(/|%2[fF])[^/?]+`
		distTag = `^/-/package/` + pkg + `/dist-tags`
	)
	at := func(origin, id, method, path string) protocolRequest {
		return protocolRequest{origin: origin, id: id, method: method, path: regexp.MustCompile(path)}
	}
	inContainer := func(id, method, path string) protocolRequest { return at(OriginContainer, id, method, path) }
	inNPM := func(id, method, path string) protocolRequest { return at(OriginNPM, id, method, path) }

	download := inContainer("download", http.MethodGet, `^`+downloadPath+`$`)
	download.anyone = true
	referrers := inContainer("referrers", http.MethodGet, repo+`referrers/`)
	referrers.answers = []int{http.StatusNotFound}
	remove := inContainer("delete", http.MethodDelete, repo+`(manifests|blobs)/`)
	remove.answers = []int{http.StatusMethodNotAllowed}
	push := inContainer("push-manifest", http.MethodPut, repo+`manifests/`)
	push.appends = []eventlog.Type{pkgdomain.TypeContainerManifestPushed}

	tarball := inNPM("download", http.MethodGet, `^`+downloadPath+`$`)
	tarball.anyone = true
	ping := inNPM("ping", http.MethodGet, `^/-/ping$`)
	ping.anyone = true
	short, full := inNPM("packument-abbreviated", http.MethodGet, `^/`+pkg+`$`), inNPM("packument", http.MethodGet, `^/`+pkg+`$`)
	short.accept, full.accept = mediaShortPackument, "!"+mediaShortPackument
	publish := inNPM("publish", http.MethodPut, `^/`+pkg+`$`)
	publish.appends = []eventlog.Type{pkgdomain.TypeNPMVersionPublished}
	setTag, removeTag := inNPM("set-dist-tag", http.MethodPut, distTag+`/`), inNPM("remove-dist-tag", http.MethodDelete, distTag+`/`)
	setTag.appends, removeTag.appends = []eventlog.Type{pkgdomain.TypeNPMTagSet}, []eventlog.Type{pkgdomain.TypeNPMTagRemoved}

	return []protocolRequest{
		inContainer("sign-in", http.MethodGet, `^/v2/$`),
		inContainer("token", http.MethodGet, `^/token(\?|$)`),
		inContainer("pull-manifest", http.MethodGet, repo+`manifests/`),
		inContainer("head-manifest", http.MethodHead, repo+`manifests/`),
		inContainer("upload-offset", http.MethodGet, upload),
		inContainer("pull-blob", http.MethodGet, repo+`blobs/sha256:`),
		inContainer("head-blob", http.MethodHead, repo+`blobs/sha256:`),
		download,
		inContainer("tags", http.MethodGet, repo+`tags/list`),
		referrers,
		inContainer("mount", http.MethodPost, repo+`blobs/uploads/?\?(.*&)?mount=`),
		inContainer("begin-upload", http.MethodPost, repo+`blobs/uploads/?(\?|$)`),
		inContainer("upload-chunk", http.MethodPatch, upload),
		inContainer("finish-upload", http.MethodPut, upload),
		inContainer("cancel-upload", http.MethodDelete, upload),
		push, remove,
		short, full,
		inNPM("tarball", http.MethodGet, `^/download/`+pkg+`/[^/]+/[^/]+$`),
		tarball,
		inNPM("dist-tags", http.MethodGet, distTag+`$`),
		publish, setTag, removeTag, ping,
	}
}

// downloadPath stands for the URL a registry's redirect leads to, wherever it is.
const downloadPath = "<download>"

// protocolPath is a registry step's path as protocolRequests has it. One that
// follows a URL has that URL's, from the step that gave it.
func protocolPath(rec *Recording, s Step) string {
	m := followRE.FindStringSubmatch(s.Request.Path)
	if m == nil {
		return s.Request.Path
	}
	p, _ := parseWhole(m[1])
	i := slices.IndexFunc(rec.Steps, func(o Step) bool { return o.N == p.key })
	if i < 0 {
		return ""
	}
	gave := rec.Steps[i].Response
	if redirects(gave.Status) {
		return downloadPath
	}
	path := header(gave.Headers, headerLocation)
	for _, o := range registryOrigins() {
		path = strings.TrimPrefix(path, o.url)
	}
	return path + m[2]
}

// protocolRequestOf is the request of a registry's protocol that a step is.
func protocolRequestOf(rec *Recording, s Step) (protocolRequest, bool) {
	path := protocolPath(rec, s)
	accept := header(s.Request.Headers, "accept")
	for _, p := range protocolRequests() {
		if p.origin != s.Origin || p.method != s.Request.Method || !p.path.MatchString(path) {
			continue
		}
		if without, ok := strings.CutPrefix(p.accept, "!"); ok && strings.Contains(accept, without) || !ok && !strings.Contains(accept, p.accept) {
			continue
		}
		return p, true
	}
	return protocolRequest{}, false
}

// ProtocolCall is a recorded request of a registry's protocol, and who it says
// the caller is: one who may do it, one who may not, or neither (what was asked
// for isn't there, or was malformed).
type ProtocolCall struct {
	Origin, ID  string
	May, MayNot bool
}

// protocolCalls lists a recording's requests of the registries' protocols.
func protocolCalls(rec *Recording) []ProtocolCall {
	var out []ProtocolCall
	for _, s := range rec.Steps {
		if s.Origin == OriginAPI {
			continue
		}
		p, ok := protocolRequestOf(rec, s)
		if !ok {
			continue
		}
		status := s.Response.Status
		c := ProtocolCall{Origin: p.origin, ID: p.id, May: status < http.StatusBadRequest || slices.Contains(p.answers, status)}
		if !c.May {
			// npm says of what a caller can't read that it doesn't exist.
			c.MayNot = status == http.StatusUnauthorized || status == http.StatusForbidden || p.origin == OriginNPM && status == http.StatusNotFound
		}
		out = append(out, c)
	}
	return out
}

// ProtocolResult is where one registry's protocol stands: the requests in scope,
// those recorded as a viewer who may and as one who may not, and the values of
// the milestone's scenarios.
type ProtocolResult struct {
	Name              string
	Requests          int
	Refusable         int // of them, those a viewer can be refused
	May, MayNot       int
	Missing           []string // what isn't recorded, by request and viewer
	Compared, Matched int
}

// recorded says whether every request is recorded as both viewers.
func (p ProtocolResult) recorded() bool {
	return p.Requests > 0 && p.May == p.Requests && p.MayNot == p.Refusable
}

// protocolResults counts the registries' requests against their scope.
func protocolResults(calls []ProtocolCall, scenarios []ScenarioResult) []ProtocolResult {
	origins := registryOrigins()
	out := make([]ProtocolResult, 0, len(origins))
	for _, o := range origins {
		r := ProtocolResult{Name: o.name}
		for _, p := range protocolRequests() {
			if p.origin != o.origin {
				continue
			}
			seen := func(as func(ProtocolCall) bool) bool {
				return slices.ContainsFunc(calls, func(c ProtocolCall) bool { return c.Origin == p.origin && c.ID == p.id && as(c) })
			}
			r.Requests++
			if seen(func(c ProtocolCall) bool { return c.May }) {
				r.May++
			} else {
				r.Missing = append(r.Missing, p.id+" (may)")
			}
			if p.anyone {
				continue
			}
			r.Refusable++
			if seen(func(c ProtocolCall) bool { return c.MayNot }) {
				r.MayNot++
			} else {
				r.Missing = append(r.Missing, p.id+" (may not)")
			}
		}
		for _, sc := range scenarios {
			if sc.Scenario.Milestone != protocolMilestone {
				continue
			}
			s := scoreOf(sc, func(s Step) bool { return s.Origin == o.origin })
			r.Compared += s.Compared
			r.Matched += s.Compared - min(s.Diverged, s.Compared)
		}
		out = append(out, r)
	}
	return out
}

func (p ProtocolResult) write(out func(string, ...any)) {
	out("      %-18s %d requests in scope: %d recorded as a viewer who may, %d of %d as one who may not\n",
		p.Name, p.Requests, p.May, p.MayNot, p.Refusable)
	if p.May+p.MayNot > 0 && len(p.Missing) > 0 {
		out("        not recorded: %s\n", strings.Join(p.Missing, ", "))
	}
	if p.Compared > 0 {
		out("        values: %d compared, %d matched (%.1f%%)\n", p.Compared, p.Matched, 100*float64(p.Matched)/float64(p.Compared))
	}
}
