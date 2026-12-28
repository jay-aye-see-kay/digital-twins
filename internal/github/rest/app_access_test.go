package rest

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/budget"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/optable"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// openToApps serves the fixture's twin with the operations open to Apps, as
// their rows in the operations table would once they say "allowed": how a
// write's path is tested before it is enabled. The table itself is left alone.
// A card that enables one deletes it from its tests' calls.
func (f *fixture) openToApps(ops ...string) {
	f.t.Helper()
	table := maps.Clone(optable.Must())
	for _, op := range ops {
		row := table[op]
		if row.App != optable.AppUnmodelled {
			f.t.Fatalf("%s isn't closed to Apps: test it as it is served", op)
		}
		row.App = optable.AppAllowed
		table[op] = row
	}
	limits := ratelimit.New(ratelimit.Raised(1 << 30)...)
	h, err := newAPI(f.tw.Clock(), f.tw.Draws(), auth.New(f.tw.Reader(), f.tw.Clock()), budget.New(f.tw.Reader(), limits.On(f.tw.Clock()), f.tw.Clock()),
		f.tw.Reader(), f.tw.Pulls(), f.tw.Writer(), "", table)
	if err != nil {
		f.t.Fatal(err)
	}
	f.h = h
}

// filer is an App with issues:write and no pull_requests, on acme/shop.
const filer = `{"actor":"owen","type":"app_registered","payload":{"slug":"filer","name":"Filer","owner":"acme","url":"https://acme.test/filer","permissions":{"issues":"write","metadata":"read"}}}
{"actor":"owen","type":"app_installed","payload":{"app":"filer","org":"acme","repository_selection":"selected","repositories":["shop"],"permissions":{"issues":"write","metadata":"read"}}}
{"actor":"twin","type":"token_issued","payload":{"token":"filer-token","login":"filer[bot]"}}`

// TestAppConversationAccess: which tokens may comment on and review which
// pull requests (docs/app-writers.md#grants and #refusals; believed). An accepted write is
// judged by its event and its answer, which a later read by a person repeats.
func TestAppConversationAccess(t *testing.T) {
	f, apps := newAppWriters(t)
	f.append(filer)
	full := apps.Token(world.Gate, world.Org, apptest.Ask{}).Token
	critic := apps.Token(world.Critic, world.Org, apptest.Ask{}).Token
	watcher := apps.Token(world.Watcher, world.Org, apptest.Ask{}).Token
	elsewhere := apps.Token(world.Gate, world.OtherOrg, apptest.Ask{}).Token
	onlyShop := apps.Token(world.Gate, world.Org, apptest.Ask{Repositories: []string{"shop"}}).Token
	readOnly := apps.Token(world.Gate, world.Org, apptest.Ask{Permissions: map[string]string{"pull_requests": "read", "contents": "read"}}).Token
	const noGrant, comment, review = "Resource not accessible by integration", "/issues/%d/comments", "/pulls/%d/reviews"
	send := func(token, repo, path string, number int) reply {
		return f.send(http.MethodPost, "token:"+token, "/repos/"+repo+fmt.Sprintf(path, number), `{"body":"x","event":"COMMENT"}`)
	}

	for _, c := range []struct {
		name, token, repo, path string
		number                  int
		actor                   string // who wrote it, if it is accepted
		status                  int
		message                 string
	}{
		{"a comment", full, world.RepoShop, comment, 1, world.Gate, 0, ""},
		{"another App's", critic, world.RepoShop, comment, 1, world.Critic, 0, ""},
		{"narrowed to the repository", onlyShop, world.RepoShop, comment, 1, world.Gate, 0, ""},
		{"through the other installation", elsewhere, world.RepoPortal, comment, 1, world.Gate, 0, ""},
		{"with issues alone", "filer-token", world.RepoShop, comment, 1, "filer", 0, ""},
		{"a review", critic, world.RepoShop, review, 1, world.Critic, 0, ""},

		{"a reader", watcher, world.RepoShop, comment, 1, "", http.StatusForbidden, noGrant},
		{"narrowed to read", readOnly, world.RepoShop, comment, 1, "", http.StatusForbidden, noGrant},
		{"public, narrowed away", onlyShop, world.RepoAPI, comment, 1, "", http.StatusForbidden, noGrant},
		{"public, not selected", full, world.RepoSite, comment, 1, "", http.StatusForbidden, noGrant},
		{"private, not selected", full, world.RepoVault, comment, 1, "", http.StatusNotFound, "Not Found"},
		{"public, the wrong installation", elsewhere, world.RepoAPI, comment, 1, "", http.StatusForbidden, noGrant},
		{"private, the wrong installation", elsewhere, world.RepoShop, comment, 1, "", http.StatusNotFound, "Not Found"},
		{"a plain issue, with pull_requests", full, world.RepoShop, comment, 2, "", http.StatusForbidden, noGrant},
		{"a plain issue, with issues", "filer-token", world.RepoShop, comment, 2, "", http.StatusNotImplemented, "not implemented: a comment on a plain issue by an App's installation token"},
		{"a review by a reader", watcher, world.RepoShop, review, 1, "", http.StatusForbidden, noGrant},
		{"a review with issues", "filer-token", world.RepoShop, review, 1, "", http.StatusForbidden, noGrant},
		{"a review, public, not selected", full, world.RepoSite, review, 1, "", http.StatusForbidden, noGrant},
		{"a review, private, not selected", full, world.RepoVault, review, 1, "", http.StatusNotFound, "Not Found"},
	} {
		t.Run(c.name, func(t *testing.T) {
			write := func() reply { return send(c.token, c.repo, c.path, c.number) }
			if c.actor == "" {
				var r reply
				twintest.WantNothingAppended(t, f.tw, func() { r = write() })
				wantStatus(t, r, c.status, c.message)
				return
			}
			var r reply
			wantBotEvent(t, twintest.Appended(t, f.tw, func() { r = write() }), c.actor)
			wantWritten(t, f, r, c.path == comment, c.actor)
		})
	}
}

// wantWritten asserts an accepted write's answer: made by the App's bot, and
// the same body its owner then reads. Only a comment names the App.
func wantWritten(t *testing.T, f *fixture, r reply, comment bool, slug string) {
	t.Helper()
	if r.Status != http.StatusCreated && r.Status != http.StatusOK {
		t.Fatalf("an accepted write: %d %s", r.Status, r.Raw)
	}
	got := r.object(t)
	if user := sub(t, got, "user"); user["login"] != slug+"[bot]" || user["type"] != "Bot" {
		t.Errorf("written by %v, want %s[bot]", user, slug)
	}
	var path string
	if comment {
		if app := sub(t, got, "performed_via_github_app"); app["slug"] != slug {
			t.Errorf("performed via %v, want %s", app["slug"], slug)
		}
		path = strings.TrimPrefix(str(t, got, "url"), "http://twin.test")
	} else {
		if _, has := got["performed_via_github_app"]; has {
			t.Error("a review has performed_via_github_app")
		}
		path = strings.TrimPrefix(str(t, got, "pull_request_url"), "http://twin.test") + fmt.Sprintf("/reviews/%d", num(t, got, "id"))
	}
	reader := world.Owner
	if strings.Contains(path, world.RepoPortal) {
		reader = world.Frank
	}
	if read := f.get(reader, path); read.Status != http.StatusOK || !reflect.DeepEqual(read.object(t), got) {
		t.Errorf("GET %s: %d %s\nwas written as %s", path, read.Status, read.Raw, r.Raw)
	}
}

// wantBotEvent asserts a write appended one event, by an App's bot.
func wantBotEvent(t *testing.T, evs []eventlog.Event, slug string) {
	t.Helper()
	if len(evs) != 1 || evs[0].Actor != slug+"[bot]" {
		t.Errorf("appended %+v, want one event by %s[bot]", evs, slug)
	}
}

// notConversationWrites are the served writes under a pull request's comments
// and reviews that aren't conversation writes, and why.
func notConversationWrites() map[string]string {
	const pin = "a pin: out of scope for Apps"
	return map[string]string{opIssuesPinComment: pin, "issues/unpin-comment": pin}
}

// conversationOps are the served writes to issue comments, reviews and review
// comments, by their paths, less notConversationWrites and the reactions,
// which ask grants of their own (reactionOps, app_reaction_test.go).
func conversationOps() []operation {
	return opsUnder(false, "issues/comments", "issues/{issue_number}/comments", "pulls/comments", "pulls/{pull_number}/comments", "pulls/{pull_number}/reviews")
}

// reactionOps are the served reaction writes: on an issue or a pull request,
// an issue comment and a review comment.
func reactionOps() []operation {
	return opsUnder(true, "issues/{issue_number}/reactions", "issues/comments", "pulls/comments")
}

// opsUnder are the served writes under the paths of a repository, the
// reactions' or the others'.
func opsUnder(reactions bool, paths ...string) []operation {
	var out []operation
	for _, op := range operations {
		path, in := strings.CutPrefix(op.path, "/repos/{owner}/{repo}/")
		if !in || !op.generated || op.method == http.MethodGet || notConversationWrites()[op.id] != "" || strings.HasPrefix(op.id, "reactions/") != reactions {
			continue
		}
		for _, under := range paths {
			if path == under || strings.HasPrefix(path, under+"/") {
				out = append(out, op)
			}
		}
	}
	return out
}

// closedConversationOps are the conversationOps not yet open to Apps.
func closedConversationOps() []string {
	return slices.DeleteFunc(opIDs(conversationOps()), func(op string) bool { return optable.Must()[op].App == optable.AppAllowed })
}

func opIDs(ops []operation) []string {
	out := make([]string, len(ops))
	for i, op := range ops {
		out[i] = op.id
	}
	return out
}

// TestConversationWriteListsEveryRoute: a served write to a comment or a
// review, and a reaction, is a conversationWrite, whose reach installationGate
// checks, or is named in notConversationWrites; and conversationWrite has
// nothing else.
func TestConversationWriteListsEveryRoute(t *testing.T) {
	t.Parallel()
	listed := append(opIDs(conversationOps()), opIDs(reactionOps())...)
	var want, got []string
	for _, op := range operations {
		if slices.Contains(listed, op.id) {
			want = append(want, op.id)
		}
	}
	excepted := 0
	for _, op := range operations {
		if conversationWrite(op.id) {
			got = append(got, op.id)
		}
		if notConversationWrites()[op.id] != "" && op.generated {
			excepted++
		}
	}
	if len(want) == 0 || !slices.Equal(got, want) {
		t.Errorf("conversationWrite has %v\nthe routes are %v", got, want)
	}
	if excepted != len(notConversationWrites()) {
		t.Errorf("%d of %d exceptions are served", excepted, len(notConversationWrites()))
	}
}

// TestAppConversationReach: every comment, review and review comment write is
// refused on a public repository the App isn't installed on, or its token was
// narrowed away from, before anything is looked up. The token has every grant
// they need.
func TestAppConversationReach(t *testing.T) {
	f, apps := newAppWriters(t)
	f.openToApps(closedConversationOps()...)
	for repo, ask := range map[string]apptest.Ask{world.RepoSite: {}, world.RepoAPI: {Repositories: []string{"shop"}}} {
		token := apps.Token(world.Mender, world.Org, ask).Token
		path := strings.NewReplacer("{owner}/{repo}", repo, "{issue_number}", "1", "{pull_number}", "1", "{comment_id}", "1", "{review_id}", "1")
		for _, op := range conversationOps() {
			t.Run(repo+" "+op.id, func(t *testing.T) {
				var r reply
				twintest.WantNothingAppended(t, f.tw, func() { r = f.send(op.method, "token:"+token, path.Replace(op.path), gateBody(op)) })
				wantStatus(t, r, http.StatusForbidden, "Resource not accessible by integration")
			})
		}
	}
}

// TestAppConversationUnsupported: what the domain would allow by the role the
// installation's contents gives, whatever the token was narrowed to, is
// refused by name to every token (reviewwrite.AppWrite): a write to another
// actor's comment, and any to a locked conversation, mender's own included. A
// comment that isn't there is still a 404.
func TestAppConversationUnsupported(t *testing.T) {
	f, apps := newAppWriters(t)
	f.openToApps(closedConversationOps()...)
	comment := f.appended(`{"actor":"mender[bot]","type":"issue_comment_posted","payload":{"repo":"acme/shop","number":1,"body":"x"}}`)
	review := f.appended(`{"actor":"mender[bot]","type":"review_submitted","payload":{"repo":"acme/shop","number":1,"state":"changes_requested","body":"x","comments":[{"path":"price.go","line":5,"body":"x"}]}}`)
	daves := num(t, f.get(world.Owner, "/repos/acme/shop/issues/1/comments").list(t)[0], "id")
	danas := num(t, f.get(world.Owner, "/repos/acme/shop/pulls/1/comments").list(t)[0], "id")
	tokens := map[string]string{}
	for name, ask := range map[string]apptest.Ask{
		"whole":    {},
		"narrowed": {Permissions: map[string]string{"pull_requests": "write", "contents": "read"}},
	} {
		tokens[name] = "token:" + apps.Token(world.Mender, world.Org, ask).Token
	}
	path := func(op operation, issueComment, reviewComment int64) string {
		id := issueComment
		if strings.Contains(op.path, "/pulls/") {
			id = reviewComment
		}
		return strings.NewReplacer("{owner}/{repo}", world.RepoShop, "{issue_number}", "1", "{pull_number}", "1",
			"{comment_id}", strconv.FormatInt(id, 10), "{review_id}", strconv.FormatInt(review, 10)).Replace(op.path)
	}
	refused := func(t *testing.T, token string, op operation, path string, status int, message string) {
		t.Helper()
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(op.method, token, path, gateBody(op)) })
		wantStatus(t, r, status, message)
	}
	for name, token := range tokens {
		for _, op := range conversationOps() {
			switch op.id {
			case opIssuesUpdateComment, opIssuesDeleteComment, opPullsUpdateReviewComment, opPullsDeleteReviewComment:
				t.Run(name+" another's "+op.id, func(t *testing.T) {
					refused(t, token, op, path(op, int64(daves), int64(danas)), http.StatusNotImplemented, "not implemented: an App's installation token on another actor's comment")
					refused(t, token, op, path(op, 1, 1), http.StatusNotFound, "Not Found")
				})
			}
		}
	}
	f.append(`{"actor":"owen","type":"issue_locked","payload":{"repo":"acme/shop","number":1}}`)
	for name, token := range tokens {
		for _, op := range conversationOps() {
			t.Run(name+" locked "+op.id, func(t *testing.T) {
				refused(t, token, op, path(op, comment, ids.Child(review, 1)), http.StatusNotImplemented, "not implemented: an App's installation token on a locked conversation")
			})
		}
	}
}

// TestCommandAllRefusesUnrenderableApp: a write of several causes refuses an
// App that can't be served before it appends, as one of a single cause does.
// No conversation write uses it yet, so this asks it itself.
func TestCommandAllRefusesUnrenderableApp(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	s := &service{writer: f.tw.Writer()}
	x := &exchange{writeGated: true, appUnrenderable: true}
	post := cause{payload: prdomain.IssueCommentPosted{Repo: world.RepoAPI, Number: 1, Body: "x"}}
	twintest.WantNothingAppended(t, f.tw, func() {
		if _, err := s.commandAll(x, auth.Viewer(world.Owner), []cause{post, post}); !errors.Is(err, ErrProblem) {
			t.Fatalf("not refused: %v", err)
		}
	})
	if x.problem.status != http.StatusNotImplemented || !strings.Contains(x.problem.message, unrenderableApp) {
		t.Errorf("refused with %+v", x.problem)
	}
}

// TestAppConversationRevoked: a grant taken away stops the tokens already
// made, and what they wrote before replays without them.
func TestAppConversationRevoked(t *testing.T) {
	f, apps := newAppWriters(t)
	gate := apps.Token(world.Gate, world.Org, apptest.Ask{}).Token
	onlyAPI := apps.Token(world.Mender, world.Org, apptest.Ask{Repositories: []string{"api"}}).Token
	critic := apps.Token(world.Critic, world.Org, apptest.Ask{}).Token
	review := func(token, repo string) reply {
		return f.send(http.MethodPost, "token:"+token, "/repos/"+repo+"/pulls/1/reviews", `{"body":"x","event":"COMMENT"}`)
	}
	for _, token := range []string{gate, critic} {
		wantStatus(t, review(token, world.RepoShop), http.StatusOK, "")
	}
	changed := func(app, repos, pulls string) {
		f.append(fmt.Sprintf(`{"actor":"owen","type":"app_installation_changed","payload":{"app":%q,"org":"acme","repository_selection":"selected","repositories":[%s],"permissions":{"metadata":"read","contents":"read","pull_requests":%q}}}`, app, repos, pulls))
	}
	changed(world.Gate, `"shop"`, "read")
	changed(world.Mender, `"shop"`, "write") // no longer on acme/api, which its token names
	wantStatus(t, f.send(http.MethodDelete, "token:"+critic, "/installation/token", ""), http.StatusNoContent, "")

	for _, c := range []struct {
		name, token, repo string
		status            int
		message           string
	}{
		{"the permission reduced", gate, world.RepoShop, http.StatusForbidden, "Resource not accessible by integration"},
		{"the repository deselected", onlyAPI, world.RepoAPI, http.StatusForbidden, "Resource not accessible by integration"},
		{"the token revoked", critic, world.RepoShop, http.StatusUnauthorized, "Bad credentials"},
	} {
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = review(c.token, c.repo) })
		t.Run(c.name, func(t *testing.T) { wantStatus(t, r, c.status, c.message) })
	}

	var saved bytes.Buffer
	if err := f.tw.Save(&saved); err != nil {
		t.Fatal(err)
	}
	events := saved.String()
	if strings.Contains(eventLines(events, "review_submitted"), gate) {
		t.Error("a review's event holds its token")
	}
	clk, err := clock.NewManual(f.tw.ReadClock().Now)
	if err != nil {
		t.Fatal(err)
	}
	again, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: &saved})
	if err != nil {
		t.Fatalf("the replay: %v", err)
	}
	t.Cleanup(func() {
		if err := again.Close(); err != nil {
			t.Error(err)
		}
	})
	var resaved bytes.Buffer
	if err := again.Save(&resaved); err != nil {
		t.Fatal(err)
	}
	if resaved.String() != events {
		t.Error("the replay's events differ")
	}
}

// eventLines are the saved events of a type.
func eventLines(saved, typ string) string {
	var out strings.Builder
	for line := range strings.Lines(saved) {
		if strings.Contains(line, `"type":"`+typ+`"`) {
			out.WriteString(line)
		}
	}
	return out.String()
}
