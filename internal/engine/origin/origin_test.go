package origin_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
)

// holder is a twin that says whether it is held, and may be broken.
type holder struct {
	held   bool
	broken error
	ended  error // of the last Exclusive
}

func (h *holder) Exclusive(fn func() error) error {
	if h.broken != nil {
		return h.broken
	}
	h.held = true
	defer func() { h.held = false }()
	h.ended = fn()
	return h.ended
}

func fail(w http.ResponseWriter, message string) {
	w.WriteHeader(http.StatusInternalServerError)
	_, _ = io.WriteString(w, message)
}

func ask(t *testing.T, h http.Handler, method, body string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, "http://twin/", strings.NewReader(body)))
	return w
}

var errTrouble = errors.New("trouble")

func TestRunDecidesHoldingTheTwinAndAnswersWithout(t *testing.T) {
	t.Parallel()
	tw := &holder{}
	o := origin.Origin{Twin: tw, Fail: fail}
	run := func(decide origin.Decide) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { o.Run(w, r, decide) })
	}
	got := ask(t, run(func(r *http.Request) (origin.Answer, error) {
		if _, err := io.ReadAll(r.Body); !tw.held || !errors.Is(err, origin.ErrBody) {
			t.Errorf("held %t, and its body: %v", tw.held, err)
		}
		return func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			if tw.held || err != nil {
				t.Errorf("held %t, and its body: %v", tw.held, err)
			}
			_, _ = w.Write(body)
		}, nil
	}), http.MethodPut, "a body")
	if got.Code != http.StatusOK || got.Body.String() != "a body" {
		t.Errorf("%d %s", got.Code, got.Body)
	}

	for want, decide := range map[string]origin.Decide{
		"twin error: trouble":                       func(*http.Request) (origin.Answer, error) { return nil, errTrouble },
		"twin error: " + origin.ErrNoAnswer.Error(): func(*http.Request) (origin.Answer, error) { return nil, nil }, //nolint:nilnil // the mistake being tested
	} {
		if got := ask(t, run(decide), http.MethodGet, ""); got.Code != http.StatusInternalServerError || got.Body.String() != want {
			t.Errorf("%d %s, want %s", got.Code, got.Body, want)
		}
	}
	tw.broken = errTrouble
	if got := ask(t, run(nil), http.MethodGet, ""); got.Body.String() != "twin error: trouble" {
		t.Errorf("a twin that can't be held says %s", got.Body)
	}
}

// slow is a client's end that must not be written to while the twin is held.
type slow struct {
	*httptest.ResponseRecorder

	t  *testing.T
	tw *holder
}

func (w slow) Write(p []byte) (int, error) {
	if w.tw.held {
		w.t.Error("written to holding the twin")
	}
	return w.ResponseRecorder.Write(p) //nolint:wrapcheck // the writer it stands for
}

func TestHoldingSendsWhenTheTwinIsLetGo(t *testing.T) {
	t.Parallel()
	tw := &holder{}
	o := origin.Origin{Twin: tw, Fail: fail}
	for _, c := range []struct {
		method string
		status int // 0 for a handler that says none
		body   string
		length string // the Content-Length it is given
	}{
		{http.MethodGet, 0, "hello", ""},
		{http.MethodGet, http.StatusTeapot, "hello", ""},
		{http.MethodGet, http.StatusNoContent, "", ""},
		{http.MethodHead, 0, "hello", "5"},
		{http.MethodHead, http.StatusNotFound, "none", "4"},
		{http.MethodHead, http.StatusNoContent, "", ""},
		{http.MethodHead, http.StatusNotModified, "", ""},
	} {
		h := o.Holding(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if !tw.held {
				t.Error("it ran without the twin")
			}
			w.Header().Set("X-Its", "own")
			if c.status != 0 {
				w.WriteHeader(c.status)
				w.WriteHeader(http.StatusBadGateway) // the first holds
			}
			_, _ = io.WriteString(w, c.body)
		}))
		w := slow{httptest.NewRecorder(), t, tw}
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), c.method, "/", nil))
		want := c.body
		if c.method == http.MethodHead {
			want = ""
		}
		if w.Code != max(c.status, http.StatusOK) || w.Body.String() != want || w.Header().Get("Content-Length") != c.length || w.Header().Get("X-Its") != "own" {
			t.Errorf("%s of %d %q: %d %q, %v", c.method, c.status, c.body, w.Code, w.Body, w.Header())
		}
	}
	tw.broken = errTrouble
	if got := ask(t, o.Holding(nil), http.MethodGet, ""); got.Code != http.StatusInternalServerError || got.Body.String() != "twin error: trouble" {
		t.Errorf("%d %s", got.Code, got.Body)
	}
}

// What a handler leaves for later is written when the twin is let go, behind the headers
// it had set, and sees the request as it was: a HEAD's length is its own to say.
func TestLater(t *testing.T) {
	t.Parallel()
	tw := &holder{}
	long := func(w http.ResponseWriter, r *http.Request) {
		if tw.held {
			t.Error("written holding the twin")
		}
		w.Header().Set("Content-Length", "4")
		w.WriteHeader(http.StatusAccepted)
		if r.Method != http.MethodHead {
			_, _ = io.WriteString(w, "long")
		}
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Its", "own")
		origin.Later(w, r, long)
	})
	for method, body := range map[string]string{http.MethodGet: "long", http.MethodHead: ""} {
		for how, h := range map[string]http.Handler{"held": origin.Origin{Twin: tw, Fail: fail}.Holding(handler), "by itself": handler} {
			got := ask(t, h, method, "")
			if got.Code != http.StatusAccepted || got.Body.String() != body || got.Header().Get("Content-Length") != "4" || got.Header().Get("X-Its") != "own" {
				t.Errorf("%s, %s: %d %q %v", method, how, got.Code, got.Body, got.Header())
			}
		}
	}
}

func TestURL(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ asked, proto, told, want string }{
		{"http://twin:8080/x", "", "", "http://twin:8080"},
		{"https://twin/x", "", "", "https://twin"},
		{"http://twin/x", "HTTPS", "", "https://twin"},
		{"http://twin/x", "https", "http://told:1/", "http://told:1"},
	} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, c.asked, nil)
		r.Header.Set("X-Forwarded-Proto", c.proto)
		if got := origin.URL(r, c.told); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
}

// TestAFaultThatIsAnswered: a handler that says that the twin failed has its request end with an
// error, for what it did to be rolled back, and its own answer sent, without the mark. A 500 of
// another kind, as a fault rule asks for, is an answer.
func TestAFaultThatIsAnswered(t *testing.T) {
	t.Parallel()
	tw := &holder{}
	o := origin.Origin{Twin: tw, Fail: fail}
	for want, h := range map[string]http.HandlerFunc{
		"in its words: twin error: trouble": func(w http.ResponseWriter, _ *http.Request) { fail(w, "in its words: "+origin.Fault(w, errTrouble)) },
		"as was asked for":                  func(w http.ResponseWriter, _ *http.Request) { fail(w, "as was asked for") },
	} {
		got := ask(t, o.Holding(h), http.MethodGet, "")
		if got.Code != http.StatusInternalServerError || got.Body.String() != want || len(got.Header()) != 0 {
			t.Errorf("%d %s %v, want %s", got.Code, got.Body, got.Header(), want)
		}
		if ended := errors.Is(tw.ended, origin.ErrAnswered); ended != strings.Contains(want, "twin error") {
			t.Errorf("%s: its request ended with %v", want, tw.ended)
		}
	}
}
