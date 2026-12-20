package rest

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Review comments on a commit other than the head (card 134b; believed from
// pulls/create-review-comment's description of commit_id, "the SHA of the
// commit needing a comment. Not using the latest commit SHA may render
// your comment outdated if a subsequent commit modifies the line you
// specify as the position"; no capture sends one). acme/api#11 has one
// commit, whose routes.go diff is one hunk adding the /metrics line as new
// line 8 (position 4), with /healthz at line 9 (position 5). Alice then
// pushes a second commit that changes the /metrics line and adds a /debug
// line under it, so the old head is an earlier commit of the pull request:
// /healthz is line 10 at the head.

// pushOver11 pushes the second commit and answers the first, the old head.
func pushOver11(t *testing.T, f *fixture) string {
	t.Helper()
	first := head11(t, f)
	got := f.get(world.Alice, "/repos/acme/api/contents/routes.go?ref=rework-routes").object(t)
	raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(str(t, got, "content"), "\n", ""))
	if err != nil {
		t.Fatal(err)
	}
	const metrics = "\tmux.Handle(\"/metrics\", Metrics())\n"
	if !strings.Contains(string(raw), metrics+"\tmux.HandleFunc(\"/healthz\", Health)\n") {
		t.Fatalf("routes.go at #11's head: %q", raw)
	}
	content, err := json.Marshal(strings.Replace(string(raw), metrics, "\tmux.Handle(\"/metrics\", Metrics(prometheus.DefaultRegisterer))\n\tmux.Handle(\"/debug\", Debug())\n", 1))
	if err != nil {
		t.Fatal(err)
	}
	f.append(`{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"rework-routes","commits":[{"message":"Register metrics, serve /debug","files":[{"path":"routes.go","content":` + string(content) + `}]}]}}`)
	if head11(t, f) == first {
		t.Fatal("the push didn't move #11's head")
	}
	return first
}

// TestPullRequestReviewCommentOnEarlierCommit: a comment whose commit_id is
// an earlier commit of the pull request is placed on that commit's diff
// (its line checked there, a position placed there), and the event names
// the commit. A line the later commit didn't change follows the code to
// the head: commit_id the head, original_commit_id the commit sent, line
// and position the head's, original_line and original_position the
// commit's. A line it changed is outdated: line null, position 1, both
// commit IDs the commit sent.
func TestPullRequestReviewCommentOnEarlierCommit(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	first := pushOver11(t, f)
	head := head11(t, f)
	for _, c := range []struct {
		name, body                  string
		event                       prdomain.InlineComment
		line, position, original    string
		origLine, commitID, hunkEnd string
	}{
		{
			name: "a line that follows", body: `"line":9`,
			event: prdomain.InlineComment{Path: "routes.go", Line: 9, Body: "Here"},
			line:  "10", position: "6", original: "5", origLine: "9", commitID: head,
			hunkEnd: " \tmux.HandleFunc(\"/healthz\", Health)",
		},
		{
			name: "a position", body: `"position":5`,
			event: prdomain.InlineComment{Path: "routes.go", Line: 9, Side: prdomain.Right, Body: "Here"},
			line:  "10", position: "6", original: "5", origLine: "9", commitID: head,
			hunkEnd: " \tmux.HandleFunc(\"/healthz\", Health)",
		},
		{
			name: "a line since changed", body: `"line":8`,
			event: prdomain.InlineComment{Path: "routes.go", Line: 8, Body: "Here"},
			line:  "<nil>", position: "1", original: "4", origLine: "8", commitID: first,
			hunkEnd: "+\tmux.Handle(\"/metrics\", Metrics())",
		},
	} {
		var r reply
		twintest.WantAppended(t, f.tw, func() {
			r = f.send(http.MethodPost, world.Bob, comments11, `{"commit_id":"`+strings.ToUpper(first)+`","path":"routes.go",`+c.body+`,"body":"Here"}`)
		}, twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewSubmitted{
			Repo: "acme/api", Number: 11, State: prdomain.Commented, Commit: first,
			Comments: []prdomain.InlineComment{c.event},
		}})
		wantStatus(t, r, http.StatusCreated, "")
		got := r.object(t)
		line := "<nil>"
		if got["line"] != nil {
			line = jsonNumber(got["line"])
		}
		if line != c.line || jsonNumber(got["position"]) != c.position || jsonNumber(got["original_position"]) != c.original ||
			jsonNumber(got["original_line"]) != c.origLine || got["commit_id"] != c.commitID || got["original_commit_id"] != first {
			t.Errorf("%s: %s", c.name, r.Raw)
		}
		if hunk := str(t, got, "diff_hunk"); !strings.HasPrefix(hunk, "@@ -5,6 +5,7 @@") || !strings.HasSuffix(hunk, "\n"+c.hunkEnd) {
			t.Errorf("%s: diff_hunk %q", c.name, hunk)
		}
		review := f.get(world.Bob, "/repos/acme/api/pulls/11/reviews/"+jsonNumber(got["pull_request_review_id"])).object(t)
		if review["commit_id"] != first {
			t.Errorf("%s: the review's commit_id %v, want %s", c.name, review["commit_id"], first)
		}
	}
}

// TestPullRequestReviewOnEarlierCommit: a review's commit_id names the
// commit its comments are on and is the review's own commit_id, pending or
// submitted.
func TestPullRequestReviewOnEarlierCommit(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	first := pushOver11(t, f)
	for _, event := range []string{`"event":"COMMENT",`, ``} {
		var r reply
		var want eventlog.Payload = prdomain.ReviewSubmitted{
			Repo: "acme/api", Number: 11, State: prdomain.Commented, Commit: first,
			Comments: []prdomain.InlineComment{{Path: "routes.go", Line: 9, Side: prdomain.Right, Body: "There"}},
		}
		if event == "" {
			want = prdomain.ReviewStarted{Repo: "acme/api", Number: 11, Commit: first,
				Comments: []prdomain.InlineComment{{Path: "routes.go", Line: 9, Side: prdomain.Right, Body: "There"}}}
		}
		twintest.WantAppended(t, f.tw, func() {
			r = f.send(http.MethodPost, world.Dana, "/repos/acme/api/pulls/11/reviews", `{`+event+`"commit_id":"`+first+`","comments":[{"path":"routes.go","position":5,"body":"There"}]}`)
		}, twintest.Want{Actor: world.Dana, Payload: want})
		wantStatus(t, r, http.StatusOK, "")
		got := r.object(t)
		if got["commit_id"] != first {
			t.Errorf("%s the review: %s", event, r.Raw)
		}
		comments := f.get(world.Dana, "/repos/acme/api/pulls/11/reviews/"+jsonNumber(got["id"])+"/comments").json(t)
		list, _ := comments.([]any)
		if len(list) != 1 {
			t.Fatalf("%s the review's comments: %v", event, comments)
		}
		if cm, _ := list[0].(map[string]any); cm["original_commit_id"] != first || jsonNumber(cm["original_position"]) != "5" || jsonNumber(cm["position"]) != "6" {
			t.Errorf("%s the review's comment: %v", event, cm)
		}
		if event == "" {
			wantStatus(t, f.send(http.MethodDelete, world.Dana, "/repos/acme/api/pulls/11/reviews/"+jsonNumber(got["id"]), ""), http.StatusOK, "")
		}
	}
}

// TestPullRequestReviewCommentOnOtherCommitRefused: a commit_id that isn't
// one of the pull request's commits (the base's tip, an unknown SHA) is
// still not implemented (GitHub's answer, believed a 422 "commit_id is
// not part of the pull request", isn't captured), as is a line that isn't
// in the earlier commit's diff, and nothing is appended.
func TestPullRequestReviewCommentOnOtherCommitRefused(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	first := pushOver11(t, f)
	base, _ := f.get(world.Alice, "/repos/acme/api/pulls/11").object(t)["base"].(map[string]any)
	for _, body := range []string{
		`{"commit_id":"` + str(t, base, "sha") + `","path":"routes.go","line":9,"body":"x"}`,
		`{"commit_id":"0123456789abcdef0123456789abcdef01234567","path":"routes.go","line":9,"body":"x"}`,
		`{"commit_id":"` + first + `","path":"routes.go","line":40,"body":"x"}`,
		`{"commit_id":"` + first + `","path":"routes.go","position":40,"body":"x"}`,
	} {
		f.refused(t, http.MethodPost, world.Bob, comments11, body, http.StatusNotImplemented)
	}
	f.refused(t, http.MethodPost, world.Bob, "/repos/acme/api/pulls/11/reviews", `{"event":"COMMENT","commit_id":"`+str(t, base, "sha")+`","body":"x"}`, http.StatusNotImplemented)
}
