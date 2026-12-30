package graphql

import (
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
)

// Repository.labels (card 033): GitHub's ten default labels on every new
// repository, then the repository's own, by creation unless orderBy says.
func TestRepositoryLabels(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("owen", orgdomain.RepoCreated{Owner: "acme", Name: "fresh", Visibility: orgdomain.Public}))
	f.ask("owen", `{ repository(owner: "acme", name: "fresh") { labels(first: 3) { totalCount nodes { name color isDefault } } } }`).
		want(t, `{"repository":{"labels":{"totalCount":10,"nodes":[
			{"name":"accessibility","color":"f143ab","isDefault":true},
			{"name":"bug","color":"d73a4a","isDefault":true},
			{"name":"documentation","color":"0075ca","isDefault":true}]}}}`)
	f.ask("owen", `{ repository(owner: "acme", name: "fresh") { labels(first: 2, orderBy: {field: NAME, direction: DESC}) { nodes { name } } } }`).
		want(t, `{"repository":{"labels":{"nodes":[{"name":"wontfix"},{"name":"question"}]}}}`)
	f.ask("owen", `{ repository(owner: "acme", name: "api") { labels(last: 1) { totalCount nodes { name isDefault } } } }`).
		want(t, `{"repository":{"labels":{"totalCount":14,"nodes":[{"name":"release","isDefault":false}]}}}`)
	f.ask("owen", `{ repository(owner: "acme", name: "fresh") { labels(first: 1, query: "bug") { totalCount } } }`).
		wantError(t, "NOT_IMPLEMENTED", `["repository","labels"]`, "not implemented: Repository.labels(query:)")
}

// Card 095: Repository.label, milestone and milestones, and the label
// mutations, on the base world's acme/api: #14 is dana's open plain issue,
// #3 alice's pull request, milestone 1 (v1.0) is closed and 2 (v1.1) open;
// owen owns it, bob has write, dana read, erin is outside.

func TestRepositoryLabelByName(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	f.ask("erin", `{ repository(owner: "acme", name: "api") { label(name: "BUG") { name color isDefault repository { nameWithOwner } } } }`).
		want(t, `{"repository":{"label":{"name":"bug","color":"d73a4a","isDefault":true,"repository":{"nameWithOwner":"acme/api"}}}}`)
	f.ask("erin", `{ repository(owner: "acme", name: "api") { label(name: "nope") { name } } }`).
		wantError(t, "NOT_FOUND", `["repository","label"]`, "Could not resolve to a Label with the name 'nope'.")
}

func TestRepositoryMilestones(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	const q = `{ repository(owner: "acme", name: "api") { milestones(%s) { totalCount nodes { number title state closed progressPercentage openIssueCount closedIssueCount viewerCanClose viewerCanReopen repository { nameWithOwner } } } } }`
	f.ask("bob", fmt.Sprintf(q, `first: 10`)).want(t, `{"repository":{"milestones":{"totalCount":2,"nodes":[
		{"number":1,"title":"v1.0","state":"CLOSED","closed":true,"progressPercentage":100.0,"openIssueCount":0,"closedIssueCount":2,"viewerCanClose":false,"viewerCanReopen":true,"repository":{"nameWithOwner":"acme/api"}},
		{"number":2,"title":"v1.1","state":"OPEN","closed":false,"progressPercentage":75.0,"openIssueCount":1,"closedIssueCount":3,"viewerCanClose":true,"viewerCanReopen":false,"repository":{"nameWithOwner":"acme/api"}}]}}}`)
	f.ask("dana", fmt.Sprintf(q, `first: 10, states: [OPEN], orderBy: {field: NUMBER, direction: DESC}`)).
		want(t, `{"repository":{"milestones":{"totalCount":1,"nodes":[{"number":2,"title":"v1.1","state":"OPEN","closed":false,"progressPercentage":75.0,"openIssueCount":1,"closedIssueCount":3,"viewerCanClose":false,"viewerCanReopen":false,"repository":{"nameWithOwner":"acme/api"}}]}}}`)
	f.ask("erin", `{ repository(owner: "acme", name: "api") { milestone(number: 2) { title descriptionHTML dueOn } } }`).
		want(t, `{"repository":{"milestone":{"title":"v1.1","descriptionHTML":null,"dueOn":null}}}`)
	f.ask("erin", `{ repository(owner: "acme", name: "api") { milestone(number: 99) { title } } }`).
		wantError(t, "NOT_FOUND", `["repository","milestone"]`, "Could not resolve to a Milestone with the number of 99.")
	f.ask("erin", `{ repository(owner: "acme", name: "api") { milestones(first: 1, query: "v") { totalCount } } }`).
		wantError(t, "NOT_IMPLEMENTED", `["repository","milestones"]`, "not implemented: Repository.milestones(query:)")
}

func TestLabelMutations(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	repo := str(obj(obj(f.ask("bob", `{ repository(owner: "acme", name: "api") { id } }`).Data)["repository"])["id"])
	issue := issueID(t, f, "api", 14)

	// Someone without triage is FORBIDDEN (captured: charlie, 075); a name
	// that is taken is UNPROCESSABLE beside the payload (074).
	create := fmt.Sprintf(`mutation { createLabel(input: {repositoryId: %q, name: "gql", color: "fbca04", description: "From GraphQL"}) { label { id name color description isDefault url } } }`, repo)
	twintest.WantNothingAppended(t, f.tw, func() {
		f.ask("dana", create).wantError(t, "FORBIDDEN", `["createLabel"]`, "dana does not have the correct permissions to execute `CreateLabel`")
	})
	made := f.ask("bob", create)
	label := str(obj(obj(obj(made.Data)["createLabel"])["label"])["id"])
	made.wantData(t, `{"createLabel":{"label":{"id":"`+label+`","name":"gql","color":"fbca04","description":"From GraphQL","isDefault":false,"url":"https://github.com/acme/api/labels/gql"}}}`)
	twintest.WantNothingAppended(t, f.tw, func() {
		r := f.ask("bob", fmt.Sprintf(`mutation { createLabel(input: {repositoryId: %q, name: "GQL", color: "fbca04"}) { clientMutationId } }`, repo))
		r.wantError(t, "UNPROCESSABLE", `["createLabel"]`, "Name has already been taken")
		r.wantData(t, `{"createLabel":{"clientMutationId":null}}`)
	})

	f.ask("bob", fmt.Sprintf(`mutation { updateLabel(input: {id: %q, name: "renamed", color: "c5def5"}) { label { name color description } } }`, label)).
		want(t, `{"updateLabel":{"label":{"name":"renamed","color":"c5def5","description":"From GraphQL"}}}`)

	// An issue's labels: added, taken off, cleared, in the order they were
	// made (captured: 077 to 079); a pull request is the same.
	add := fmt.Sprintf(`mutation { addLabelsToLabelable(input: {labelableId: %q, labelIds: [%q]}) { labelable { ... on Issue { number labels(first: 10) { nodes { name } } } } } }`, issue, label)
	f.ask("bob", add).want(t, `{"addLabelsToLabelable":{"labelable":{"number":14,"labels":{"nodes":[{"name":"docs"},{"name":"renamed"}]}}}}`)
	twintest.WantNothingAppended(t, f.tw, func() {
		f.ask("dana", add).wantError(t, "FORBIDDEN", `["addLabelsToLabelable"]`, "dana does not have the correct permissions to execute `AddLabelsToLabelable`")
		f.ask("bob", add).want(t, `{"addLabelsToLabelable":{"labelable":{"number":14,"labels":{"nodes":[{"name":"docs"},{"name":"renamed"}]}}}}`) // already on it
	})
	f.ask("bob", fmt.Sprintf(`mutation { removeLabelsFromLabelable(input: {labelableId: %q, labelIds: [%q]}) { labelable { ... on Issue { labels(first: 10) { nodes { name } } } } } }`, issue, label)).
		want(t, `{"removeLabelsFromLabelable":{"labelable":{"labels":{"nodes":[{"name":"docs"}]}}}}`)
	f.ask("bob", fmt.Sprintf(`mutation { clearLabelsFromLabelable(input: {labelableId: %q}) { labelable { ... on Issue { labels(first: 10) { totalCount } } } } }`, issue)).
		want(t, `{"clearLabelsFromLabelable":{"labelable":{"labels":{"totalCount":0}}}}`)

	// Deleting: gone for good (captured: 082 and 083).
	del := fmt.Sprintf(`mutation { deleteLabel(input: {id: %q}) { clientMutationId } }`, label)
	f.ask("bob", del).want(t, `{"deleteLabel":{"clientMutationId":null}}`)
	f.ask("bob", del).wantError(t, "NOT_FOUND", `["deleteLabel"]`, "Could not resolve to a node with the global id of '"+label+"'.")
}
