package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerHearsOfCommitComments is a consumer that watches what is said
// about commits: bob comments on the tip of acme/ledger's main over REST, the
// reviewer App, which has Contents, is sent commit_comment created with the
// comment as REST reads it, and the comment is then in both of REST's lists,
// in GraphQL's two connections and in the repository's feed. An edit and a
// deletion send nothing: GitHub's event has the one action. Offline and
// believed, not a recording (docs/domain-git.md#commit-comments):
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#commit_comment
// https://docs.github.com/en/rest/commits/comments
func TestConsumerHearsOfCommitComments(t *testing.T) {
	t.Parallel()
	app := newHookApp(t)
	h := newPullHooks(t, app.srv.URL)
	deliver(t, h.f, "")
	app.received()
	sha, _ := h.rest(world.Bob, http.MethodGet, ledgerAPI+"/commits/main", "")["sha"].(string)

	seq := h.f.twin.Status().Seq
	made := h.rest(world.Bob, http.MethodPost, ledgerAPI+"/commits/"+sha+"/comments", `{"body":"Why sum in cents?"}`)
	owed := slices.DeleteFunc(owedAfter(t, h.f, seq), func(d deliveryJSON) bool { return d.Event != "commit_comment" })
	if len(owed) != 1 || owed[0].Action != "created" || owed[0].App != world.Reviewer {
		t.Fatalf("owed %+v", owed)
	}
	if out := deliver(t, h.f, ""); !out.Settled || !slices.Equal(app.received(), []string{"commit_comment created"}) {
		t.Errorf("delivered %q", names(out.Delivered))
	}
	body := decodeBody(t, owed[0])
	if body["action"] != "created" || asObject(body["sender"])["login"] != world.Bob || asObject(body["repository"])["full_name"] != world.RepoLedger {
		t.Errorf("the payload: %s", owed[0].Body)
	}
	// The App reads what it was told of, the same, and in the lists.
	one := fmt.Sprintf("%s/comments/%v", ledgerAPI, made["id"])
	read := h.f.do(http.MethodGet, one, h.token, "")
	var got map[string]any
	if err := json.Unmarshal([]byte(read.body), &got); err != nil || read.status != http.StatusOK || !reflect.DeepEqual(got, asObject(body["comment"])) || got["body"] != "Why sum in cents?" {
		t.Errorf("GET %s: %d %s\nthe payload's: %v", one, read.status, read.body, body["comment"])
	}
	data := h.queryAs(h.token, `{ repository(owner: "acme", name: "ledger") { commitComments(first: 5) { nodes { body author { login } commit { oid } } }
		object(expression: "main") { ... on Commit { comments(first: 5) { totalCount } } } } }`)
	repo := asObject(data["repository"])
	want := fmt.Sprintf(`{"nodes":[{"author":{"login":"bob"},"body":"Why sum in cents?","commit":{"oid":%q}}]}`, sha)
	raw, err := json.Marshal(repo["commitComments"])
	if err != nil || string(raw) != want || asObject(asObject(repo["object"])["comments"])["totalCount"] != float64(1) {
		t.Errorf("GraphQL: %v, want %s", repo, want)
	}
	var feed []map[string]any
	readerDecode(t, h.f.do(http.MethodGet, ledgerAPI+"/events?per_page=1", world.Token(world.Bob), ""), http.StatusOK, &feed)
	if len(feed) != 1 || feed[0]["type"] != "CommitCommentEvent" || asObject(asObject(feed[0]["payload"])["comment"])["body"] != "Why sum in cents?" {
		t.Errorf("the feed: %v", feed)
	}
	// An edit and a deletion are told to nobody.
	seq = h.f.twin.Status().Seq
	h.rest(world.Bob, http.MethodPatch, one, `{"body":"Why sum in cents, and not in dollars?"}`)
	if r := h.f.do(http.MethodDelete, one, world.Token(world.Bob), ""); r.status != http.StatusNoContent {
		t.Fatalf("DELETE %s: %d %s", one, r.status, r.body)
	}
	if after := owedAfter(t, h.f, seq); len(after) != 0 {
		t.Errorf("an edit and a deletion owe %+v", after)
	}
	checkWebhookReplayStates(t, h.f)
}
