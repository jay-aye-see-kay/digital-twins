package server

import (
	"fmt"
	"net/http"
	"testing"
)

// TestAFaultLeavesNothing: a request whose second write fails, over REST, GraphQL and /__control,
// is the twin's own 500, and leaves nothing: not the first write, nor what it spent, drew, or
// moved the clock by.
func TestAFaultLeavesNothing(t *testing.T) { //nolint:tparallel // one twin
	t.Parallel()
	s := newTeller(t)
	s.initech()
	label := func(name string) string {
		return fmt.Sprintf(`%s: createLabel(input: {repositoryId: \"%s\", name: \"%s\", color: \"ededed\"}) { label { name } }`,
			name, s.ask(http.MethodGet, "/repos/initech/web", "ada-token", "")["node_id"], name)
	}
	for name, r := range map[string]struct{ method, path, token, body string }{
		"REST":       {http.MethodPost, "/repos/initech/web/milestones", "ada-token", `{"title":"m1","state":"closed"}`},
		"GraphQL":    {http.MethodPost, "/graphql", "ada-token", `{"query":"mutation { ` + label("one") + ` ` + label("two") + ` }"}`},
		"/__control": {http.MethodPut, "/__control/orgs/umbrella", "", `{"owner":"ada","plan":{"name":"team","space":1,"private_repos":1,"seats":1}}`},
	} {
		t.Run(name, func(t *testing.T) {
			s.twin.LeavesNothing(t, 2, func() (int, string) {
				got := s.do(r.method, r.path, r.token, r.body)
				if mark := got.header.Get("X-Twin-Fault"); mark != "" {
					t.Errorf("its mark is sent: %s", mark)
				}
				return got.status, got.body
			})
		})
	}
}
