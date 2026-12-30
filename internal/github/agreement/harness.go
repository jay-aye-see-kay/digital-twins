package agreement

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/readtrace"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// env is the base world behind the real HTTP server, on a manual clock so a
// test decides when time moves. Everything the tests do to it, they do over
// HTTP: reads over REST and GraphQL, writes through the /__control control plane.
//
// The requests go to the server's handler in process, not over a socket: the
// handler (routing, authentication, faults, rate limits, both APIs) is the
// whole of what is compared, and a loopback round trip cost more than the
// twin's own work, half of every test's time (card 055).
type env struct {
	t  *testing.T
	h  http.Handler
	tw *twintest.Twin // for verifying read traces (traces.go), which reads it directly
	// checks holds the fixture's write results, including the suite IDs.
	checks checkRunFixture
	// at is the number of change steps made, for the cell recorder and the
	// request counter (0 for a twin not from a pool).
	at int
	// memo answers a read already made in the twin's state (memo.go),
	// or nil while the state may change.
	memo *memo
	// states is the record read traces are verified against in the twin's
	// state (traces.go), or nil.
	states *stateCheck
	// asked is what the entity being compared has yet to ask of what it says it
	// does, or nil.
	asked *asked
}

// origin is where the server is reached: the host REST's Link headers and
// API URLs name.
const origin = "http://127.0.0.1:8090"

// epoch is where the clock starts: after the base world's last event
// (2025-04-15), so the whole seed is visible and a test's events come later.
func epoch() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

func newEnv(t *testing.T) *env {
	t.Helper()
	return newEnvFor(t, t)
}

// newEnvFor is newEnv reporting a failure to t, with the twin closed when
// owner (t or a test it runs under) is done, and what a test changes of the
// twin's configuration.
func newEnvFor(t, owner *testing.T, changes ...func(*twin.Config)) *env {
	t.Helper()
	clk, err := clock.NewManual(epoch())
	if err != nil {
		t.Fatal(err)
	}
	cfg := twin.Config{
		Clock: clk, Rand: rng.New(1),
		// The tests read the whole world through both APIs as every viewer,
		// far more than GitHub allows in the hour the clock never leaves;
		// TestRateLimitAgrees and the rest and graphql packages test budgets.
		RateLimits: ratelimit.Raised(1 << 30),
	}
	for _, change := range changes {
		change(&cfg)
	}
	base := world.BaseJSONL()
	tw, err := twintest.SeededOn(cfg, base, base) // the same twin as from the seed, from an image
	if err != nil {
		t.Fatal(err)
	}
	h, err := server.New(tw.Twin)
	if err != nil {
		t.Fatal(err)
	}
	owner.Cleanup(func() {
		if err := tw.Close(); err != nil {
			owner.Error(err)
		}
	})
	en := &env{t: t, h: h, tw: tw}
	if running == shardChecks {
		en.checks = tellCheckRuns(t, en)
		tellRequiredStatuses(en)
		tellRulesets(en)
		tellDeployments(en)
		tellReleases(en)
	}
	return en
}

// withWebhooks has the twin derive the deliveries webhooks are owed, their
// payloads rendered by r. Without it a twin here derives none.
func withWebhooks(r webhook.Renderer) func(*twin.Config) {
	return func(cfg *twin.Config) { cfg.Webhooks = r }
}

// twins lends out twins of the base world, each after the first n of a list
// of steps, so that a comparison borrows a twin instead of building one.
// Building a twin replays the whole seed, and once there were a twin for
// each entity and each change test that was a fifth of the time (card 055).
// A comparison only reads, which changes nothing it or a later one compares
// (budgets are raised, the clock is manual), so a returned twin is as good
// as a new one. Twins only move forward: one after n steps that is wanted
// after more makes the steps it lacks, as the owning test's subtest.
type twins struct {
	owner *testing.T
	steps []step

	mu     sync.Mutex
	idle   map[int][]*env      // by the number of steps made
	cast   map[int]cast        // who and what exists after n steps
	memos  map[int]*memo       // the responses of the state after n steps
	states map[int]*stateCheck // what read traces are verified against after n steps
}

// baseMemo is the memo of every pool's twins after no steps: each is the
// base world on the clock's first moment, so all of a process's pools share
// one, and the base world's comparisons answer each change test's first,
// which compares the same state for its read traces (traces.go).
var baseMemo = newMemo()

func newTwins(t *testing.T, steps []step) *twins {
	t.Helper()
	return &twins{owner: t, steps: steps, idle: map[int][]*env{}, cast: map[int]cast{}, memos: map[int]*memo{0: baseMemo}, states: map[int]*stateCheck{}}
}

// borrow returns a twin after n steps for t to use alone until it gives it
// back, and the cast then. It takes an idle one after n steps or, failing
// that, the furthest along of those after fewer, and makes the rest; or it
// builds one.
func (p *twins) borrow(t *testing.T, n int) (*env, cast) {
	t.Helper()
	p.mu.Lock()
	var en *env
	at := 0
	for j := n; j >= 0 && en == nil; j-- {
		if l := p.idle[j]; len(l) > 0 {
			en, at = l[len(l)-1], j
			p.idle[j] = l[:len(l)-1]
		}
	}
	p.mu.Unlock()
	if en == nil {
		en = newEnvFor(t, p.owner)
	}
	en = en.with(t)
	en.at, en.memo, en.states = n, nil, nil
	for _, s := range p.steps[at:n] {
		s.make(en)
	}
	p.mu.Lock()
	if p.memos[n] == nil {
		p.memos[n] = newMemo()
	}
	if p.states[n] == nil {
		p.states[n] = newStateCheck()
	}
	en.memo, en.states = p.memos[n], p.states[n]
	c, ok := p.cast[n]
	p.mu.Unlock()
	if !ok {
		c = readCast(en)
		p.mu.Lock()
		p.cast[n] = c
		p.mu.Unlock()
	}
	return en, c
}

// giveBack makes a borrowed twin, after n steps, idle again.
func (p *twins) giveBack(en *env, n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.idle[n] = append(p.idle[n], en)
}

// response is one HTTP response, body decoded as JSON if it is.
type response struct {
	status int
	header http.Header
	raw    string
	body   any
}

// send makes a request as a viewer (an empty token is anonymous), without
// following redirects: a 302 is an answer, not a detour.
//
// On a twin with a memo, a read made before in the same state is answered
// from the memo, with the same bytes (memo.go). In a cell that has a record,
// a read whose recorded trace still holds is answered from the record in
// check, and cross-checked against it otherwise (traces.go, carry).
func (c *client) send(method, path, token, version, body string) response {
	t := c.t
	t.Helper()
	c.requests++
	noteWrite(method, path, body)
	c.asked.rest(method, path)
	m := c.memo
	if m != nil && changesState(method, path, body) {
		t.Fatalf("%s %s on a twin whose responses are memoised: a change must be a step (twins.borrow)", method, path)
	}
	key := memoKey{method: method, path: path, token: token, version: version, body: body}
	if m == nil || !memoisable(method, path, body) {
		status, header, data, tr := c.serve(method, path, token, version, body)
		c.cell.add(reqRecord{key: key, trace: tr, sum: responseSum(status, header, data)})
		return decoded(status, header, data)
	}
	held, ok := c.carry.held(c, key)
	if ok && c.carry.answer {
		c.carried++
		countCarried(c)
		c.cell.add(held)
		return decoded(held.entry.status, held.entry.header.Clone(), held.entry.data)
	}
	e := c.ask(m, key)
	if ok {
		c.carried++
		c.carry.check(c, held, e)
		c.cell.add(held)
	} else {
		c.cell.add(reqRecord{key: key, trace: e.trace, sum: e.sum, entry: e})
	}
	return decoded(e.status, e.header.Clone(), e.data)
}

// ask answers a read from the memo, or sends it and memoises the answer.
func (c *client) ask(m *memo, k memoKey) *memoEntry {
	c.t.Helper()
	e, first := m.claim(k)
	if !first {
		<-e.done
		countMemoHit(c)
		return e
	}
	defer close(e.done)
	e.status, e.header, e.data, e.trace = c.serve(k.method, k.path, k.token, k.version, k.body)
	e.sum = responseSum(e.status, e.header, e.data)
	return e
}

// serve sends a request to the server's handler. It is served as net/http's
// server would serve it (httptest.NewRequest gives the request its
// RequestURI, Host and a client address), straight into a recorder. An API
// request carries a read trace, which the server fills with what it read
// (traces.go); the control plane's has none.
func (c *client) serve(method, path, token, version, body string) (int, http.Header, []byte, *readtrace.Trace) {
	t := c.t
	t.Helper()
	countRequest(c, path)
	// Not t.Context(): parallel subtests outlive the test that made the env.
	ctx := context.WithoutCancel(t.Context())
	var tr *readtrace.Trace
	if !strings.HasPrefix(path, "/__control") {
		tr = readtrace.New()
		ctx = readtrace.With(ctx, tr)
	}
	req := httptest.NewRequestWithContext(ctx, method, origin+path, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:50000"
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if version != "" {
		req.Header.Set("X-Github-Api-Version", version)
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	return rec.Code, rec.Result().Header, bytes.Clone(rec.Body.Bytes()), tr
}

// decoded is a response, its body decoded as JSON if it is.
func decoded(status int, header http.Header, data []byte) response {
	out := response{status: status, header: header, raw: string(data)}
	if err := json.Unmarshal(data, &out.body); err != nil {
		out.body = nil
	}
	return out
}

// control sends a /__control request and fails the test unless it succeeds.
func (e *env) control(method, path, body string) response {
	e.t.Helper()
	r := e.client(e.t, "", 0).send(method, path, "", "", body)
	if r.status != http.StatusOK {
		e.t.Fatalf("%s %s: %d %s", method, path, r.status, r.raw)
	}
	return r
}

// appendEvents appends JSONL events through POST /__control/events. The clock
// stamps any line that has no "at".
func (e *env) appendEvents(jsonl string) {
	e.t.Helper()
	e.control(http.MethodPost, "/__control/events", jsonl)
}

// advance moves the clock forward by d (whole seconds).
func (e *env) advance(d time.Duration) {
	e.t.Helper()
	e.control(http.MethodPost, "/__control/clock", fmt.Sprintf(`{"advance": %q}`, d.String()))
}

// client reads the twin over REST and GraphQL, asking for pages of pageSize
// (so a list that fits one page at 100 is many at 1) and, for REST, the API
// version given (empty is GitHub's default).
type client struct {
	*env
	t        *testing.T
	version  string
	pageSize int
	// facts are what declared differences' conditions have read
	// (conditions.go), kept for the client's twin state.
	facts *facts
	// requests counts what the client asked for, for the cell recorder:
	// what the comparison reads, whether the server or the memo answered
	// (so a cell's count doesn't depend on which cells ran first).
	requests int
	// carried counts the reads of those that check answers from the cell's
	// record and the other tiers cross-check (traces.go, carry).
	carried int
	// cell collects what the cell being compared asks, with each answer's
	// read trace (traces.go), or is nil.
	cell *cellTrace
	// carry is the record of the cell being compared, if it has one whose
	// traces don't all hold: the reads whose traces do are answered from it
	// in check, and cross-checked against it in the other tiers (traces.go).
	carry *carry
}

func (e *env) client(t *testing.T, version string, pageSize int) *client {
	t.Helper()
	return &client{env: e, t: t, version: version, pageSize: pageSize, facts: &facts{}}
}

// get is a REST read as a viewer.
func (c *client) get(v world.Viewer, path string) response {
	c.t.Helper()
	return c.send(http.MethodGet, path, v.Token, c.version, "")
}

// getPages reads a REST list, following Link rel="next" as a consumer does,
// and returns the response of the first page (or the first failure) and every
// element. key names the array inside an object body (the installation's
// repositories); empty means the body is the array. Every page's Link header
// is checked in full (checkLinks).
func (c *client) getPages(v world.Viewer, path, key string) (response, []any) {
	c.t.Helper()
	path = strings.TrimRight(path, "?&")
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	next := fmt.Sprintf("%s%sper_page=%d", path, sep, c.pageSize)
	var first response
	var all []any
	var pages []listPage
	for next != "" {
		if len(pages) > 1000 {
			c.t.Fatalf("%s: more than 1000 pages: Link never ends", path)
		}
		r := c.get(v, next)
		if len(pages) == 0 {
			first = r
		}
		if r.status != http.StatusOK {
			return r, nil
		}
		items := c.listOf(r, key, next)
		all = append(all, items...)
		rels := parseLink(r.header.Get("Link"))
		pages = append(pages, listPage{path: next, items: items, rels: rels})
		next = ""
		for _, l := range rels {
			if l.rel == "next" {
				next = l.target
			}
		}
	}
	c.checkLinks(v, path, key, pages)
	return first, all
}

// listOf is the list in a REST list's body.
func (c *client) listOf(r response, key, path string) []any {
	c.t.Helper()
	items := r.body
	if key != "" {
		items = obj(r.body)[key]
	}
	l, ok := items.([]any)
	if !ok {
		c.t.Fatalf("%s: not a list: %s", path, r.raw)
	}
	return l
}

// listPage is one page of a REST list as getPages read it: the path asked
// for, its rows, and its Link header's links.
type listPage struct {
	path  string
	items []any
	rels  []link
}

// link is one link of a Link header: the relation and the path and query
// of its target (without the origin).
type link struct{ rel, target string }

// parseLink reads a Link header's links, in order.
func parseLink(header string) []link {
	var out []link
	for part := range strings.SplitSeq(header, ",") {
		target, rel, ok := strings.Cut(strings.TrimSpace(part), ";")
		if !ok {
			continue
		}
		rel = strings.Trim(strings.TrimPrefix(strings.TrimSpace(rel), "rel="), `"`)
		out = append(out, link{rel: rel, target: strings.TrimPrefix(strings.Trim(strings.TrimSpace(target), "<>"), origin)})
	}
	return out
}

// checkLinks checks every page's Link header against the list as read by
// following rel="next" to the end (wantLinks): on page n of N of an offset
// list, rel="prev" is page n-1 and rel="first" page 1 from page 2, rel="next"
// is page n+1 before the last page, and rel="last" is page N on every page
// but the last; a list of one page has no header. Each target must answer
// with the rows of the page it names (fetched once per distinct target), so
// a consumer that jumps to rel="last" or walks back with rel="prev" reads
// what one following rel="next" read.
func (c *client) checkLinks(v world.Viewer, path, key string, pages []listPage) {
	c.t.Helper()
	n := len(pages)
	answered := map[string][]any{}
	for _, p := range pages {
		answered[p.path] = p.items
	}
	for i, p := range pages {
		at := i + 1
		want := wantLinks(path, at, n, len(pages[n-1].items) == 0)
		got := make([]link, 0, len(p.rels))
		for _, l := range p.rels {
			got = append(got, link{rel: l.rel, target: pageParam(pageOf(l.target))})
		}
		if !slices.Equal(got, want) {
			c.t.Errorf("%s as %q, page %d of %d (per_page %d): Link pages %v, want %v", path, v.Login, at, n, c.pageSize, got, want)
			continue
		}
		for _, l := range p.rels {
			rows, ok := answered[l.target]
			if !ok {
				r := c.get(v, l.target)
				if r.status != http.StatusOK {
					c.t.Errorf("%s as %q, page %d: rel=%q %s answers %d: %s", path, v.Login, at, l.rel, l.target, r.status, trim(r.raw))
					answered[l.target] = nil
					continue
				}
				rows = c.listOf(r, key, l.target)
				answered[l.target] = rows
			}
			if wantRows := pages[pageOf(l.target)-1].items; !reflect.DeepEqual(rows, wantRows) {
				c.t.Errorf("%s as %q, page %d: rel=%q %s gives %s, not page %d's %s", path, v.Login, at, l.rel, l.target, trim(show(rows)), pageOf(l.target), trim(show(wantRows)))
			}
		}
	}
}

// wantLinks are the links, with only their page, that page at of n of a
// list at path must have. An issue list (/repos/{o}/{r}/issues) pages by
// cursor and links next, then prev, with no first or last (observed
// 2026-12-01, the issues capture: the twin's issueLink); every other list
// pages by offset and links prev, next, last, first (observed 2026-11-29).
func wantLinks(path string, at, n int, endsEmpty bool) []link {
	var want []link
	if p, _, _ := strings.Cut(path, "?"); strings.Count(p, "/") == 4 && strings.HasPrefix(p, "/repos/") && strings.HasSuffix(p, "/commits") {
		return wantCommitLinks(at, n, endsEmpty)
	}
	if p, _, _ := strings.Cut(path, "?"); strings.Count(p, "/") == 4 && strings.HasPrefix(p, "/repos/") && strings.HasSuffix(p, "/issues") {
		if at < n {
			want = append(want, link{rel: "next", target: pageParam(at + 1)})
		}
		if at > 1 {
			want = append(want, link{rel: "prev", target: pageParam(at - 1)})
		}
		return want
	}
	if at > 1 {
		want = append(want, link{rel: "prev", target: pageParam(at - 1)})
	}
	if at < n {
		want = append(want, link{rel: "next", target: pageParam(at + 1)})
	}
	if at != n {
		want = append(want, link{rel: "last", target: pageParam(n)})
	}
	if at > 1 {
		want = append(want, link{rel: "first", target: pageParam(1)})
	}
	return want
}

// wantCommitLinks is list-commits' Link (captured git-rest 304, merge-ok 30
// and 73): rel="next" and rel="last" on every full page, even the last of
// the commits, so following next reads one empty page more, which has no
// header; rel="last" is the last page with commits.
func wantCommitLinks(at, n int, endsEmpty bool) []link {
	last := n
	if endsEmpty && n > 1 {
		last = n - 1
	}
	if at > last {
		return nil
	}
	var want []link
	if at > 1 {
		want = append(want, link{rel: "prev", target: pageParam(at - 1)})
	}
	if at < n {
		want = append(want, link{rel: "next", target: pageParam(at + 1)}, link{rel: "last", target: pageParam(last)})
	}
	if at > 1 {
		want = append(want, link{rel: "first", target: pageParam(1)})
	}
	return want
}

// pageOf is a link target's page number (0 if it has none).
func pageOf(target string) int {
	_, query, _ := strings.Cut(target, "?")
	q, err := url.ParseQuery(query)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(q.Get("page"))
	if err != nil {
		return 0
	}
	return n
}

// pageParam names a page in a comparison of links.
func pageParam(n int) string { return "page=" + strconv.Itoa(n) }

// gqlError is one entry of a GraphQL response's errors.
type gqlError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
	Path    []any  `json:"path"`
}

// gqlResponse is a GraphQL response. status is the HTTP status.
type gqlResponse struct {
	query  string
	status int
	raw    string
	data   map[string]any
	errors []gqlError
}

// graphql runs a query as a viewer.
func (c *client) graphql(v world.Viewer, query string) gqlResponse {
	c.t.Helper()
	payload, err := json.Marshal(map[string]string{"query": query})
	if err != nil {
		c.t.Fatal(err)
	}
	c.asked.graphql(c.t, query)
	r := c.send(http.MethodPost, "/graphql", v.Token, "", string(payload))
	out := gqlResponse{query: query, status: r.status, raw: r.raw}
	var parsed struct {
		Data   map[string]any `json:"data"`
		Errors []gqlError     `json:"errors"`
	}
	if err := json.Unmarshal([]byte(r.raw), &parsed); err != nil {
		c.t.Fatalf("GraphQL answered something that is not JSON (%d): %s", r.status, r.raw)
	}
	out.data, out.errors = parsed.Data, parsed.Errors
	return out
}

// obj and list read a decoded JSON value: the zero value if it isn't one.
func obj(v any) map[string]any { m, _ := v.(map[string]any); return m }
func list(v any) []any         { a, _ := v.([]any); return a }
func str(v any) string         { s, _ := v.(string); return s }
