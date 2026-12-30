package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The ways to update a pull request (pr_update_answers_test.go) and an issue
// (issue_update_answers_test.go), side by side: every reason an update is
// refused, in the order they are checked, and every choice of the events it
// makes, each with each way's whole answer. Which answers are captured and
// which believed: docs/domain-issues.md#writes, docs/rest-pull-requests.md and
// docs/graphql-pull-requests.md.

// updateWay is one way to make an update: a write sent to a twin, and its answer.
type updateWay struct {
	name string
	send func(c lifecycleClient, number int, ask string) string
}

// An updateAsk is what a rung sends one way and what comes of it: the answer,
// then a line for each event appended, with the seconds from the first the clock
// was at, its type and what it says besides whose it is.
type updateAsk struct{ ask, want string }

// notSent is an ask a rung leaves out: a way that can't say it, or that has
// nothing of its own to answer.
var notSent = updateAsk{} //nolint:gochecknoglobals // a constant

// updateRung is one write as somebody, after what is mended. asks has a member
// for each way, in order.
type updateRung struct {
	name   string
	mend   []eventlog.Draft // writes
	as     string
	number int
	asks   []updateAsk
}

// climb sends every rung each way to a twin of its own, which has the seed and
// all that has been mended so far: so what one way appends is never what the next
// starts from. One write is one request: whatever it appends, a step clock steps once,
// and not at all for nothing.
func climb(t *testing.T, seed []eventlog.Draft, ways []updateWay, rungs []updateRung) {
	t.Helper()
	for _, r := range rungs {
		if r.mend != nil {
			seed = slices.Concat(seed, r.mend)
		}
		told := seed
		if len(r.asks) != len(ways) {
			t.Fatalf("%s: %d asks for %d ways", r.name, len(r.asks), len(ways))
		}
		for i, way := range ways {
			ask := r.asks[i]
			if ask == notSent {
				continue
			}
			t.Run(r.name+"/"+way.name, func(t *testing.T) {
				t.Parallel()
				c, tw := newLifecycleTwin(t)
				c.tell(told...)
				before := tw.Status()
				as := c
				as.token = tokenOf(r.as)
				var got strings.Builder
				got.WriteString(way.send(as, r.number, ask.ask))
				for _, ev := range tw.EventsAfter(before.Seq) {
					said, err := json.Marshal(ev.Payload)
					if err != nil {
						t.Fatal(err)
					}
					if ev.Actor != r.as {
						t.Errorf("an event by %s, want %s", ev.Actor, r.as)
					}
					fmt.Fprintf(&got, "\n+%d %s %s", int(ev.At.Sub(before.Clock.Now)/time.Second), ev.Type(), whoseItIs.ReplaceAllString(string(said), "{"))
				}
				wantOneStep(t, before, tw.Status())
				if got.String() != ask.want {
					t.Errorf("sent %s\n got %s\nwant %s", ask.ask, got.String(), ask.want)
				}
			})
		}
	}
}

// tokenOf is the base world's token of whoever makes a rung's write: a user, or its
// first App's bot.
func tokenOf(login string) string {
	if login == world.AppBot {
		return world.AppToken
	}
	return world.Token(login)
}

// wantOneStep checks that a step clock of a second stepped once if the write between the
// two appended anything, and not at all if it didn't.
func wantOneStep(t *testing.T, before, after twin.Status) {
	t.Helper()
	want := time.Duration(0)
	if after.Seq > before.Seq {
		want = time.Second
	}
	if moved := after.Clock.Now.Sub(before.Clock.Now); moved != want {
		t.Errorf("the clock moved %s, want %s", moved, want)
	}
}

// whoseItIs is how every payload here starts.
var whoseItIs = regexp.MustCompile(`^\{"repo":"acme/api",("number":\d+,?)?`)

// patched is a way to update that PATCHes acme/api's path: "ok", or the status, the
// message and the errors.
func patched(name, path string) updateWay {
	return updateWay{name: name, send: func(c lifecycleClient, number int, body string) string {
		return c.restWrite(http.MethodPatch, fmt.Sprintf("/repos/acme/api/%s/%d", path, number), body)
	}}
}

// restWrite is a REST write's answer: "ok" for a 200, or the status, the message and the
// errors.
func (c lifecycleClient) restWrite(method, path, body string) string {
	r := c.do(method, path, body)
	if r.status == http.StatusOK {
		return "ok"
	}
	var got struct {
		Message string          `json:"message"`
		Errors  json.RawMessage `json:"errors"`
	}
	if err := json.Unmarshal([]byte(r.body), &got); err != nil {
		c.t.Fatal(err)
	}
	return strings.TrimSpace(fmt.Sprintf("%d %s %s", r.status, got.Message, string(got.Errors)))
}

// mutated is a way to update with a mutation, whose input names the issue or pull
// request subject: "ok", or its one error's type and message, and "beside a payload"
// when it isn't null. ask is the rest of the input, where <label bug>, <user bob>,
// <milestone v1.1> and <type Bug> stand for node IDs. An ask that starts with a
// mutation's name and a colon is for that mutation.
func mutated(mutation, subject string) updateWay {
	return updateWay{name: mutation, send: func(c lifecycleClient, number int, ask string) string {
		ids := nodeIDs(c, number)
		field, arg := mutation, subject
		if named, rest, ok := strings.Cut(ask, "! "); ok {
			field, ask = named, rest
		}
		input := arg + `: ` + `"` + ids["subject"] + `", ` + ask
		input = nodeOf.ReplaceAllStringFunc(input, func(name string) string {
			id, ok := ids[strings.Trim(name, "<>")]
			if !ok {
				c.t.Fatalf("no node %s in %v", name, ids)
			}
			return `"` + id + `"`
		})
		return strings.ReplaceAll(c.mutate(field, input), ids["subject"], "SUBJECT")
	}}
}

// mutate is a mutation's answer: "ok", or its one error's type and message, and "beside a
// payload" when it isn't null.
func (c lifecycleClient) mutate(field, input string) string {
	query, err := json.Marshal(map[string]string{"query": `mutation { ` + field + `(input: {` + input + `}) { clientMutationId } }`})
	if err != nil {
		c.t.Fatal(err)
	}
	r := c.do(http.MethodPost, "/graphql", string(query))
	var got struct {
		Data   map[string]json.RawMessage `json:"data"`
		Errors []struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal([]byte(r.body), &got); err != nil {
		c.t.Fatal(err)
	}
	beside := ""
	if p := string(got.Data[field]); p != "" && p != "null" {
		beside = " beside a payload"
	}
	switch {
	case r.status == http.StatusOK && len(got.Errors) == 0:
		return "ok"
	case r.status != http.StatusOK || len(got.Errors) != 1:
		return fmt.Sprintf("%d %s", r.status, r.body)
	}
	return got.Errors[0].Type + " " + got.Errors[0].Message + beside
}

// nodeOf is a node ID's place in a mutated ask.
var nodeOf = regexp.MustCompile(`<[a-z]+ [^>]+>`)

// nodeIDs are the node IDs a mutated ask can name, and the subject's.
func nodeIDs(c lifecycleClient, number int) map[string]string {
	type named struct{ ID, Name, Title, Login string }
	var got struct {
		Repository struct {
			IssueOrPullRequest struct{ ID string }
			Labels, Milestones struct{ Nodes []named }
			AssignableUsers    struct{ Nodes []named }
		}
		Organization struct {
			IssueTypes struct{ Nodes []named }
		}
		Erin named
	}
	c.token = world.Token(world.Owner)
	c.graphql(fmt.Sprintf(`{
		repository(owner: "acme", name: "api") {
			issueOrPullRequest(number: %d) { ... on Issue { id } ... on PullRequest { id } }
			labels(first: 100) { nodes { id name } }
			milestones(first: 100) { nodes { id title } }
			assignableUsers(first: 100) { nodes { id login } }
		}
		organization(login: "acme") { issueTypes(first: 25) { nodes { id name } } }
		erin: user(login: "erin") { id login }
	}`, number), &got)
	out := map[string]string{"subject": got.Repository.IssueOrPullRequest.ID, "user erin": got.Erin.ID}
	for kind, nodes := range map[string][]named{
		"label": got.Repository.Labels.Nodes, "milestone": got.Repository.Milestones.Nodes,
		"user": got.Repository.AssignableUsers.Nodes, "type": got.Organization.IssueTypes.Nodes,
	} {
		for _, n := range nodes {
			out[kind+" "+n.Name+n.Title+n.Login] = n.ID
		}
	}
	return out
}
