package fidelity

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// openBlobs is a store in a directory of its own for a recording that sends
// anything to a registry, which streams from files and into them. One of the API
// alone needs none (nil).
func openBlobs(rec *Recording) (store *blob.Store, cleanup func(), err error) {
	if !slices.ContainsFunc(rec.Steps, func(s Step) bool { return s.Origin != OriginAPI }) {
		return nil, func() {}, nil
	}
	dir, err := os.MkdirTemp("", "fidelity-blobs-")
	if err != nil {
		return nil, nil, fmt.Errorf("%w: blobs: %w", ErrReplay, err)
	}
	if store, err = blob.New(dir); err != nil {
		return nil, nil, errors.Join(fmt.Errorf("%w: blobs: %w", ErrReplay, err), os.RemoveAll(dir))
	}
	return store, func() {
		_ = store.Close()
		_ = os.RemoveAll(dir)
	}, nil
}

// serveRegistries starts the registries' origins that a recording sends requests
// to: one of the API alone has none. Each says GitHub's own address for itself,
// as the API does, so the URLs it writes compare with GitHub's.
func serveRegistries(tw *twin.Twin, rec *Recording) map[string]*httptest.Server {
	used := map[string]bool{}
	for _, s := range rec.Steps {
		used[s.Origin] = true
	}
	out := map[string]*httptest.Server{}
	for _, o := range registryOrigins() {
		if used[o.origin] {
			out[o.origin] = httptest.NewServer(o.serve(tw, o.url))
		}
	}
	return out
}

// registryStep replays a step on a registry's origin. What the twin gives there
// is kept for the steps that send it back: a token, or a Location.
func (r *replayer) registryStep(ctx context.Context, b *binder, s Step) (StepResult, error) {
	req, missing, err := r.registryRequest(ctx, b, s)
	if err != nil {
		return StepResult{Step: s}, err
	}
	if missing != "" {
		res := unboundStep(s, missing)
		// Not implemented, if that is why the step that should have given it
		// gave nothing.
		p, _ := parseWhole(missing)
		if why := r.declined[p.key]; why != "" && (p.class == clsToken || p.class == clsLocation) {
			res.Divergences[0].NotImplemented, r.declined[s.N] = why, why
		}
		return res, nil
	}
	got, raw, err := r.do(req)
	if err != nil {
		return StepResult{Step: s}, err
	}
	b.keep(clsLocation, s.N, got.header.Get("Location"))
	if path, _, _ := strings.Cut(s.Request.Path, "?"); path == tokenPath {
		var gave struct {
			Token string `json:"token"`
		}
		if json.Unmarshal(raw, &gave) == nil {
			b.keep(clsToken, s.N, gave.Token)
		}
	}
	if got.status == http.StatusNotImplemented {
		r.declined[s.N] = declinedBy(s, raw)
	}
	return comparedStep(StepResult{Step: s}, b, got, raw, nil), nil
}

// keep remembers what a step gave, for a later request to send back.
func (b *binder) keep(class string, step int, v string) {
	if v == "" {
		return
	}
	if b.gave[class] == nil {
		b.gave[class] = map[int]string{}
	}
	b.gave[class][step] = v
}

// declinedBy is what a registry of the twin's says it doesn't implement, in a 501
// of either registry's shape. A HEAD's has no words, so it is the request.
func declinedBy(s Step, raw []byte) string {
	var body struct {
		Error  string `json:"error"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	said := s.Request.Method + " " + s.Request.Path
	if json.Unmarshal(raw, &body) == nil {
		switch {
		case body.Error != "":
			said = body.Error
		case len(body.Errors) > 0:
			said = body.Errors[0].Message
		}
	}
	return originName(s.Origin) + ": " + strings.TrimPrefix(said, "not implemented by the twin: ")
}

// followRE is a request to the URL an earlier step gave, with what the client
// added to its query.
var followRE = regexp.MustCompile(`^(\{\{location:\d+\}\})(.*)$`)

// registryRequest builds the twin request for a registry's step. missing names a
// placeholder the twin never gave.
func (r *replayer) registryRequest(ctx context.Context, b *binder, s Step) (*http.Request, string, error) {
	at, missing := r.registryURL(b, s)
	if missing != "" {
		return nil, missing, nil
	}
	body, err := registryBytes(s.Request.Body)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrReplay, err)
	}
	req, err := http.NewRequestWithContext(ctx, s.Request.Method, at, bytes.NewReader(body))
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrReplay, err)
	}
	for _, h := range s.Request.Headers {
		v := h[1]
		if h[0] == headerAuthorization {
			if v, err = r.credential(s.Persona, v); err != nil {
				return nil, "", err
			}
		}
		v, missing := fill(b, v)
		if missing != "" {
			return nil, missing, nil
		}
		req.Header.Add(h[0], v)
	}
	return req, "", nil
}

// registryURL is where the twin serves what a step asks for: the path on the
// step's origin, or the URL that the twin gave for the one GitHub did, which may
// be on that origin and nowhere else (twinOnly).
func (r *replayer) registryURL(b *binder, s Step) (at, missing string) {
	base := r.registries[s.Origin].URL
	m := followRE.FindStringSubmatch(s.Request.Path)
	if m == nil {
		path, missing := fill(b, s.Request.Path)
		return base + path, missing
	}
	if at, missing = fill(b, m[1]); missing != "" {
		return "", missing
	}
	for _, o := range registryOrigins() {
		if o.origin == s.Origin {
			at = strings.TrimPrefix(at, o.url)
		}
	}
	if strings.HasPrefix(at, "/") {
		at = base + at
	}
	if more := strings.TrimLeft(m[2], "?&"); more != "" {
		sep := "?"
		if strings.Contains(at, "?") {
			sep = "&"
		}
		at += sep + more
	}
	return at, ""
}

var errNoCredential = errors.New("a registry's step sends the token of a persona the world has none for")

// credential puts the persona's GitHub token in a registry's Authorization. A
// Basic one has it as the password; the user name can be anything.
func (r *replayer) credential(persona, v string) (string, error) {
	scheme, what, _ := strings.Cut(v, " ")
	if p, ok := parseWhole(what); !ok || p.class != clsCredential {
		return v, nil
	}
	tok, err := r.token(persona)
	if err != nil {
		return "", err
	}
	if tok == "" {
		return "", fmt.Errorf("%w: %w: %s", ErrReplay, errNoCredential, strconv.Quote(persona))
	}
	if scheme == "Basic" {
		tok = base64.StdEncoding.EncodeToString([]byte(persona + ":" + tok))
	}
	return scheme + " " + tok, nil
}
