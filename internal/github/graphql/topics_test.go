package graphql

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestRepositoryTopics (card 074): a repository's topics in the order given,
// paged by position, each a node that resolves, and Query.topic by name.
func TestRepositoryTopics(t *testing.T) {
	f := newBase(t)
	f.append(eventlog.By("mia", orgdomain.RepoTopicsReplaced{Repo: "acme/api", Names: []string{"api", "go"}}),
		eventlog.By("owen", orgdomain.RepoTopicsReplaced{Repo: "acme/ops", Names: []string{"operations"}}))
	r := f.ask("erin", `{ repository(owner: "acme", name: "api") { viewerCanUpdateTopics repositoryTopics(first: 1) { totalCount pageInfo { hasNextPage endCursor } nodes { id url resourcePath topic { id name } } } } }`)
	conn := obj(obj(obj(r.Data)["repository"])["repositoryTopics"])
	nodes, _ := conn["nodes"].([]any)
	if len(r.Errors) > 0 || len(nodes) != 1 || conn["totalCount"] != 2.0 || obj(conn["pageInfo"])["hasNextPage"] != true {
		t.Fatalf("first page: %s", r.Raw)
	}
	first := obj(nodes[0])
	if str(obj(first["topic"])["name"]) != "api" || str(first["url"]) != "https://github.com/topics/api" || str(first["resourcePath"]) != "/topics/api" {
		t.Errorf("the first topic: %v", first)
	}
	if obj(obj(r.Data)["repository"])["viewerCanUpdateTopics"] != false {
		t.Errorf("erin, who only reads acme/api, may update its topics: %s", r.Raw)
	}
	after := str(obj(conn["pageInfo"])["endCursor"])
	r = f.ask("erin", fmt.Sprintf(`{ repository(owner: "acme", name: "api") { repositoryTopics(first: 5, after: %q) { nodes { topic { name } } } } }`, after))
	r.want(t, `{"repository":{"repositoryTopics":{"nodes":[{"topic":{"name":"go"}}]}}}`)

	// The topic and the repository topic are nodes.
	topicID, repoTopicID := str(obj(first["topic"])["id"]), str(first["id"])
	r = f.ask("erin", fmt.Sprintf(`{ a: node(id: %q) { ... on Topic { name } } b: node(id: %q) { ... on RepositoryTopic { topic { name } } } }`, topicID, repoTopicID))
	r.want(t, `{"a":{"name":"api"},"b":{"topic":{"name":"api"}}}`)
	// A repository topic of a repository the viewer can't see isn't found.
	r = f.ask("mia", `{ repository(owner: "acme", name: "ops") { repositoryTopics(first: 1) { nodes { id } } } }`)
	opsNodes, _ := obj(obj(obj(r.Data)["repository"])["repositoryTopics"])["nodes"].([]any)
	if len(opsNodes) != 1 {
		t.Fatalf("acme/ops's topics as mia: %s", r.Raw)
	}
	opsTopic := str(obj(opsNodes[0])["id"])
	r = f.ask("erin", fmt.Sprintf(`{ node(id: %q) { id } }`, opsTopic))
	if len(r.Errors) != 1 || str(r.Errors[0]["type"]) != typeNotFound {
		t.Errorf("erin finds a topic of acme/ops: %s", r.Raw)
	}

	// A name that isn't a topic name is null; a valid one no repository has
	// is a Topic on GitHub, which nothing has and nobody starred, and which
	// the twin can't give an ID.
	f.ask("erin", `{ a: topic(name: "Go") { name } b: topic(name: "go") { name } }`).want(t, `{"a":null,"b":{"name":"go"}}`)
	f.ask("erin", `{ topic(name: "never") { name stargazerCount viewerHasStarred relatedTopics { name }
		repositories(first: 5) { totalCount nodes { name } } stargazers(first: 5) { totalCount } } }`).
		want(t, `{"topic":{"name":"never","stargazerCount":0,"viewerHasStarred":false,"relatedTopics":[],`+
			`"repositories":{"totalCount":0,"nodes":[]},"stargazers":{"totalCount":0}}}`)
	f.ask("erin", `{ topic(name: "never") { id } }`).wantError(t, typeNotImplemented, `["topic","id"]`,
		"not implemented: Topic.id of a topic no repository has been given (GitHub's topic IDs come from its own table)")
	r = f.ask("mia", `{ repository(owner: "acme", name: "api") { viewerCanUpdateTopics } }`)
	r.want(t, `{"repository":{"viewerCanUpdateTopics":true}}`)
}

// TestUpdateTopics: updateTopics appends one RepoTopicsReplaced, as REST's
// PUT does, and answers with the repository read back; names that aren't
// topics leave the topics as they were and come back in invalidTopicNames.
func TestUpdateTopics(t *testing.T) {
	f := newBase(t)
	api := str(obj(obj(f.ask("mia", `{ repository(owner: "acme", name: "api") { id } }`).Data)["repository"])["id"])
	const fields = `clientMutationId invalidTopicNames repository { repositoryTopics(first: 5) { nodes { topic { name } } } }`
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask("mia", fmt.Sprintf(`mutation { updateTopics(input: {repositoryId: %q, topicNames: ["CLI", "go"], clientMutationId: "m1"}) { %s } }`, api, fields))
	}, twintest.Want{Actor: "mia", Payload: orgdomain.RepoTopicsReplaced{Repo: "acme/api", Names: []string{"cli", "go"}}})
	r.want(t, `{"updateTopics":{"clientMutationId":"m1","invalidTopicNames":null,"repository":{"repositoryTopics":{"nodes":[{"topic":{"name":"cli"}},{"topic":{"name":"go"}}]}}}}`)

	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask("mia", fmt.Sprintf(`mutation { updateTopics(input: {repositoryId: %q, topicNames: ["ok", "Bad Topic"]}) { %s } }`, api, fields))
	})
	r.wantData(t, `{"updateTopics":{"clientMutationId":null,"invalidTopicNames":["Bad Topic"],"repository":{"repositoryTopics":{"nodes":[{"topic":{"name":"cli"}},{"topic":{"name":"go"}}]}}}}`)
	r.wantError(t, "VALIDATION", `["updateTopics"]`, msgInvalidTopic)
}

// TestUpdateTopicsRefusals: each is an error at the mutation's path, with a
// null payload, and appends nothing.
func TestUpdateTopicsRefusals(t *testing.T) {
	f := newBase(t)
	id := func(repo string) string {
		owner, name, _ := strings.Cut(repo, "/")
		return str(obj(obj(f.ask(world.Owner, fmt.Sprintf(`{ repository(owner: %q, name: %q) { id } }`, owner, name)).Data)["repository"])["id"])
	}
	api, ops, billing := id("acme/api"), id("acme/ops"), id("acme/billing")
	f.append(eventlog.By("owen", orgdomain.RepoArchived{Repo: "acme/billing"}))
	quoted := make([]string, orgdomain.MaxTopics+1)
	for i := range quoted {
		quoted[i] = fmt.Sprintf(`"t%d"`, i)
	}
	many := "[" + strings.Join(quoted, ", ") + "]"
	cases := []struct {
		name, login, repo, names, typ, message string
	}{
		{"a writer", "alice", api, `["x"]`, typeForbidden, "alice does not have the correct permissions to execute `UpdateTopics`"},
		{"one the viewer can't see", "erin", ops, `["x"]`, typeNotFound, "Could not resolve to a node with the global id of '" + ops + "'."},
		{"an archived repository", world.Owner, billing, `["x"]`, typeForbidden, msgArchived},
		{"too many topics", world.Owner, api, many, typeUnprocessable, "A repository cannot have more than 20 topics."},
		{"the App's bot", world.AppBot, api, `["x"]`, typeForbidden, "Resource not accessible by integration"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var r reply
			twintest.WantNothingAppended(t, f.tw, func() {
				r = f.ask(c.login, fmt.Sprintf(`mutation { updateTopics(input: {repositoryId: %q, topicNames: %s}) { repository { id } } }`, c.repo, c.names))
			})
			r.wantError(t, c.typ, `["updateTopics"]`, c.message)
			r.wantData(t, `{"updateTopics":null}`)
		})
	}
}
