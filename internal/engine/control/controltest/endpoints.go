package controltest

import (
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// ours is what a refusal says of the twin's own ways, which are nobody's who asks.
var ours = regexp.MustCompile(`event \d|invalid event|unknown reference|bad request|json:|Go struct`)

// Plain checks that a refusal is in words for who asked.
func Plain(t *testing.T, body string) {
	t.Helper()
	if found := ours.FindString(body); found != "" {
		t.Errorf("a refusal speaks of %q: %s", found, body)
	}
}

// Endpoints checks that GET /__control/ lists a twin's endpoints, these among them, and that each
// takes a body of JSON and nothing after it.
func Endpoints(t *testing.T, ask func(method, path, body string) (status int, answer string), among ...string) {
	t.Helper()
	status, answer := ask(http.MethodGet, "/__control/", "")
	var list struct {
		Endpoints map[string][]string `json:"endpoints"`
	}
	if err := json.Unmarshal([]byte(answer), &list); err != nil || status != http.StatusOK {
		t.Fatalf("%d %s: %v", status, answer, err)
	}
	for _, path := range append(among, "/__control/status", "/__control/clock") {
		if list.Endpoints[path] == nil {
			t.Errorf("%s isn't among %s", path, answer)
		}
	}
	for path, methods := range list.Endpoints {
		path = regexp.MustCompile(`\{\w+(\.\.\.)?\}`).ReplaceAllString(path, "1")
		for _, method := range methods {
			// These take bytes.
			if method == http.MethodGet || method == http.MethodDelete || slices.Contains([]string{"/__control/snapshot", "/__control/runner/artifacts"}, path) {
				continue
			}
			for body, says := range map[string]string{`{} {}`: "something after the JSON", `{"no such member":1}`: "no such member", `[]`: "won't do", `{`: "isn't JSON"} {
				status, answer := ask(method, path, body)
				if status != http.StatusBadRequest || !strings.Contains(answer, says) {
					t.Errorf("%s %s %s: %d %s, want a 400 with %q", method, path, body, status, answer, says)
				}
				Plain(t, answer)
			}
		}
	}
}
