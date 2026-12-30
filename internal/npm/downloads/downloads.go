// Package downloads is npm's downloads API, at the paths api.npmjs.org has: how often a
// package, several, or all of npm were downloaded over a period, on each of its days, and
// by version over the last seven.
//
// It asks nobody who they are, so a restricted package is one that isn't there. Each
// request is read holding the twin, and written without it. See docs/npm.md, "Download
// counts".
package downloads

import (
	"context"
	"crypto/md5" //nolint:gosec // G501: the form of an ID, and nothing rests on it
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/countdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/countproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/route"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
)

// Twin is the twin that the API is of: npm's (internal/npm/twin).
type Twin interface {
	origin.Holder
	Clock() Clock
	Packages() *pkgproj.Reader
	Counts() *countproj.Reader
	// DownloadsAsked counts one more request, and is how many there were with it.
	DownloadsAsked() (int64, error)
}

// Clock gives the simulated time.
type Clock interface {
	Now() time.Time
}

// Handler is the API. It takes the twin itself, and must not be run holding it.
type Handler struct {
	twin   Twin
	origin origin.Origin
	routes *route.Router
	serves map[string]operation
}

// request is one request as its operation sees it, holding the twin.
type request struct {
	context.Context //nolint:containedctx // of one request, for as long as it is read

	route.Match
	moment
}

// answer is what a request is answered with, whose body is written once the twin is let go.
type answer = origin.Answer

type operation func(r request) (answer, error)

// New returns the handler. fail writes the 500 of a twin that can't answer.
func New(t Twin, fail func(w http.ResponseWriter, message string)) *Handler {
	h := &Handler{twin: t, origin: origin.Origin{Twin: t, Fail: fail}, routes: route.New(route.Downloads)}
	h.serves = map[string]operation{
		"getDownloads":             h.point,
		"getPackageDownloads":      h.point,
		"getDownloadsByDay":        h.byDay,
		"getPackageDownloadsByDay": h.byDay,
		"getVersionDownloads":      h.byVersion,
	}
	return h
}

// ServeHTTP answers a request.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Nothing here has a body. All of it is taken first, and none kept: net/http closes the
	// connection on a client that is still sending when it is answered.
	_, _ = io.Copy(io.Discard, r.Body) // one that is cut short changes no answer
	h.origin.Run(w, r, func(r *http.Request) (answer, error) {
		asked, err := h.twin.DownloadsAsked()
		if err != nil {
			return nil, err //nolint:wrapcheck // it says what it is
		}
		header, now := everywhere(asked), h.twin.Clock().Now()
		m, ok := h.routes.Match(r.Method, r.URL.EscapedPath())
		serve := h.serves[m.ID]
		if !ok || serve == nil {
			return with(header, h.routes.ServeHTTP), nil
		}
		delay, err := h.twin.Counts().Delay(r.Context())
		if err != nil {
			return nil, err //nolint:wrapcheck // it says what it is
		}
		a, err := serve(request{r.Context(), m, momentOf(now, delay)})
		if err != nil {
			return nil, err
		}
		// What may be cached says until when, and which of it that is, is for the answer.
		header.Set("Expires", now.Add(fresh).UTC().Format(http.TimeFormat))
		header.Set("Last-Modified", now.UTC().Format(http.TimeFormat))
		return with(header, a), nil
	})
}

// fresh is how long an answer may be cached: public, max-age=300.
const fresh = 5 * time.Minute

// everywhere is the headers of every answer, a refusal too.
func everywhere(request int64) http.Header {
	sum := md5.Sum(strconv.AppendInt(nil, request, 10)) //nolint:gosec // G401: as above
	return http.Header{
		"Access-Control-Allow-Origin":   {"*"},
		"Access-Control-Allow-Headers":  {"Authorization, Content-Type, If-None-Match"},
		"Access-Control-Allow-Methods":  {"GET, HEAD, POST, PUT, DELETE, OPTIONS"},
		"Access-Control-Expose-Headers": {"WWW-Authenticate, Server-Authorization"},
		"Request-Id":                    {fmt.Sprintf("%x_%x", sum[:8], sum[8:10])},
	}
}

func with(header http.Header, a answer) answer {
	return func(w http.ResponseWriter, r *http.Request) {
		maps.Copy(w.Header(), header)
		a(w, r)
	}
}

// says answers with a body, that is written here. A 200 has all the headers of what may be
// cached, a 404 no Last-Modified (O022, O088), and a 400 none of them (O069).
func says(status int, body func() ([]byte, error)) answer {
	return func(w http.ResponseWriter, r *http.Request) {
		text, err := body()
		if err != nil {
			http.Error(w, "twin error: "+err.Error(), http.StatusInternalServerError)
			return
		}
		header := w.Header()
		switch status {
		case http.StatusOK:
			header.Set("Cache-Control", "public, max-age=300")
		case http.StatusNotFound:
			header.Set("Cache-Control", "public, max-age=300")
			header.Del("Last-Modified")
		default:
			header.Del("Expires")
			header.Del("Last-Modified")
		}
		header.Set("Content-Type", "application/json; charset=utf-8")
		header.Set("Content-Length", strconv.Itoa(len(text)))
		w.WriteHeader(status)
		if r.Method != http.MethodHead {
			_, _ = w.Write(text) // the client has gone
		}
	}
}

func refuse(status int, words string) answer {
	return says(status, func() ([]byte, error) { return npmdoc.Encode(npmdoc.Object{{Key: "error", Value: words}}) })
}

// counts is the days of a package, or of all of npm with no name. It is nil, among
// several, for one that isn't there.
type counts struct {
	name string
	span
	each []int64
}

// The refusals of several packages (O075, O084, O085).
const (
	mostPackages = 128

	scopedInBulk = "scoped packages are not currently supported in bulk lookups"
	tooMany      = "exceeded max bulk size of 128"
	tooLong      = "exceeded max days of 365 for bulk query"
)

// noDays is why a period that npm keeps nothing of isn't answered. It has the twin's day, as
// who asks for days of their own clock's would look for the reason elsewhere.
func noDays(today countdomain.Day) string {
	return "a period that is all before 2015-01-10, or all after tomorrow: what npm answers isn't known. Today is " + today.String() + " by the twin's clock"
}

// emptyName is why a list with a comma too many isn't answered: the evidence has null for a
// name that is no package's (O073), and nothing of one that is empty.
const emptyName = "a list with an empty name, as after a comma too many: nobody has seen what npm answers"

// notSeen is the 501 of what nobody has seen npm answer.
func (r request) notSeen(words string) answer {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Del("Expires")
		w.Header().Del("Last-Modified")
		route.NotImplemented(w, r.Operation, words)
	}
}

// read is what a point and a range are both made of: the counts of all of npm or of one
// package, alone, or of each of several, by name; or a refusal.
func (h *Handler) read(r request) (one *counts, several []*counts, refused answer, err error) {
	s, words := r.asked(r.Params["period"])
	if words != "" {
		return nil, nil, refuse(http.StatusBadRequest, words), nil
	}
	names := strings.Split(r.Params["package"], ",")
	bulk := len(names) > 1
	if bulk {
		switch {
		case slices.ContainsFunc(names, func(name string) bool { return strings.HasPrefix(name, "@") }):
			return nil, nil, refuse(http.StatusBadRequest, scopedInBulk), nil
		case len(names) > mostPackages:
			return nil, nil, refuse(http.StatusBadRequest, tooMany), nil
		}
	}
	s, ok := r.kept(s)
	switch {
	case !ok:
		return nil, nil, r.notSeen(noDays(r.today)), nil
	case bulk && s.days() > mostDays:
		return nil, nil, refuse(http.StatusBadRequest, tooLong), nil
	case bulk && slices.Contains(names, ""):
		return nil, nil, r.notSeen(emptyName), nil
	case bulk:
		for i, name := range names {
			if slices.Contains(names[:i], name) {
				continue
			}
			c, err := h.of(r, name, s)
			if err != nil {
				return nil, nil, nil, err
			}
			several = append(several, c)
		}
		return nil, several, nil, nil
	}
	one, err = h.of(r, names[0], s.cut())
	if one.each == nil && err == nil {
		return nil, nil, refuse(http.StatusNotFound, "package "+one.name+" not found"), nil
	}
	return one, nil, nil, err
}

// of is a package's counts, with none for one that nobody may see. Days that haven't
// landed have none.
func (h *Handler) of(r request, name string, s span) (*counts, error) {
	out := &counts{name: name, span: s}
	until, reader := min(s.to, r.landed), h.twin.Counts()
	var err error
	if name == "" && r.Params["package"] == "" {
		out.each, err = reader.AllDays(r, s.from, until)
	} else {
		var p pkgproj.Package
		p, err = h.twin.Packages().Package(r, name, "")
		if errors.Is(err, pkgproj.ErrNotFound) {
			return out, nil
		}
		if err == nil {
			out.each, err = reader.Days(r, p.ID, s.from, until)
		}
	}
	if err != nil {
		return out, err //nolint:wrapcheck // it says what it is
	}
	out.each = append(out.each, make([]int64, s.days()-len(out.each))...)
	return out, nil
}

// point is one number for a period.
func (h *Handler) point(r request) (answer, error) {
	return h.answer(r, func(b []byte, c *counts) []byte {
		var all int64
		for _, n := range c.each {
			all += n
		}
		return strconv.AppendInt(append(b, `"downloads":`...), all, 10)
	}, true)
}

// byDay is a number for each day of it, those with none too.
func (h *Handler) byDay(r request) (answer, error) {
	return h.answer(r, func(b []byte, c *counts) []byte {
		b = append(b, `"downloads":[`...)
		for i, n := range c.each {
			if i > 0 {
				b = append(b, ',')
			}
			b = strconv.AppendInt(append(b, `{"downloads":`...), n, 10)
			b = (c.from + countdomain.Day(i)).Time().AppendFormat(append(b, `,"day":"`...), time.DateOnly)
			b = append(b, `"}`...)
		}
		return append(b, ']')
	}, false)
}

// answer writes the counts that a request is for. The order of the members is npm's: of
// one, its downloads are first in a point (O059) and last in a range (O063), and among
// several they are first in both (O073, O074).
func (h *Handler) answer(r request, downloads func([]byte, *counts) []byte, first bool) (answer, error) {
	one, several, refused, err := h.read(r)
	if err != nil || refused != nil {
		return refused, err
	}
	return says(http.StatusOK, func() ([]byte, error) {
		if one == nil {
			return bulk(several, downloads)
		}
		about := fmt.Appendf(nil, `"start":"%s","end":"%s"`, one.from, one.to)
		if one.name != "" {
			name, err := npmdoc.Encode(one.name)
			if err != nil {
				return nil, err //nolint:wrapcheck // it says what it is
			}
			about = append(append(about, `,"package":`...), name...)
		}
		b := []byte{'{'}
		if first {
			b = append(append(downloads(b, one), ','), about...)
		} else {
			b = downloads(append(append(b, about...), ','), one)
		}
		return append(b, '}'), nil
	}), nil
}

func bulk(several []*counts, downloads func([]byte, *counts) []byte) ([]byte, error) {
	b := []byte{'{'}
	for i, c := range several {
		name, err := npmdoc.Encode(c.name)
		if err != nil {
			return nil, err //nolint:wrapcheck // it says what it is
		}
		if i > 0 {
			b = append(b, ',')
		}
		b = append(append(b, name...), ':')
		if c.each == nil {
			b = append(b, "null"...)
			continue
		}
		b = append(downloads(append(b, '{'), c), `,"package":`...)
		b = fmt.Appendf(append(b, name...), `,"start":"%s","end":"%s"}`, c.from, c.to)
	}
	return append(b, '}'), nil
}

// byVersion is the last week's of each version that had any, in the order of their bytes
// (O086). A package that isn't there has none (O089), and there is no other period (O088).
func (h *Handler) byVersion(r request) (answer, error) {
	if r.Params["period"] != "last-week" {
		return says(http.StatusNotFound, func() ([]byte, error) { return []byte(`{"error":"Not Found","statusCode":404}`), nil }), nil
	}
	name, of := r.Params["package"], map[string]int64{}
	s, _ := r.asked("last-week")
	p, err := h.twin.Packages().Package(r, name, "")
	switch s, ok := r.kept(s); {
	case errors.Is(err, pkgproj.ErrNotFound):
	case err != nil:
		return nil, err //nolint:wrapcheck // it says what it is
	case ok:
		if of, err = h.twin.Counts().Versions(r, p.ID, s.from, s.to); err != nil {
			return nil, err //nolint:wrapcheck // likewise
		}
	}
	return says(http.StatusOK, func() ([]byte, error) {
		return npmdoc.Encode(npmdoc.Object{{Key: "package", Value: name}, {Key: "downloads", Value: of}}) // whose keys are written in that order
	}), nil
}
