package fidelity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// ErrReplay means the replay itself failed (the twin wouldn't start, or the
// control plane refused the clock), as opposed to finding divergences.
var ErrReplay = errors.New("replay failed")

// A World is what a recording replays against: a seed that holds the
// scenario's history with GitHub's times, and the token each persona sends.
type World struct {
	Seed []byte
	// Tokens maps a capture's persona to the bearer token the twin knows
	// it by. A persona missing from it sends no Authorization header.
	Tokens map[string]string
	// JWTs maps a persona that is an App acting as itself to what makes its
	// JWT, signed at the step's time: GitHub's was signed when it was sent
	// and lived ten minutes, so no one token serves a whole replay.
	JWTs map[string]func(at time.Time) (string, error)
	// Minted names the personas that send the installation token the twin
	// last made in this replay (a 201 whose body has "token"), as the
	// capture sent the one GitHub made.
	Minted map[string]bool
	// Faults are fault rules (docs/faults.md) scripted through
	// POST /_twin/faults before the first step, so a step can compare a
	// scripted fault with an error GitHub was captured giving.
	Faults []string
	// Wrap, when set, wraps the twin's handler, so a test can stand in for a
	// write operation the twin doesn't implement yet (TestWriteMovesToReplay).
	Wrap func(http.Handler) http.Handler
	// Feed holds back every line of Seed dated after the first step, and
	// appends it through the control plane when the clock reaches it, in
	// between the steps. It is how the twin's own writes and the lab's
	// events become one stream in time order (docs/fidelity.md#writes):
	// events refer to what they create by sequence number, so a live write
	// has to take the place in the order its lab act would have.
	Feed bool
	// Implements says whether the twin implements a write operation (REST's
	// operationId, GraphQL's Mutation.field). A step whose answer is "not
	// implemented" for one of them fails the replay: the table of
	// implemented writes and the server disagree.
	Implements func(op string) bool
	// Refused are the steps where an implemented write answers "not
	// implemented" for what the request asks, and why (RefusedWrites).
	Refused map[int]string
}

// StepResult is one replayed step: how many of GitHub's values were compared
// and where the twin diverged.
type StepResult struct {
	Step        Step
	Area        string
	Compared    int
	Divergences []Divergence
	Twin        []byte // the twin's response body, for diagnosis
	Unsupported bool   // the original request was pruned or answered not implemented
	// Early is how long before GitHub's answer the step was sent (early).
	Early time.Duration
}

// WhereRequest is where an unbound divergence is: the request itself.
const WhereRequest = "request"

// Replay runs a recording's steps against a fresh twin over HTTP, in order,
// each to the origin it names, with the twin's clock set to the moment GitHub
// answered it (sentAt), and compares
// every response with GitHub's. A write is sent like a read, as its persona,
// at its time: if the twin implements it, it makes the event; if not, it
// answers "not implemented" and the world's seed holds the event the lab
// told in its place (docs/fidelity.md#writes). topic names a step's area from
// its cause.
func Replay(ctx context.Context, rec *Recording, world World, topic func(Step) string) ([]StepResult, error) {
	first, ok := firstStep(rec)
	if !ok {
		return nil, fmt.Errorf("%w: %s has no steps", ErrReplay, rec.Header.Recording)
	}
	r, err := newReplayer(world, first, rec) //nolint:contextcheck // building a twin and its server takes no context: nothing in it is cancellable
	if err != nil {
		return nil, err
	}
	defer r.close()
	for _, rule := range world.Faults {
		if err := r.control(ctx, "/_twin/faults", rule); err != nil {
			return nil, err
		}
	}
	b := newBinder()
	var out []StepResult
	for _, s := range rec.Steps {
		if err := r.feed(ctx, s); err != nil {
			return nil, fmt.Errorf("%s step %d: %w", rec.Header.Recording, s.N, err)
		}
		res, err := r.step(ctx, b, s)
		if err != nil {
			return nil, fmt.Errorf("%s step %d: %w", rec.Header.Recording, s.N, err)
		}
		if err := r.checkImplemented(res); err != nil {
			return nil, fmt.Errorf("%s step %d: %w", rec.Header.Recording, s.N, err)
		}
		res.Area, res.Early = topic(s), early(s)
		for i := range res.Divergences {
			d := &res.Divergences[i]
			d.Scenario, d.Step, d.File, d.Area = rec.Header.Recording, s.N, s.File, res.Area
			d.Request = s.Request.Method + " " + s.Request.Path
		}
		out = append(out, res)
	}
	if err := r.feedRest(ctx); err != nil {
		return nil, fmt.Errorf("%s: %w", rec.Header.Recording, err)
	}
	if err := r.noDrops(ctx); err != nil {
		return nil, fmt.Errorf("%s: %w", rec.Header.Recording, err)
	}
	return out, nil
}

func firstStep(rec *Recording) (time.Time, bool) {
	for _, s := range rec.Steps {
		t, err := sentAt(s)
		return t, err == nil
	}
	return time.Time{}, false
}

type replayer struct {
	tw         *twin.Twin
	srv        *httptest.Server
	client     *http.Client
	tokens     map[string]string
	jwts       map[string]func(at time.Time) (string, error)
	minted     map[string]bool
	made       string     // the installation token the twin last made (World.Minted)
	now        time.Time  // the twin's clock, as this replayer last set it
	later      []feedLine // lab lines held back, in order (World.Feed)
	implements func(op string) bool
	refused    map[int]string // World.Refused

	registries  map[string]*httptest.Server // by origin, those the recording uses
	removeBlobs func()                      // the registries' bytes
	declined    map[int]string              // by step, what a registry said it doesn't implement
}

// A feedLine is one seed line held back until the clock reaches its time.
type feedLine struct {
	at   time.Time
	line []byte // without its "seq", which an appended event must not have
}

// ErrOffline means the replay was about to send a request somewhere other
// than the twin: it never calls GitHub.
var ErrOffline = errors.New("the replay only talks to the twin")

// twinOnly is the replay's transport: the twin's, refusing any other host.
// The twin's URLs name api.github.com, so a client that followed one would
// otherwise call real GitHub.
type twinOnly struct {
	hosts []string
	next  http.RoundTripper
}

func (t twinOnly) RoundTrip(req *http.Request) (*http.Response, error) {
	if !slices.Contains(t.hosts, req.URL.Host) {
		return nil, fmt.Errorf("%w: %s", ErrOffline, req.URL)
	}
	return t.next.RoundTrip(req) //nolint:wrapcheck // the twin's own answer, passed through
}

func newReplayer(world World, start time.Time, rec *Recording) (*replayer, error) {
	clk, err := clock.NewManual(start)
	if err != nil {
		return nil, fmt.Errorf("%w: clock: %w", ErrReplay, err)
	}
	seed, later, err := splitSeed(world, start)
	if err != nil {
		return nil, err
	}
	blobs, removeBlobs, err := openBlobs(rec)
	if err != nil {
		return nil, err
	}
	tw, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: bytes.NewReader(seed), Blobs: blobs})
	if err != nil {
		removeBlobs()
		return nil, fmt.Errorf("%w: twin: %w", ErrReplay, err)
	}
	h, err := server.New(tw, server.WithAPIURL(githubAPI))
	if err != nil {
		err = errors.Join(fmt.Errorf("%w: server: %w", ErrReplay, err), tw.Close())
		removeBlobs()
		return nil, err
	}
	if world.Wrap != nil {
		h = world.Wrap(h)
	}
	srv := httptest.NewServer(h)
	base := srv.Client()
	hosts := []string{srv.Listener.Addr().String()}
	registries := serveRegistries(tw, rec)
	for _, s := range registries {
		hosts = append(hosts, s.Listener.Addr().String())
	}
	// A recording compares the twin's own answer, so redirects (a 302 to
	// public_members) are compared, never followed.
	client := &http.Client{
		Transport:     twinOnly{hosts: hosts, next: base.Transport},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return &replayer{
		tw: tw, srv: srv, client: client, tokens: world.Tokens, jwts: world.JWTs, minted: world.Minted,
		now: start, later: later, implements: world.Implements, refused: world.Refused,
		registries: registries, removeBlobs: removeBlobs, declined: map[int]string{},
	}, nil
}

func (r *replayer) close() {
	r.srv.Close()
	for _, s := range r.registries {
		s.Close()
	}
	_ = r.tw.Close()
	r.removeBlobs()
}

func (r *replayer) step(ctx context.Context, b *binder, s Step) (StepResult, error) {
	res := StepResult{Step: s}
	at, err := sentAt(s)
	if err != nil {
		return res, err
	}
	if err := r.setClock(ctx, at); err != nil {
		return res, err
	}
	if s.Origin != OriginAPI {
		return r.registryStep(ctx, b, s)
	}
	req, missing, err := r.request(ctx, b, s, false)
	if err != nil {
		return res, err
	}
	var (
		got   answer
		raw   []byte
		first []byte
	)
	if missing != "" && s.Kind == KindWrite {
		// A write that needs an ID an earlier write was meant to give, and
		// the twin answered that one "not implemented", so there is none:
		// ask with 1 for it. If the twin says it doesn't implement this
		// either, the step is explained as that; anything else is the
		// unbound ID.
		if req, _, err = r.request(ctx, b, s, true); err != nil {
			return res, err
		}
		if req, first, err = r.withoutUnimplemented(req, s); err != nil {
			return res, err
		}
		if got, raw, err = r.do(req); err != nil {
			return res, err
		}
		if !saysNotImplemented(got.status, raw) {
			req = nil
		}
	}
	if missing != "" && req == nil {
		res = unboundStep(s, missing)
		if got.status != 0 {
			res.Divergences[0].Twin = fmt.Sprintf("asked with 1 instead: %d %s", got.status, clip(string(raw)))
		}
		return res, nil
	}
	if missing == "" {
		if req, first, err = r.withoutUnimplemented(req, s); err != nil {
			return res, err
		}
		if got, raw, err = r.do(req); err != nil {
			return res, err
		}
	}
	// A write is never asked again: the first ask already did it, without
	// the fields the twin doesn't implement (withoutUnimplemented).
	if q, ok := prunedQuery(req, raw); ok && s.Kind == KindRead {
		first = raw
		if req, err = r.retarget(req, q); err != nil {
			return res, err
		}
		if got, raw, err = r.do(req); err != nil {
			return res, err
		}
	}
	r.keepMade(got.status, raw)
	return comparedStep(res, b, got, raw, first), nil
}

// unboundStep is a step that wasn't sent, as the twin never gave what a
// placeholder of its request stands for: every value of the answer diverges.
func unboundStep(s Step, missing string) StepResult {
	n := 1 + len(s.Response.Headers) + leaves(s.Response.Body)
	return StepResult{Step: s, Compared: n, Divergences: []Divergence{{Where: WhereRequest, Kind: DivUnbound, GitHub: missing, Values: n}}}
}

// sentAt is the time a step is sent at: when GitHub answered it, except for a
// repository's creation over REST, which GitHub answers once it has set the
// repository up. It is sent that long before (early), so that the reads after
// the answer come after the set-up, as GitHub's did
// (docs/consistency.md#repository-set-up). The report counts those steps.
func sentAt(s Step) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, s.At)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: step time %q: %w", ErrReplay, s.At, err)
	}
	return t.Add(-early(s)), nil
}

// early is how long before its answer a step is sent: the set-up delay for a
// repository's creation over REST, nothing for any other step.
func early(s Step) time.Duration {
	if s.Request.Method == http.MethodPost && s.Response.Status == http.StatusCreated && createsRepo.MatchString(s.Request.Path) {
		return orgdomain.SetupTime
	}
	return 0
}

// createsRepo matches the paths of REST's two creations of a repository.
var createsRepo = regexp.MustCompile(`^/(orgs/[^/]+|user)/repos$`)

func comparedStep(res StepResult, b *binder, got answer, raw, first []byte) StepResult {
	s := res.Step
	res.Unsupported = first != nil || got.status == http.StatusNotImplemented ||
		(strings.HasPrefix(s.Request.Path, graphQLPath) && len(notImplementedPaths(raw)) > 0)
	c := &comparison{b: b, step: s, stepAt: fmt.Sprintf("step %03d", s.N), bestMatch: bestMatch(s.Request.Path)}
	compareResponse(c, s.Response, got, raw, first)
	res.Compared, res.Divergences, res.Twin = c.compared, c.divs, raw
	return res
}

// saysNotImplemented says whether a twin answer is its "not implemented":
// REST's 501, or GraphQL's NOT_IMPLEMENTED error.
func saysNotImplemented(status int, raw []byte) bool {
	if status == http.StatusNotImplemented {
		return true
	}
	return len(notImplementedPaths(raw)) > 0
}

// answer is a twin response, read and closed.
type answer struct {
	status int
	header http.Header
}

func (r *replayer) do(req *http.Request) (answer, []byte, error) {
	got, err := r.client.Do(req)
	if err != nil {
		return answer{}, nil, fmt.Errorf("%w: %w", ErrReplay, err)
	}
	defer func() { _ = got.Body.Close() }()
	raw, err := io.ReadAll(got.Body)
	if err != nil {
		return answer{}, nil, fmt.Errorf("%w: read body: %w", ErrReplay, err)
	}
	return answer{status: got.StatusCode, header: got.Header}, raw, nil
}

// prunedQuery is a GraphQL request's query without the fields the twin
// answered NOT_IMPLEMENTED for (pruneQuery says why).
func prunedQuery(req *http.Request, raw []byte) (map[string]any, bool) {
	paths := notImplementedPaths(raw)
	if req.URL.Path != graphQLPath || len(paths) == 0 || req.GetBody == nil {
		return nil, false
	}
	rc, err := req.GetBody()
	if err != nil {
		return nil, false
	}
	var body map[string]any
	if json.NewDecoder(rc).Decode(&body) != nil {
		return nil, false
	}
	q, _ := body["query"].(string)
	pruned, ok := pruneQuery(q, paths)
	if !ok {
		return nil, false
	}
	body["query"] = pruned
	return body, true
}

// retarget is req again with another JSON body.
func (r *replayer) retarget(req *http.Request, body map[string]any) (*http.Request, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("%w: body: %w", ErrReplay, err)
	}
	again, err := http.NewRequestWithContext(req.Context(), req.Method, req.URL.String(), bytes.NewReader(raw)) //nolint:gosec // G704: the replay's own test server
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrReplay, err)
	}
	again.Header = req.Header.Clone()
	return again, nil
}

// setClock moves the twin's clock to when a step is sent (sentAt), through the
// control plane, as a harness would. It never moves it back: parallel
// exchanges can be answered out of order.
func (r *replayer) setClock(ctx context.Context, t time.Time) error {
	if !t.After(r.now) {
		return nil
	}
	r.now = t
	return r.control(ctx, "/_twin/clock", fmt.Sprintf(`{"set": %q}`, t.Format(time.RFC3339)))
}

// control posts body to a control endpoint, which must accept it.
func (r *replayer) control(ctx context.Context, path, body string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.srv.URL+path, strings.NewReader(body))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrReplay, err)
	}
	res, err := r.client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrReplay, err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(res.Body)
		return fmt.Errorf("%w: %s %s: %d %s", ErrReplay, path, body, res.StatusCode, msg)
	}
	return nil
}

// request builds the twin request for a step, putting the twin's values in
// for GitHub's placeholders. missing names a placeholder the twin never gave.
func (r *replayer) request(ctx context.Context, b *binder, s Step, stand bool) (*http.Request, string, error) {
	fill := fill
	if stand {
		fill = standIn
	}
	path, missing := fill(b, s.Request.Path)
	if missing != "" {
		return nil, missing, nil
	}
	var body io.Reader
	if s.Request.Body != nil {
		filled, missing := fillValue(b, s.Request.Body, fill)
		if missing != "" {
			return nil, missing, nil
		}
		// A capture keeps a body that isn't JSON as a string
		// (docs/raw-captures.md), so a string is sent as it was.
		raw, err := json.Marshal(filled)
		if text, ok := filled.(string); ok {
			raw, err = []byte(text), nil
		}
		if err != nil {
			return nil, "", fmt.Errorf("%w: body: %w", ErrReplay, err)
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, s.Request.Method, r.srv.URL+path, body)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrReplay, err)
	}
	for _, h := range s.Request.Headers {
		v, missing := fill(b, h[1])
		if missing != "" {
			return nil, missing, nil
		}
		req.Header.Add(h[0], v)
	}
	tok, err := r.token(s.Persona)
	if err != nil {
		return nil, "", err
	}
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	return req, "", nil
}

// keepMade keeps the installation token a 201 made, for World.Minted.
func (r *replayer) keepMade(status int, raw []byte) {
	if status != http.StatusCreated {
		return
	}
	var made struct {
		Token string `json:"token"`
	}
	if json.Unmarshal(raw, &made) == nil && made.Token != "" {
		r.made = made.Token
	}
}

// token is what a persona sends at the clock's now: a JWT made then, the
// installation token the twin last made, or its token from World.Tokens.
func (r *replayer) token(persona string) (string, error) {
	if sign := r.jwts[persona]; sign != nil {
		tok, err := sign(r.now)
		if err != nil {
			return "", fmt.Errorf("%w: %s's JWT: %w", ErrReplay, persona, err)
		}
		return tok, nil
	}
	if r.minted[persona] {
		return r.made, nil
	}
	return r.tokens[persona], nil
}

// fill replaces placeholders in a request string with the twin's values.
func fill(b *binder, s string) (string, string) {
	missing := ""
	out := placeholderRE.ReplaceAllStringFunc(s, func(m string) string {
		p, _ := parseWhole(m)
		v, ok := b.lookup(p)
		if !ok && missing == "" {
			missing = m
		}
		return v
	})
	return out, missing
}

func fillValue(b *binder, v any, fill func(*binder, string) (string, string)) (any, string) {
	switch v := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for _, k := range slices.Sorted(maps.Keys(v)) {
			x, missing := fillValue(b, v[k], fill)
			if missing != "" {
				return nil, missing
			}
			out[k] = x
		}
		return out, ""
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			y, missing := fillValue(b, x, fill)
			if missing != "" {
				return nil, missing
			}
			out[i] = y
		}
		return out, ""
	case string:
		if p, ok := parseWhole(v); ok && p.tag == tagNum {
			// An ID sent as a number (normaliser.sent): sent as one.
			s, missing := fill(b, v)
			if missing != "" {
				return nil, missing
			}
			return json.Number(s), ""
		}
		return fill(b, v)
	}
	return v, ""
}

// standIn is fill with 1 for every placeholder the twin never gave.
func standIn(b *binder, s string) (string, string) {
	return placeholderRE.ReplaceAllStringFunc(s, func(m string) string {
		p, _ := parseWhole(m)
		if v, ok := b.lookup(p); ok {
			return v
		}
		return "1"
	}), ""
}

// splitSeed is the part of the world's seed to load at the start, and the
// lines to feed later. Without Feed, all of it is loaded, and the twin
// schedules what is dated after the first step.
func splitSeed(world World, start time.Time) ([]byte, []feedLine, error) {
	if !world.Feed {
		return world.Seed, nil, nil
	}
	var head bytes.Buffer
	var later []feedLine
	for i, line := range bytes.Split(bytes.TrimSuffix(world.Seed, []byte("\n")), []byte("\n")) {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(line, &m); err != nil {
			return nil, nil, fmt.Errorf("%w: seed line %d: %w", ErrReplay, i+1, err)
		}
		var at time.Time
		if err := json.Unmarshal(m["at"], &at); err != nil {
			return nil, nil, fmt.Errorf("%w: seed line %d: at: %w", ErrReplay, i+1, err)
		}
		if len(later) == 0 && !at.After(start) {
			head.Write(append(line, '\n'))
			continue
		}
		delete(m, "seq")
		kept, err := json.Marshal(m)
		if err != nil {
			return nil, nil, fmt.Errorf("%w: seed line %d: %w", ErrReplay, i+1, err)
		}
		later = append(later, feedLine{at: at, line: kept})
	}
	return head.Bytes(), later, nil
}

// feed appends the held-back lab lines the step's moment has reached, so the
// twin's state at the step is the lab's and the twin's own writes', in time
// order. A read sees every line up to its second. A write comes before the
// lines of its own second: if the twin makes it, it takes the place of its
// lab act, and what the lab told in that second comes after it.
func (r *replayer) feed(ctx context.Context, s Step) error {
	at, err := sentAt(s)
	if err != nil {
		return err
	}
	if err := r.setClock(ctx, at); err != nil {
		return err
	}
	return r.feedUntil(ctx, func(t time.Time) bool {
		return t.Before(at) || (s.Kind != KindWrite && t.Equal(at))
	})
}

// feedRest appends every line left, each as the clock reaches it. Told all at once they
// would be scheduled, and the log tries the whole of itself again for each that is.
func (r *replayer) feedRest(ctx context.Context) error {
	for len(r.later) > 0 {
		at := r.later[0].at
		if err := r.setClock(ctx, at); err != nil {
			return err
		}
		if err := r.feedUntil(ctx, func(t time.Time) bool { return !t.After(at) }); err != nil {
			return err
		}
	}
	return nil
}

func (r *replayer) feedUntil(ctx context.Context, due func(time.Time) bool) error {
	var batch bytes.Buffer
	n := 0
	for n < len(r.later) && due(r.later[n].at) {
		batch.Write(append(r.later[n].line, '\n'))
		n++
	}
	if n == 0 {
		return nil
	}
	r.later = r.later[n:]
	return r.control(ctx, "/_twin/events", batch.String())
}

// noDrops fails if the twin dropped a scheduled event when its time came:
// something the seed refers to wasn't there, which is how a lab act left out
// for an operation the twin doesn't make shows.
func (r *replayer) noDrops(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.srv.URL+"/_twin/dropped", nil)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrReplay, err)
	}
	res, err := r.client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrReplay, err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	var body struct {
		Dropped []json.RawMessage `json:"dropped"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || len(body.Dropped) > 0 {
		return fmt.Errorf("%w: the twin dropped scheduled events: %s", ErrReplay, clip(string(raw)))
	}
	return nil
}

// checkImplemented fails if the twin answered "not implemented" for a write
// operation the world says it implements, but at the steps where the world
// says it refuses the request (World.Refused), where it fails if it didn't.
func (r *replayer) checkImplemented(res StepResult) error {
	if why, ok := r.refused[res.Step.N]; ok {
		if !res.Unsupported {
			return fmt.Errorf("%w: the twin answered a write RefusedWrites says it refuses (%s): take the step out", ErrReplay, why)
		}
		return nil
	}
	if r.implements == nil {
		return nil
	}
	for _, d := range res.Divergences {
		if d.NotImplemented != "" && r.implements(d.NotImplemented) {
			return fmt.Errorf("%w: the table of implemented writes lists %s, but the twin answered not implemented: %s", ErrReplay, d.NotImplemented, d)
		}
	}
	return nil
}
