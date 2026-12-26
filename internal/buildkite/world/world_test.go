package world_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

func committed(t *testing.T) []byte {
	t.Helper()
	seed, err := os.ReadFile("base.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return seed
}

func TestBaseSeedIsCurrent(t *testing.T) {
	t.Parallel()
	want, err := world.Base().JSONL()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(committed(t), want) {
		t.Error("internal/buildkite/world/base.jsonl is stale: run `mise run gen` and commit the result")
	}
}

// asker asks a twin of the committed seed, at the seed's end.
func asker(t *testing.T) func(token, path string) (int, []byte) {
	t.Helper()
	seed := committed(t)
	lines := bytes.Split(bytes.TrimSpace(seed), []byte("\n"))
	var last struct {
		At time.Time `json:"at"`
	}
	if err := json.Unmarshal(lines[len(lines)-1], &last); err != nil {
		t.Fatal(err)
	}
	clk, err := clock.NewManual(last.At)
	if err != nil {
		t.Fatal(err)
	}
	tw, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: bytes.NewReader(seed)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tw.Close() })
	handler, err := server.New(tw, "")
	if err != nil {
		t.Fatal(err)
	}
	return func(token, path string) (int, []byte) {
		t.Helper()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		body, err := io.ReadAll(w.Result().Body)
		if err != nil {
			t.Fatal(err)
		}
		return w.Code, body
	}
}

func TestBaseSavesToTheSameBytes(t *testing.T) {
	t.Parallel()
	if status, saved := asker(t)("", "/_twin/events"); status != http.StatusOK || !bytes.Equal(saved, committed(t)) {
		t.Errorf("%d, and other bytes than the seed's", status)
	}
}

// TestBaseHasABuildInEachState as the REST API shows them. A state that the twin gains
// is one to add here and to the world.
func TestBaseHasABuildInEachState(t *testing.T) {
	t.Parallel()
	status, body := asker(t)(world.AliceToken, "/v2/organizations/"+world.Org+"/builds?per_page=100")
	var builds []struct {
		State   string `json:"state"`
		Blocked bool   `json:"blocked"`
	}
	if err := json.Unmarshal(body, &builds); err != nil || status != http.StatusOK {
		t.Fatalf("%d %s: %v", status, body, err)
	}
	there := map[string]bool{}
	for _, b := range builds {
		state := b.State
		if b.Blocked {
			state += ", blocked"
		}
		there[state] = true
	}
	for _, state := range []string{"scheduled", "running", "failing", "passed", "passed, blocked", "failed", "not_run", "canceling", "canceled"} {
		if !there[state] {
			t.Errorf("no build is %s", state)
		}
	}
}

// TestTokens is what each token of the cast is for.
func TestTokens(t *testing.T) {
	t.Parallel()
	ask := asker(t)
	const clusters, builds = "/v2/organizations/acme/clusters", "/v2/organizations/acme/pipelines/api/builds"
	for token, reads := range map[string][]string{
		world.OwenToken: {"/v2/user", clusters, builds}, world.AliceToken: {"/v2/user", clusters, builds}, world.BobToken: {builds},
	} {
		for _, path := range []string{"/v2/user", clusters, builds} {
			want := http.StatusForbidden
			if slices.Contains(reads, path) {
				want = http.StatusOK
			}
			if status, body := ask(token, path); status != want {
				t.Errorf("%s of %s: %d %s", token, path, status, body)
			}
		}
	}
	var pipelines []struct {
		Slug string `json:"slug"`
	}
	_, body := ask(world.AliceToken, "/v2/organizations/acme/pipelines")
	if err := json.Unmarshal(body, &pipelines); err != nil {
		t.Fatal(err)
	}
	if got := strings.Trim(fmt.Sprint(pipelines), "[]"); got != "{shop} {web} {docs} {release} {api}" {
		t.Errorf("the pipelines are %s", got)
	}
}
