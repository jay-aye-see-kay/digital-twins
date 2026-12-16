package server

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestAppReaderStartup is an offline consumer workflow, not a recording.
// The fixture provisions an App ID and key; the consumer discovers the
// installation, mints its own token, and reads only through GitHub APIs.
// https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/generating-a-json-web-token-jwt-for-a-github-app
// https://docs.github.com/en/rest/apps/apps#list-installations-for-the-authenticated-app
// https://docs.github.com/en/rest/apps/apps#create-an-installation-access-token-for-an-app
// https://docs.github.com/en/rest/apps/installations#list-repositories-accessible-to-the-app-installation
// https://docs.github.com/en/graphql/reference/objects#repository
// https://docs.github.com/en/rest/repos/contents#get-repository-content
// The narrowed-token private-repository boundary is believed, not captured.
func TestAppReaderStartup(t *testing.T) {
	c := newIngestClient(t, "")
	f := c.f

	// Fixture provisioning: an App operator knows its client ID and key.
	var app struct {
		ClientID string `json:"client_id"`
	}
	readerDecode(t, f.do(http.MethodGet, "/apps/"+world.App, world.Token(world.Owner), ""), http.StatusOK, &app)
	if app.ClientID == "" {
		t.Fatal("fixture App client ID missing")
	}
	now := start()
	jwt, err := auth.SignJWT(world.AppKey(), app.ClientID, now.Add(-time.Minute), now.Add(9*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	var installations []struct {
		ID      int64 `json:"id"`
		Account struct {
			Login string `json:"login"`
		} `json:"account"`
	}
	readerDecode(t, f.do(http.MethodGet, "/app/installations", jwt, ""), http.StatusOK, &installations)
	var id int64
	for _, in := range installations {
		if in.Account.Login == world.Org {
			if id != 0 || in.ID <= 0 {
				t.Fatalf("ambiguous installation: %+v", installations)
			}
			id = in.ID
		}
	}
	if id == 0 {
		t.Fatalf("installation not found: %+v", installations)
	}
	path := fmt.Sprintf("/app/installations/%d/access_tokens", id)
	var issued struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	readerDecode(t, f.do(http.MethodPost, path, jwt, ""), http.StatusCreated, &issued)
	if issued.Token == "" || issued.Token == world.AppToken || !issued.ExpiresAt.After(now) {
		t.Fatal("missing new token or valid expiry")
	}

	readerListRepositories(t, f, issued.Token)

	readerPrivateReads(t, f, issued.Token)

	readerCheckNarrowed(t, f, path, jwt, issued.Token)
}

func readerPrivateReads(t *testing.T, f *fixture, token string) {
	t.Helper()
	var data struct {
		Repository *struct {
			PullRequest *struct {
				Number int
				Title  string
			}
		}
	}
	syncQueryAs(t, f, token, `{ repository(owner:"acme", name:"ops") { pullRequest(number:1) { number title } } }`, nil, &data)
	if data.Repository == nil || data.Repository.PullRequest == nil || data.Repository.PullRequest.Number != 1 || data.Repository.PullRequest.Title != "Add the deploy runbook" {
		t.Fatalf("private PR: %+v", data.Repository)
	}
	var content struct{ Path, Encoding, Content string }
	readerDecode(t, f.do(http.MethodGet, "/repos/acme/ops/contents/docs/runbook.md", token, ""), http.StatusOK, &content)
	decoded, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(content.Content, "\n", ""))
	const runbook = "# Deploy runbook\n\n1. Check the dashboards.\n2. Run `make deploy`.\n3. Watch the error rate for ten minutes.\n"
	if err != nil || content.Path != "docs/runbook.md" || content.Encoding != "base64" || string(decoded) != runbook {
		t.Fatalf("contents: %+v: %v", content, err)
	}

}

func readerCheckNarrowed(t *testing.T, f *fixture, path, jwt, issuedToken string) {
	t.Helper()
	// A second token restricted to another repo must not read the private repo.
	var narrow struct {
		Token string `json:"token"`
	}
	readerDecode(t, f.do(http.MethodPost, path, jwt, `{"repositories":["api"]}`), http.StatusCreated, &narrow)
	if narrow.Token == "" || narrow.Token == issuedToken {
		t.Fatal("missing distinct narrowed token")
	}
	r := f.do(http.MethodGet, "/repos/acme/ops/contents/docs/runbook.md", narrow.Token, "")
	if r.status != http.StatusNotFound {
		t.Fatalf("narrowed token reached private contents: %d %s", r.status, r.body)
	}
	var narrowedPage struct {
		Repositories []struct {
			FullName string `json:"full_name"`
		} `json:"repositories"`
	}
	readerDecode(t, f.do(http.MethodGet, "/installation/repositories?per_page=100", narrow.Token, ""), http.StatusOK, &narrowedPage)
	if len(narrowedPage.Repositories) != 1 || narrowedPage.Repositories[0].FullName != world.RepoAPI {
		t.Fatalf("narrowed listing: %+v", narrowedPage.Repositories)
	}
	r = f.query(narrow.Token, `{ repository(owner:"acme", name:"ops") { pullRequest(number:1) { title } } }`)
	var denied struct {
		Data struct {
			Repository json.RawMessage `json:"repository"`
		} `json:"data"`
		Errors []struct {
			Type string `json:"type"`
		} `json:"errors"`
	}
	readerDecode(t, r, http.StatusOK, &denied)
	if string(denied.Data.Repository) != "null" || len(denied.Errors) != 1 || denied.Errors[0].Type != "NOT_FOUND" {
		t.Fatalf("narrowed GraphQL read: %s", r.body)
	}
}

func readerListRepositories(t *testing.T, f *fixture, token string) {
	t.Helper()
	// Follow the local Link header, as a client must for large installations.
	repos := map[string]bool{}
	next := "/installation/repositories?per_page=2"
	seen := map[string]bool{}
	for next != "" {
		if seen[next] {
			t.Fatalf("repeated page %s", next)
		}
		seen[next] = true
		r := f.do(http.MethodGet, next, token, "")
		var page struct {
			Repositories []struct {
				FullName string `json:"full_name"`
				Private  bool   `json:"private"`
			} `json:"repositories"`
		}
		readerDecode(t, r, http.StatusOK, &page)
		for _, repo := range page.Repositories {
			if repo.FullName == "" || repos[repo.FullName] {
				t.Fatalf("duplicate or empty repository: %+v", repo)
			}
			repos[repo.FullName] = true
			if repo.FullName == world.RepoOps && !repo.Private {
				t.Fatal("ops is not private")
			}
		}
		next = ""
		for link := range strings.SplitSeq(r.header.Get("Link"), ",") {
			if strings.Contains(link, `rel="next"`) {
				startURL, endURL := strings.Index(link, "<"), strings.Index(link, ">")
				if startURL < 0 || endURL <= startURL || !strings.HasPrefix(link[startURL+1:endURL], f.srv.URL+"/") {
					t.Fatalf("nonlocal next link: %s", link)
				}
				next = strings.TrimPrefix(link[startURL+1:endURL], f.srv.URL)
			}
		}
	}
	if !repos[world.RepoOps] || len(seen) < 2 {
		t.Fatalf("repository discovery: %v, pages %v", repos, seen)
	}

}

func readerDecode(t *testing.T, r reply, status int, out any) {
	t.Helper()
	if r.status != status {
		t.Fatalf("HTTP %d, want %d: %s", r.status, status, r.body)
	}
	if err := json.Unmarshal([]byte(r.body), out); err != nil {
		t.Fatalf("decode response: %v: %s", err, r.body)
	}
}
