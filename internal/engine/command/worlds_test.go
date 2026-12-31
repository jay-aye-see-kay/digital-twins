package command_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// toyWorlds are the worlds of a twin that has a clock and nothing else. Its /hold says so and
// then waits, and its /__control/webhooks/wait until it is told to give up.
type toyWorlds struct {
	*command.Worlds

	t           *testing.T
	url         string
	dir         string
	held, letGo chan struct{}
	sending     chan struct{} // each world that sends webhooks
	fails       error         // how the next of them ends
}

func newToyWorlds(t *testing.T, flags command.From) *toyWorlds {
	t.Helper()
	w := &toyWorlds{t: t, dir: t.TempDir(), held: make(chan struct{}), letGo: make(chan struct{}), sending: make(chan struct{}, 10)}
	flags.DBDir = w.dir
	var err error
	if w.Worlds, err = command.Begin("a-twin", &flags, w.world); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(w.Origin(0))
	w.url = srv.URL
	t.Cleanup(func() {
		srv.Close()
		if err := w.Close(); err != nil {
			t.Error(err)
		}
		if left, err := os.ReadDir(w.dir); err != nil || len(left) != 0 {
			t.Errorf("it left %v, %v", left, err)
		}
	})
	return w
}

func (w *toyWorlds) world(at command.Place) (command.World, error) {
	state, err := engine.NewStateIn(at.DBFile, at.From)
	if err != nil {
		return command.World{}, err
	}
	cfg := engine.Config{State: state}
	if at.From == nil {
		if cfg.Clock, err = clock.NewManual(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
			return command.World{}, err
		}
		cfg.Rand = rng.New(1)
	}
	s, _, err := engine.New(cfg)
	if err != nil {
		return command.World{}, err
	}
	mux := http.NewServeMux()
	mux.Handle("/__control/", control.New(s, nil, nil))
	mux.HandleFunc("/hold", func(rw http.ResponseWriter, _ *http.Request) {
		w.held <- struct{}{}
		<-w.letGo
		_, _ = io.WriteString(rw, s.ReadClock().String())
	})
	mux.HandleFunc("/__control/webhooks/wait", func(_ http.ResponseWriter, r *http.Request) {
		w.held <- struct{}{}
		<-r.Context().Done()
	})
	fails := w.fails
	return command.World{Shell: s, Origins: []http.Handler{mux}, KeepDelivering: func(ctx context.Context) error {
		w.sending <- struct{}{}
		if fails == nil {
			<-ctx.Done()
		}
		return fails
	}}, nil
}

func (w *toyWorlds) ask(method, path, body string) (status int, answer string) {
	w.t.Helper()
	req, err := http.NewRequestWithContext(w.t.Context(), method, w.url+path, strings.NewReader(body))
	if err != nil {
		w.t.Error(err)
		return 0, ""
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		w.t.Error(err)
		return 0, ""
	}
	defer res.Body.Close() //nolint:errcheck // a test's
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		w.t.Error(err)
	}
	return res.StatusCode, string(raw)
}

func (w *toyWorlds) must(method, path, body string) string {
	w.t.Helper()
	status, answer := w.ask(method, path, body)
	if status != http.StatusOK {
		w.t.Fatalf("%s %s: %d %s", method, path, status, answer)
	}
	return answer
}

const snapshot = "/__control/snapshot"

// TestARequestStaysInItsWorld: one that is on its way as a snapshot takes the world's place is
// seen through by the world it came to, and one that waits for webhooks gives up.
func TestARequestStaysInItsWorld(t *testing.T) {
	t.Parallel()
	w := newToyWorlds(t, command.From{})
	<-w.sending
	base := w.must(http.MethodGet, snapshot, "")
	w.must(http.MethodPost, "/__control/clock", `{"advance":"1h"}`)

	answered, gaveUp := make(chan string), make(chan struct{})
	go func() { _, answer := w.ask(http.MethodGet, "/hold", ""); answered <- answer }()
	<-w.held
	go func() { w.ask(http.MethodPost, "/__control/webhooks/wait", ""); close(gaveUp) }()
	<-w.held

	if got := w.must(http.MethodPut, snapshot, base); !strings.Contains(got, `"now":"2026-01-01T00:00:00Z"`) {
		t.Errorf("restored at %s", got)
	}
	<-gaveUp
	<-w.sending // the new world's
	if worlds, err := filepath.Glob(w.dir + "/*/world-*"); err != nil || len(worlds) != 2 {
		t.Errorf("while one has a request there are %v, %v", worlds, err)
	}
	close(w.letGo)
	if got := <-answered; !strings.HasPrefix(got, "at 2026-01-01T01:00:00Z") {
		t.Errorf("a request of the world before was answered %s", got)
	}
}

// TestWhatIsNoSnapshot is refused in plain words, and changes nothing.
func TestWhatIsNoSnapshot(t *testing.T) {
	t.Parallel()
	w := newToyWorlds(t, command.From{})
	base := w.must(http.MethodGet, snapshot, "")
	w.must(http.MethodPost, "/__control/clock", `{"advance":"1h"}`)
	at := strings.Index(base, "version dev (build ")
	if at < 0 {
		t.Fatal("it doesn't say which build made it")
	}
	at += len("version dev (build ")
	for what, bad := range map[string]struct{ body, says string }{
		"nothing":            {"", "not a snapshot of this twin"},
		"a text":             {strings.Repeat("no database, though longer than SQLite's header of a hundred bytes. ", 100), "not a snapshot of this twin: "},
		"a half":             {base[:len(base)/2], "not a snapshot of this twin: "},
		"some of the header": {base[:50], "not a snapshot of this twin: "},
		"another build's":    {base[:at] + "0123456789ab" + base[at+12:], "it was made by version dev (build 0123456789ab), and this is version dev (build "},
	} {
		if status, got := w.ask(http.MethodPut, snapshot, bad.body); status != http.StatusUnprocessableEntity || !strings.Contains(got, bad.says) {
			t.Errorf("%s: %d %s", what, status, got)
		}
		file := filepath.Join(t.TempDir(), "bad.db")
		if err := os.WriteFile(file, []byte(bad.body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := command.Begin("a-twin", &command.From{FromSnapshot: file, DBDir: w.dir}, w.world); err == nil || !strings.Contains(err.Error(), bad.says) {
			t.Errorf("%s, by the flag: %v", what, err)
		}
	}
	if _, err := command.Begin("a-twin", &command.From{FromSnapshot: filepath.Join(w.dir, "none")}, w.world); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("no file: %v", err)
	}
	if status, got := w.ask(http.MethodDelete, snapshot, ""); status != http.StatusMethodNotAllowed {
		t.Errorf("a DELETE: %d %s", status, got)
	}
	if got := w.must(http.MethodGet, "/__control/clock", ""); !strings.Contains(got, "T01:00:00Z") {
		t.Errorf("the twin is at %s", got)
	}
	if worlds, err := filepath.Glob(w.dir + "/*/*"); err != nil || len(worlds) != 1 {
		t.Errorf("they left %v, %v", worlds, err)
	}
}

// TestWhichBuild: a command is known by the build ID that go wrote in it, and one linked without
// by all of its bytes. This test's own binary is the command.
func TestWhichBuild(t *testing.T) {
	t.Parallel()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	at := regexp.MustCompile(`[\w-]{20}(/[\w-]{20}){3}`).FindIndex(binary[:64<<10])
	if at == nil {
		t.Fatal("go wrote no build ID in a test's binary")
	}
	build := func(id, end string) string {
		file := filepath.Join(t.TempDir(), "command")
		if err := os.WriteFile(file, slices.Concat(binary[:at[0]], []byte(id), binary[at[1]:], []byte(end)), 0o600); err != nil {
			t.Fatal(err)
		}
		is, err := command.Build(file)
		if err != nil {
			t.Fatal(err)
		}
		return is
	}
	own, other, none := string(binary[at[0]:at[1]]), strings.Repeat("0123456789abcdefghij/", 4)[:at[1]-at[0]], strings.Repeat("x", at[1]-at[0])
	if is, err := command.Build(self); err != nil || is != build(own, "") || is != build(own, "more") {
		t.Errorf("%s, %v: a build ID says which build it is", is, err)
	}
	if build(own, "") == build(other, "") {
		t.Error("two build IDs are one build")
	}
	if one, same, more := build(none, ""), build(none, ""), build(none, "more"); one != same || one == more {
		t.Error("without a build ID it is its bytes that say which build it is")
	}
}

var errSending = errors.New("a delivery nobody can make sense of")

// TestSendingFails: what ends who sends the webhooks is told, and the end of a world is none.
func TestSendingFails(t *testing.T) {
	t.Parallel()
	w := newToyWorlds(t, command.From{DBInMemory: true})
	w.fails = errSending
	w.must(http.MethodPut, snapshot, w.must(http.MethodGet, snapshot, ""))
	if err := <-w.Failed(); !errors.Is(err, errSending) {
		t.Errorf("%v", err)
	}
}

// TestASnapshotsFlags: it brings its own clock, so a flag of one can't go with it, while a
// variable, which may be set for good, is passed over.
func TestASnapshotsFlags(t *testing.T) {
	t.Parallel()
	for _, other := range []string{"--example-world", "--clock-start 2026-01-01T00:00:00Z", "--clock-step 0", "--clock-run"} {
		if _, _, err := parsed(false, "--from-snapshot x "+other, ""); !errors.Is(err, command.ErrUsage) || !strings.Contains(err.Error(), strings.Fields(other)[0]+" can't go with") {
			t.Errorf("%s: %v", other, err)
		}
	}
	if s, _, err := parsed(true, "--from-snapshot x", "EXAMPLE_WORLD=true"); err != nil || s.FromSnapshot != "x" || !s.DBInMemory {
		t.Errorf("%+v, %v", s, err)
	}
	if s, _, err := parsed(true, "", "DB_IN_MEMORY=false"); err != nil || s.DBInMemory {
		t.Errorf("%+v, %v", s, err)
	}
	if _, _, err := parsed(true, "", "DB_IN_MEMORY=perhaps"); !errors.Is(err, command.ErrUsage) {
		t.Errorf("%v", err)
	}
}
