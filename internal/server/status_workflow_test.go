package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerGatesOnCommitStatus is an ordinary client workflow over the
// real HTTP server (not a fidelity recording): a CI system, any CI, reports
// on a commit through the commit statuses API (octokit's
// repos.createCommitStatus), and a merge gate reads what it reported, as
// branch protection bots and deploy tools do: the combined state over REST
// (repos.getCombinedStatusForRef), the newest-first history
// (repos.listCommitStatusesForRef), and Commit.status over GraphQL, which
// agree. CI posts pending on two contexts, then success on one and failure
// on the other; the gate holds; CI reruns the failed context, and the gate
// opens.
//
// Source: "Commit statuses",
// https://docs.github.com/en/rest/commits/statuses (believed: no capture
// posts a status yet, card 147).
func TestConsumerGatesOnCommitStatus(t *testing.T) {
	t.Parallel()
	g := statusGate{newLifecycleClient(t)}
	ci := g.lifecycleClient
	ci.token = world.Token(world.Bob)

	branch := g.object(g.do(http.MethodGet, "/repos/acme/api/branches/main", ""), http.StatusOK)
	commit, _ := branch["commit"].(map[string]any)
	sha := fmt.Sprint(commit["sha"])
	post := func(state, context string) {
		t.Helper()
		body := fmt.Sprintf(`{"state":%q,"context":%q,"target_url":"https://ci.example.test/%s"}`, state, context, context)
		g.object(ci.do(http.MethodPost, "/repos/acme/api/statuses/"+sha, body), http.StatusCreated)
	}

	if got := g.read(); got.state != "PENDING" || got.contexts != "" {
		t.Errorf("before CI: %+v", got)
	}
	post("pending", "ci/build")
	post("pending", "ci/test")
	if got := g.read(); got != (gateView{"PENDING", "ci/test=pending ci/build=pending"}) {
		t.Errorf("running: %+v", got)
	}
	post("success", "ci/build")
	post("failure", "ci/test")
	if got := g.read(); got != (gateView{"FAILURE", "ci/test=failure ci/build=success"}) {
		t.Errorf("one failed: %+v; the gate must hold", got)
	}
	if got, want := g.history(sha), "ci/test=failure ci/build=success ci/test=pending ci/build=pending"; got != want {
		t.Errorf("history %q, want %q", got, want)
	}
	post("success", "ci/test")
	if got := g.read(); got != (gateView{"SUCCESS", "ci/test=success ci/build=success"}) {
		t.Errorf("rerun passed: %+v; the gate should open", got)
	}
}

// statusGate is a merge gate reading acme/api's main.
type statusGate struct{ lifecycleClient }

// gateView is what a gate reads: the combined state, upper case, and the
// latest status of each context, "context=state", in order.
type gateView struct{ state, contexts string }

// read is the gate's view over REST's combined status, checked against
// GraphQL's Commit.status, which is null with no status: pending with none,
// as REST says it.
func (g statusGate) read() gateView {
	g.t.Helper()
	combined := g.object(g.do(http.MethodGet, "/repos/acme/api/commits/main/status", ""), http.StatusOK)
	statuses, _ := combined["statuses"].([]any)
	rest := make([]string, 0, len(statuses))
	for _, s := range statuses {
		s, _ := s.(map[string]any)
		rest = append(rest, fmt.Sprintf("%v=%v", s["context"], s["state"]))
	}
	got := gateView{state: strings.ToUpper(fmt.Sprint(combined["state"])), contexts: strings.Join(rest, " ")}
	var data struct {
		Repository struct {
			Object struct {
				Status *struct {
					State    string
					Contexts []struct{ Context, State string }
				}
			}
		}
	}
	g.graphql(`{ repository(owner: "acme", name: "api") { object(expression: "main") { ... on Commit { status { state contexts { context state } } } } } }`, &data)
	gql := gateView{state: "PENDING"}
	if st := data.Repository.Object.Status; st != nil {
		cs := make([]string, 0, len(st.Contexts))
		for _, c := range st.Contexts {
			cs = append(cs, c.Context+"="+strings.ToLower(c.State))
		}
		gql = gateView{state: st.State, contexts: strings.Join(cs, " ")}
	}
	if gql != got {
		g.t.Errorf("GraphQL reads %+v where REST reads %+v", gql, got)
	}
	return got
}

// history is every status of the commit, newest first, each by Bob.
func (g statusGate) history(sha string) string {
	g.t.Helper()
	all := g.list(g.do(http.MethodGet, "/repos/acme/api/commits/"+sha+"/statuses", ""))
	seen := make([]string, 0, len(all))
	for _, s := range all {
		seen = append(seen, fmt.Sprintf("%v=%v", s["context"], s["state"]))
		if c, _ := s["creator"].(map[string]any); c["login"] != world.Bob {
			g.t.Errorf("status by %v, want %s", s["creator"], world.Bob)
		}
	}
	return strings.Join(seen, " ")
}
