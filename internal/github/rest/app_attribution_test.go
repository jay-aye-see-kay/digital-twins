package rest

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const viaApp = "performed_via_github_app"

// appended appends events and returns the first's sequence, which is the ID
// of the comment or review it makes.
func (f *fixture) appended(jsonl string) int64 {
	f.t.Helper()
	evs := twintest.Appended(f.t, f.tw, func() { f.append(jsonl) })
	if len(evs) == 0 {
		f.t.Fatalf("nothing appended: %s", jsonl)
	}
	return evs[0].Seq
}

// TestAppAttribution: what a bot and a person wrote, as every kind of reader
// sees it, in both versions (docs/app-writers.md#who-wrote-it). A comment
// names its author's App, whoever reads; a person's has null; a review and a
// review comment have no such key; an event has null, a bot's too. The shapes
// were observed on public repositories; that a private App shows is believed.
func TestAppAttribution(t *testing.T) {
	f, apps := newAppWriters(t)
	post := func(actor, repo string) int64 {
		return f.appended(fmt.Sprintf(`{"actor":%q,"type":"issue_comment_posted","payload":{"repo":%q,"number":1,"body":"x"}}`, actor, repo))
	}
	shop, api := map[int64]string{}, map[int64]string{} // comment to its App, "" for a person's
	for _, slug := range []string{world.Gate, world.Critic} {
		shop[post(slug+"[bot]", world.RepoShop)] = slug
	}
	shop[post(world.Bob, world.RepoShop)] = ""
	api[post("critic[bot]", world.RepoAPI)] = world.Critic
	api[post(orgdomain.ActionsBot, world.RepoAPI)] = orgdomain.ActionsApp
	review := f.appended(`{"actor":"gate[bot]","type":"review_submitted","payload":{"repo":"acme/shop","number":1,"state":"commented","body":"x","comments":[{"path":"price.go","line":5,"body":"x"}]}}`)
	approval := f.appended(`{"actor":"bob","type":"review_submitted","payload":{"repo":"acme/shop","number":1,"state":"approved"}}`)
	f.append(fmt.Sprintf(`{"actor":"mender[bot]","type":"review_dismissed","payload":{"repo":"acme/shop","number":1,"review":%d,"message":"Out of date"}}`, approval))

	token := func(slug string) string { return "token:" + apps.Token(slug, world.Org, apptest.Ask{}).Token }
	type reader struct{ name, login string }
	gate := reader{"gate's token", token(world.Gate)}
	members := []reader{
		{"the owner", world.Owner}, {"a member", world.Dana}, {"a collaborator", world.Dave},
		gate, {"critic's token", token(world.Critic)}, {"watcher's token", token(world.Watcher)},
	}
	anyone := []reader{{"the owner", world.Owner}, {"an outsider", world.Erin}, gate, {"nobody", ""}}
	for _, version := range []string{string(Version20221128), string(Version20260310)} {
		for _, c := range []struct {
			repo     string
			readers  []reader
			comments map[int64]string
		}{{world.RepoShop, members, shop}, {world.RepoAPI, anyone, api}} {
			for _, reader := range c.readers {
				t.Run(version+" "+c.repo+" as "+reader.name, func(t *testing.T) {
					f.wantCommentsBy(t, reader.login, version, c.repo, c.comments)
				})
			}
		}
		for _, reader := range members {
			t.Run(version+" reviews as "+reader.name, func(t *testing.T) {
				f.wantReviewsBy(t, reader.login, version, review)
			})
		}
	}
}

// wantCommentsBy asserts each comment's author and App, alone and in every
// list that holds it. comments is each one's App, "" for a person's.
func (f *fixture) wantCommentsBy(t *testing.T, reader, version, repo string, comments map[int64]string) {
	t.Helper()
	get := func(path string) reply {
		r := f.get(reader, "/repos/"+repo+path, "X-GitHub-Api-Version", version)
		wantStatus(t, r, http.StatusOK, "")
		return r
	}
	lists := map[string][]map[string]any{}
	for _, path := range []string{"/issues/1/comments", "/issues/comments", "/issues/1/timeline"} {
		lists[path] = get(path + "?per_page=100").list(t)
	}
	for id, slug := range comments {
		one := get(fmt.Sprintf("/issues/comments/%d", id)).object(t)
		f.wantCommentBy(t, one, slug)
		for path, list := range lists {
			in := byID(list, id)
			if in == nil || !reflect.DeepEqual(in[viaApp], one[viaApp]) || !reflect.DeepEqual(in["user"], one["user"]) {
				t.Errorf("%s has comment %d as %v, want %v", path, id, in, one)
			}
		}
	}
}

func byID(list []map[string]any, id int64) map[string]any {
	for _, o := range list {
		if o["id"] == float64(id) {
			return o
		}
	}
	return nil
}

// wantCommentBy asserts a comment's author, and its App as GET /apps/{slug}
// gives the App to its owner: whole, without installations_count.
func (f *fixture) wantCommentBy(t *testing.T, c map[string]any, slug string) {
	t.Helper()
	app, has := c[viaApp]
	if slug == "" {
		if !has || app != nil || sub(t, c, "user")["type"] != "User" {
			t.Errorf("a person's comment: %v by %v, want null", app, c["user"])
		}
		return
	}
	want := f.get(world.Owner, "/apps/"+slug)
	wantStatus(t, want, http.StatusOK, "")
	if !reflect.DeepEqual(app, any(want.object(t))) {
		t.Errorf("%s: %v\nwant %s", viaApp, app, want.Raw)
	}
	if _, counted := sub(t, c, viaApp)["installations_count"]; counted {
		t.Error("the App has installations_count")
	}
	node := "BOT_"
	if slug == orgdomain.ActionsApp {
		node = "MDM6Qm90" // a legacy ID, "03:Bot", as an account of 2018
	}
	user := sub(t, c, "user")
	if user["login"] != slug+"[bot]" || user["type"] != "Bot" || user["html_url"] != "https://github.com/apps/"+slug || !strings.HasPrefix(str(t, user, "node_id"), node) {
		t.Errorf("the author: %v", user)
	}
	if c["author_association"] != "NONE" {
		t.Errorf("the association: %v", c["author_association"])
	}
}

// wantReviewsBy asserts gate's review, its comment and mender's dismissal.
func (f *fixture) wantReviewsBy(t *testing.T, reader, version string, review int64) {
	t.Helper()
	get := func(path string) reply {
		r := f.get(reader, "/repos/acme/shop"+path, "X-GitHub-Api-Version", version)
		wantStatus(t, r, http.StatusOK, "")
		return r
	}
	inline := get(fmt.Sprintf("/pulls/1/reviews/%d/comments", review)).list(t)
	if len(inline) != 1 {
		t.Fatalf("the review's comments: %v", inline)
	}
	timeline := get("/issues/1/timeline?per_page=100").list(t)
	for name, o := range map[string]map[string]any{
		"review":          get(fmt.Sprintf("/pulls/1/reviews/%d", review)).object(t),
		"its comment":     inline[0],
		"comment alone":   get(fmt.Sprintf("/pulls/comments/%d", num(t, inline[0], "id"))).object(t),
		"timeline review": byID(timeline, review),
	} {
		if _, has := o[viaApp]; has {
			t.Errorf("%s has %s", name, viaApp)
		}
		if o == nil || sub(t, o, "user")["login"] != "gate[bot]" || o["author_association"] != "NONE" {
			t.Errorf("%s: %v by %v", name, o["author_association"], o["user"])
		}
	}
	for name, list := range map[string][]map[string]any{"timeline": timeline, "events": get("/issues/1/events").list(t)} {
		found := false
		for _, ev := range list {
			if ev["event"] != eventReviewDismissed {
				continue
			}
			found = true
			if app, has := ev[viaApp]; !has || app != nil || sub(t, ev, "actor")["login"] != "mender[bot]" {
				t.Errorf("%s: the dismissal is by %v via %v (sent %t), want mender[bot] and null", name, ev["actor"], app, has)
			}
		}
		if !found {
			t.Errorf("%s has no dismissal", name)
		}
	}
}

// TestAppWriteReadsBack: what an App's write answers is what is read later,
// by a fresh token and by a person, in both versions.
func TestAppWriteReadsBack(t *testing.T) {
	for _, version := range []string{string(Version20221128), string(Version20260310)} {
		t.Run(version, func(t *testing.T) {
			f, apps := newAppWriters(t)
			f.openToApps(opIssuesCreateComment, opIssuesUpdateComment, opPullsCreateReview, opPullsSubmitReview, opPullsUpdateReview,
				opPullsCreateReviewComment, opPullsCreateReviewReply, opPullsUpdateReviewComment)
			token := func() string { return "token:" + apps.Token(world.Gate, world.Org, apptest.Ask{}).Token }
			write := func(method, path, body string, status int) map[string]any {
				r := f.send(method, token(), "/repos/acme/shop"+path, body, "X-GitHub-Api-Version", version)
				wantStatus(t, r, status, "")
				return r.object(t)
			}
			same := func(got map[string]any, path string) {
				for _, reader := range []string{token(), world.Dana} {
					r := f.get(reader, "/repos/acme/shop"+path, "X-GitHub-Api-Version", version)
					wantStatus(t, r, http.StatusOK, "")
					if !reflect.DeepEqual(r.object(t), got) {
						t.Errorf("%s reads %s\nwas written as %v", path, r.Raw, got)
					}
				}
			}
			at := func(path string, o map[string]any) string { return fmt.Sprintf(path, num(t, o, "id")) }

			c := write(http.MethodPost, "/issues/1/comments", `{"body":"one"}`, http.StatusCreated)
			f.wantCommentBy(t, c, world.Gate)
			same(c, at("/issues/comments/%d", c))
			c = write(http.MethodPatch, at("/issues/comments/%d", c), `{"body":"two"}`, http.StatusOK)
			f.wantCommentBy(t, c, world.Gate)
			same(c, at("/issues/comments/%d", c))

			sha := str(t, sub(t, f.get(world.Owner, "/repos/acme/shop/pulls/1").object(t), "head"), "sha")
			inline := write(http.MethodPost, "/pulls/1/comments", fmt.Sprintf(`{"body":"one","path":"price.go","line":5,"commit_id":%q}`, sha), http.StatusCreated)
			same(inline, at("/pulls/comments/%d", inline))
			answer := write(http.MethodPost, at("/pulls/1/comments/%d/replies", inline), `{"body":"two"}`, http.StatusCreated)
			same(answer, at("/pulls/comments/%d", answer))
			answer = write(http.MethodPatch, at("/pulls/comments/%d", answer), `{"body":"three"}`, http.StatusOK)
			same(answer, at("/pulls/comments/%d", answer))

			rv := write(http.MethodPost, "/pulls/1/reviews", `{"body":"one"}`, http.StatusOK)
			rv = write(http.MethodPost, at("/pulls/1/reviews/%d/events", rv), `{"event":"COMMENT"}`, http.StatusOK)
			same(rv, at("/pulls/1/reviews/%d", rv))
			rv = write(http.MethodPut, at("/pulls/1/reviews/%d", rv), `{"body":"two"}`, http.StatusOK)
			same(rv, at("/pulls/1/reviews/%d", rv))
			for _, o := range []map[string]any{inline, answer, rv} {
				if _, has := o[viaApp]; has || sub(t, o, "user")["login"] != "gate[bot]" {
					t.Errorf("by %v, with %s: %t", o["user"], viaApp, has)
				}
			}
		})
	}
}

// TestAppUnrenderable: an App registered without its homepage or permissions
// has no object to serve, so its write is refused by name before anything is
// appended. A repository out of reach and a missing issue are answered first.
func TestAppUnrenderable(t *testing.T) {
	const refusal = "not implemented: an App registered without its homepage or permissions"
	for name, told := range map[string]string{
		"neither": "", "no homepage": `,"permissions":{"pull_requests":"write","metadata":"read"}`, "no permissions": `,"url":"https://acme.test/blank"`,
	} {
		t.Run(name, func(t *testing.T) {
			f, _ := newAppWriters(t)
			f.append(`{"actor":"owen","type":"app_registered","payload":{"slug":"blank","name":"Blank","owner":"acme"` + told + `}}
{"actor":"owen","type":"app_installed","payload":{"app":"blank","org":"acme","repository_selection":"selected","repositories":["shop"],"permissions":{"pull_requests":"write","metadata":"read"}}}
{"actor":"twin","type":"token_issued","payload":{"token":"blank-token","login":"blank[bot]"}}`)
			f.openToApps(opIssuesCreateComment, opPullsCreateReview, opPullsCreateReviewComment)
			for _, c := range []struct {
				path, body, message string
				status              int
			}{
				{"shop/issues/1/comments", `{"body":"x"}`, refusal, http.StatusNotImplemented},
				{"shop/pulls/1/reviews", `{"body":"x","event":"COMMENT"}`, refusal, http.StatusNotImplemented},
				{"shop/pulls/1/comments", fmt.Sprintf(`{"body":"x","path":"price.go","line":5,"commit_id":%q}`, f.branchSHA(world.Owner, world.RepoShop, "bulk-discount")), refusal, http.StatusNotImplemented},
				{"shop/issues/99/comments", `{"body":"x"}`, "Not Found", http.StatusNotFound},
				{"site/issues/1/comments", `{"body":"x"}`, "Resource not accessible by integration", http.StatusForbidden},
			} {
				var r reply
				twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPost, "token:blank-token", "/repos/acme/"+c.path, c.body) })
				wantStatus(t, r, c.status, c.message)
			}
			// A seed can still tell one: its readers get the same refusal, not a
			// null that says no App.
			f.append(`{"actor":"blank[bot]","type":"issue_comment_posted","payload":{"repo":"acme/shop","number":1,"body":"x"}}`)
			wantStatus(t, f.get(world.Owner, "/repos/acme/shop/issues/1/comments"), http.StatusNotImplemented, refusal)
		})
	}
}
