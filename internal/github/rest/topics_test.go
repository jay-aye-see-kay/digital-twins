package rest

import (
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// names reads a topics body's names.
func names(t *testing.T, r reply) []any {
	t.Helper()
	got, ok := r.object(t)["names"].([]any)
	if !ok {
		t.Fatalf("no names: %s", r.Raw)
	}
	return got
}

// TestTopicsRead (card 074): GET /repos/{o}/{r}/topics is the topics in the
// order they were given, to whoever can read the repository, and every
// repository body carries them.
func TestTopicsRead(t *testing.T) {
	f := newBase(t)
	f.append(eventlog.By("mia", orgdomain.RepoTopicsReplaced{Repo: "acme/api", Names: []string{"api", "go"}}),
		eventlog.By("owen", orgdomain.RepoTopicsReplaced{Repo: "acme/ops", Names: []string{"operations"}}))
	for _, c := range []struct {
		login, repo string
		status      int
		want        []any
	}{
		{"", "frank/dotfiles", http.StatusOK, []any{"dotfiles", "shell"}}, // the base world's (world.tellTopics)
		{"alice", "frank/notes", http.StatusOK, []any{"notes"}},
		{"erin", "frank/notes", http.StatusNotFound, nil},
		{"", "acme/api", http.StatusOK, []any{"api", "go"}},
		{"erin", "frank/dotfiles", http.StatusOK, []any{"dotfiles", "shell"}},
		{"bob", "acme/ops", http.StatusOK, []any{"operations"}},
		{"erin", "acme/ops", http.StatusNotFound, nil},
		{world.Owner, "acme/billing", http.StatusOK, []any{}},
	} {
		r := f.get(c.login, "/repos/"+c.repo+"/topics")
		if r.Status != c.status {
			t.Fatalf("%s reads %s's topics: %d %s", c.login, c.repo, r.Status, r.Raw)
		}
		if c.status != http.StatusOK {
			continue
		}
		if got := names(t, r); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s's topics as %s: %v, want %v", c.repo, c.login, got, c.want)
		}
		if r.Header.Get("Last-Modified") != "" {
			t.Errorf("a topics read has Last-Modified %q", r.Header.Get("Last-Modified"))
		}
		if got := f.get(c.login, "/repos/"+c.repo).object(t)["topics"]; !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s's body has topics %v, want %v", c.repo, got, c.want)
		}
	}
}

// TestTopicsReplace: a maintainer's PUT appends one RepoTopicsReplaced with
// the names as GitHub saves them, and answers with the list a read gives.
func TestTopicsReplace(t *testing.T) {
	f := newBase(t)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPut, "mia", "/repos/acme/api/topics", `{"names":["Go","cli","go"]}`)
	}, twintest.Want{Actor: "mia", Payload: orgdomain.RepoTopicsReplaced{Repo: "acme/api", Names: []string{"go", "cli"}}})
	wantStatus(t, r, http.StatusOK, "")
	// The event keeps the order sent; reads list them by name (captured:
	// org-writes repo-2 017 and 018).
	if got := names(t, r); !reflect.DeepEqual(got, []any{"cli", "go"}) {
		t.Errorf("the answer's names %v", got)
	}
	if got := names(t, f.get("erin", "/repos/acme/api/topics")); !reflect.DeepEqual(got, []any{"cli", "go"}) {
		t.Errorf("read back %v", got)
	}
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPut, world.Owner, "/repos/acme/api/topics", `{"names":[]}`)
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.RepoTopicsReplaced{Repo: "acme/api", Names: []string{}}})
	if got := names(t, r); len(got) != 0 {
		t.Errorf("cleared, the answer has %v", got)
	}
}

// TestTopicsReplaceRefusals: who may not replace topics, and what isn't a
// topic list, and what each is told.
func TestTopicsReplaceRefusals(t *testing.T) {
	f := newBase(t)
	f.append(eventlog.By("owen", orgdomain.RepoArchived{Repo: "acme/billing"}),
		eventlog.By("frank", orgdomain.TokenIssued{Token: "gist-only", Login: "frank", Scopes: []string{"gist"}}))
	quoted := make([]string, orgdomain.MaxTopics+1)
	for i := range quoted {
		quoted[i] = `"t` + strconv.Itoa(i) + `"`
	}
	many := `{"names":[` + strings.Join(quoted, ",") + `]}`
	cases := []struct {
		name, login, repo, body string
		status                  int
		message                 string
	}{
		{"anonymous", "", "acme/api", `{"names":["x"]}`, http.StatusUnauthorized, "Requires authentication"},
		{"the App's bot", world.AppBot, "acme/api", `{"names":["x"]}`, http.StatusForbidden, "Resource not accessible by integration"},
		// Below maintain, a viewer who sees it gets 404 (captured: org-writes repo-2 016).
		{"a writer", "alice", "acme/api", `{"names":["x"]}`, http.StatusNotFound, "Not Found"},
		{"a reader of a public repository", "erin", "acme/api", `{"names":["x"]}`, http.StatusNotFound, "Not Found"},
		{"one the viewer can't see", "erin", "acme/ops", `{"names":["x"]}`, http.StatusNotFound, "Not Found"},
		{"a token without repo", "token:gist-only", "frank/dotfiles", `{"names":["x"]}`, http.StatusNotFound, "Not Found"},
		{"an archived repository", world.Owner, "acme/billing", `{"names":["x"]}`, http.StatusForbidden, msgArchived},
		{"an invalid topic", world.Owner, "acme/api", `{"names":["ok","Bad Topic"]}`, http.StatusUnprocessableEntity, "Validation Failed"},
		{"too many topics", world.Owner, "acme/api", many, http.StatusUnprocessableEntity, "Validation Failed"},
		{"no names", world.Owner, "acme/api", `{}`, http.StatusUnprocessableEntity, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var r reply
			twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPut, c.login, "/repos/"+c.repo+"/topics", c.body) })
			wantStatus(t, r, c.status, c.message)
		})
	}
	r := f.send(http.MethodPut, world.Owner, "/repos/acme/api/topics", `{"names":["ok","Bad Topic"]}`)
	// The errors are plain strings, the rule (captured: org-writes repo-2 019).
	if errs, _ := r.object(t)["errors"].([]any); !reflect.DeepEqual(errs, []any{msgTopicRule}) {
		t.Errorf("the 422's errors: %s", r.Raw)
	}
	r = f.send(http.MethodPut, world.Owner, "/repos/acme/api/topics", many)
	if errs, _ := r.object(t)["errors"].([]any); !reflect.DeepEqual(errs, []any{msgTooManyTopics}) {
		t.Errorf("too many topics' errors: %s", r.Raw)
	}
}
