package registry_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/container"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/npm"
)

// script scripts a fault rule, which must be accepted.
func (f *fixture) script(rule string) {
	f.t.Helper()
	if a := f.do(http.MethodPost, f.api.URL+"/__control/faults", "", rule); a.status != http.StatusOK {
		f.t.Fatalf("%s: %d %s", rule, a.status, a.body)
	}
}

// matched is how many requests each rule matched, oldest first.
func (f *fixture) matched() []int64 {
	f.t.Helper()
	var out struct {
		Rules []struct {
			Matched int64 `json:"matched"`
		} `json:"rules"`
	}
	a := f.do(http.MethodGet, f.api.URL+"/__control/faults", "", "")
	if err := json.Unmarshal([]byte(a.body), &out); err != nil {
		f.t.Fatalf("%s: %v", a.body, err)
	}
	counts := make([]int64, 0, len(out.Rules))
	for _, r := range out.Rules {
		counts = append(counts, r.Matched)
	}
	return counts
}

// A rule matches the requests of the one origin it names, or the API's if it
// names none, though each has the same path.
func TestARuleIsOfOneOrigin(t *testing.T) {
	t.Parallel()
	f := newFixture(t, func(*fixture) http.HandlerFunc { return nil })
	docker, node := httptest.NewServer(container.New(f.twin.Twin, "")), httptest.NewServer(npm.New(f.twin.Twin, ""))
	defer docker.Close()
	defer node.Close()
	hosts := []string{f.api.URL, docker.URL, node.URL}
	statuses := func() (got [3]int) {
		for i, host := range hosts {
			got[i] = f.do(http.MethodGet, host+"/zen", "", "").status
		}
		return got
	}
	unfaulted := statuses()

	f.script(`{"path":"/**","effect":"bad_gateway","after":1}`)
	f.script(`{"registry":"container","path":"/**","effect":"service_unavailable","after":1}`)
	f.script(`{"registry":"npm","path":"/**","effect":"too_many_requests","after":1}`)
	if got := statuses(); got != unfaulted {
		t.Errorf("the first of each is %v, want %v", got, unfaulted)
	}
	if got, want := statuses(), [3]int{502, 503, 429}; got != want {
		t.Errorf("the second of each is %v, want %v", got, want)
	}
	if got := f.matched(); !slices.Equal(got, []int64{2, 2, 2}) {
		t.Errorf("the rules matched %v requests, want 2 each", got)
	}
}

// Each registry's failures are in its own shape, with its constant headers.
func TestFaultShapes(t *testing.T) {
	t.Parallel()
	f := newFixture(t, func(*fixture) http.HandlerFunc { return nil })
	hosts := map[string]http.Handler{"container": container.New(f.twin.Twin, ""), "npm": npm.New(f.twin.Twin, "")}
	for _, c := range []struct {
		registry, effect string
		status           int
		media, retry     string
		body             string
	}{
		{"container", `"too_many_requests"`, 429, "application/json", "60", `{"errors":[{"code":"TOOMANYREQUESTS","message":"too many requests"}]}` + "\n"},
		{"container", `"too_many_requests","retry_after":5`, 429, "application/json", "5", `{"errors":[{"code":"TOOMANYREQUESTS","message":"too many requests"}]}` + "\n"},
		{"container", `"bad_gateway"`, 502, "", "", ""},
		{"container", `"service_unavailable"`, 503, "", "", ""},
		{"npm", `"too_many_requests"`, 429, "text/plain; charset=utf-8", "60", `{"error":"too many requests"}` + "\n"},
		{"npm", `"bad_gateway"`, 502, "", "", ""},
	} {
		f.script(`{"registry":"` + c.registry + `","method":"GET","path":"/v2","times":1,"effect":` + c.effect + `}`)
		w := httptest.NewRecorder()
		hosts[c.registry].ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v2/", nil))
		h := w.Header()
		if w.Code != c.status || h.Get("Content-Type") != c.media || h.Get("Retry-After") != c.retry || w.Body.String() != c.body {
			t.Errorf("%s %s: %d %v %s", c.registry, c.effect, w.Code, h, w.Body)
		}
		if h.Get("Server") != "github.com" || h.Get("X-Github-Request-Id") == "" || h.Get("Date") != "Thu, 01 Jan 2026 01:00:00 GMT" {
			t.Errorf("%s %s: headers %v", c.registry, c.effect, h)
		}
	}
}

// What a client gets of an answer cut off, and that what is no longer than the cut
// is whole, a request too.
func TestCutOff(t *testing.T) {
	t.Parallel()
	read := make(chan string, 1)
	f := newFixture(t, func(*fixture) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPut {
				b, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				read <- string(b)
			}
			if r.URL.Path != "/unsaid" {
				w.Header().Set("Content-Length", "10")
			}
			_, _ = io.WriteString(w, "01234")
			_, _ = io.WriteString(w, "56789")
		}
	})
	const whole = "0123456789"
	for _, c := range []struct {
		method, path, body string
		bytes              int
		got                string // of the answer
		cut                bool
	}{
		{http.MethodGet, "/", "", 0, "", true},
		{http.MethodGet, "/", "", 3, "012", true},
		{http.MethodGet, "/", "", 5, "01234", true},
		{http.MethodGet, "/", "", 7, "0123456", true},
		{http.MethodGet, "/unsaid", "", 7, "0123456", true},
		{http.MethodGet, "/", "", 10, whole, false},
		{http.MethodGet, "/", "", 11, whole, false},
		{http.MethodPut, "/", "a body", 6, whole, false},
		{http.MethodPut, "/", "a body", 7, whole, false},
	} {
		what := c.method + " " + c.path + " cut at " + strconv.Itoa(c.bytes)
		f.script(`{"registry":"container","path":"` + c.path + `","times":1,"effect":"cut_off","bytes":` + strconv.Itoa(c.bytes) + `}`)
		res := f.open(c.method, f.reg.URL+c.path, "", strings.NewReader(c.body))
		b, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if string(b) != c.got || errors.Is(err, io.ErrUnexpectedEOF) != c.cut || !c.cut && err != nil {
			t.Errorf("%s: %q, %v", what, b, err)
		}
		if c.path != "/unsaid" && res.ContentLength != 10 {
			t.Errorf("%s promises %d bytes", what, res.ContentLength)
		}
		if c.method == http.MethodPut {
			if got := <-read; got != c.body {
				t.Errorf("%s: the handler read %q", what, got)
			}
		}
	}
}

// A request cut off gets no answer, though its handler wrote one.
func TestCutOffOnTheWayIn(t *testing.T) {
	t.Parallel()
	read := make(chan string, 1)
	f := newFixture(t, func(*fixture) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			b, err := io.ReadAll(r.Body)
			if !errors.Is(err, registry.ErrCutOff) {
				t.Error(err)
			}
			read <- string(b)
			_, _ = io.WriteString(w, "an answer")
		}
	})
	for bytes, want := range []string{"", "a", "a ", "a b", "a bo", "a bod"} {
		f.script(`{"registry":"container","path":"/","times":1,"effect":"cut_off","bytes":` + strconv.Itoa(bytes) + `}`)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, f.reg.URL, strings.NewReader("a body"))
		if err != nil {
			t.Fatal(err)
		}
		req.GetBody = nil // so that the client can't send it again unasked
		res, err := http.DefaultClient.Do(req)
		if err == nil {
			_ = res.Body.Close()
			t.Errorf("a request cut at %d is answered %d", bytes, res.StatusCode)
		}
		if got := <-read; got != want {
			t.Errorf("a request cut at %d: the handler read %q, want %q", bytes, got, want)
		}
	}
	f.apiAnswers("afterwards")
}

// Over HTTP/2, as over TLS, it is the stream that ends.
func TestCutOffOverHTTP2(t *testing.T) {
	t.Parallel()
	f := newFixture(t, func(*fixture) http.HandlerFunc { return nil })
	srv := httptest.NewUnstartedServer(f.origin.Front(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Length", "10")
		_, _ = io.WriteString(w, "0123456789")
	})))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	f.script(`{"registry":"container","path":"/","times":2,"effect":"cut_off","bytes":3}`)
	for _, body := range []string{"", "a body", "whole"} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, srv.URL, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.GetBody = nil
		res, err := srv.Client().Do(req)
		if body == "a body" {
			if err == nil {
				_ = res.Body.Close()
				t.Errorf("a request cut off is answered %d", res.StatusCode)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if cut := body == ""; res.ProtoMajor != 2 || res.ContentLength != 10 || cut != (err != nil) || cut && string(b) != "012" {
			t.Errorf("%q: %s %d %q, %v", body, res.Proto, res.ContentLength, b, err)
		}
	}
}
