package graphql

import (
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// pullNodeID is the node ID of a repository's pull request by number, as
// alice sees it.
func pullNodeID(t *testing.T, f *fixture, repo string, number int) string {
	t.Helper()
	r := f.ask(world.Alice, fmt.Sprintf(`{ repository(owner: "acme", name: %q) { pullRequest(number: %d) { id } } }`, repo, number))
	return str(obj(obj(obj(r.Data)["repository"])["pullRequest"])["id"])
}

const (
	toDraft = `mutation { convertPullRequestToDraft(input: {pullRequestId: %q, clientMutationId: "c"}) { clientMutationId pullRequest { number isDraft } } }`
	toReady = `mutation { markPullRequestReadyForReview(input: {pullRequestId: %q}) { clientMutationId pullRequest { number isDraft } } }`
)

// TestDraftMutationsGraphQL: convertPullRequestToDraft and
// markPullRequestReadyForReview as their events (captured, pr-bumps 117 and
// 125: the author, with isDraft and updatedAt in the payload), who else may
// (the domain's author-or-write rule, believed), and every case no capture
// shows answered NOT_IMPLEMENTED before anything is appended.
func TestDraftMutationsGraphQL(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	pr3 := pullNodeID(t, f, "api", 3) // alice's, open, ready
	pr4 := pullNodeID(t, f, "api", 4) // bob's, open, a draft
	var r reply

	// The author converts #3, and marks it ready again; updatedAt moves.
	before := str(obj(obj(obj(f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { pullRequest(number: 3) { updatedAt } } }`).Data)["repository"])["pullRequest"])["updatedAt"])
	twintest.WantAppended(t, f.tw, func() { r = f.ask(world.Alice, fmt.Sprintf(toDraft, pr3)) },
		twintest.Want{Actor: world.Alice, Payload: prdomain.PRConvertedToDraft{Repo: "acme/api", Number: 3}})
	r.want(t, `{"convertPullRequestToDraft":{"clientMutationId":"c","pullRequest":{"number":3,"isDraft":true}}}`)
	after := str(obj(obj(obj(f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { pullRequest(number: 3) { isDraft updatedAt } } }`).Data)["repository"])["pullRequest"])["updatedAt"])
	if after <= before {
		t.Errorf("updatedAt after the conversion: %s, before %s", after, before)
	}
	twintest.WantAppended(t, f.tw, func() { r = f.ask(world.Alice, fmt.Sprintf(toReady, pr3)) },
		twintest.Want{Actor: world.Alice, Payload: prdomain.PRReadyForReview{Repo: "acme/api", Number: 3}})
	r.want(t, `{"markPullRequestReadyForReview":{"clientMutationId":null,"pullRequest":{"number":3,"isDraft":false}}}`)

	// Alice has write, so she may mark bob's draft ready.
	twintest.WantAppended(t, f.tw, func() { r = f.ask(world.Alice, fmt.Sprintf(toReady, pr4)) },
		twintest.Want{Actor: world.Alice, Payload: prdomain.PRReadyForReview{Repo: "acme/api", Number: 4}})
	r.want(t, `{"markPullRequestReadyForReview":{"clientMutationId":null,"pullRequest":{"number":4,"isDraft":false}}}`)

	draftRefusals(t, f, pr3)
}

// draftRefusals is TestDraftMutationsGraphQL's refusals: none appends.
func draftRefusals(t *testing.T, f *fixture, pr3 string) {
	t.Helper()
	notImpl := func(query, field string) {
		t.Helper()
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(world.Alice, query) })
		if len(r.Errors) != 1 || r.Errors[0]["type"] != typeNotImplemented || jsonString(t, r.Errors[0]["path"]) != `["`+field+`"]` {
			t.Errorf("%s: want NOT_IMPLEMENTED at %s: %s", query, field, r.Raw)
		}
	}
	// Dana has the base read and isn't the author.
	var r reply
	twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(world.Dana, fmt.Sprintf(toDraft, pr3)) })
	r.wantError(t, typeForbidden, `["convertPullRequestToDraft"]`, "dana does not have the correct permissions to execute `ConvertPullRequestToDraft`")
	// Erin can't see acme/ops.
	ops := pullNodeID(t, f, "ops", 3)
	f.ask(world.Alice, `{ repository(owner: "acme", name: "ops") { pullRequest(number: 3) { isDraft author { login } } } }`).
		want(t, `{"repository":{"pullRequest":{"isDraft":true,"author":{"login":"bob"}}}}`)
	twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(world.Erin, fmt.Sprintf(toReady, ops)) })
	r.wantError(t, typeNotFound, `["markPullRequestReadyForReview"]`, fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", ops))
	twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(world.Alice, fmt.Sprintf(toDraft, "nope")) })
	r.wantError(t, typeNotFound, `["convertPullRequestToDraft"]`, "Could not resolve to a node with the global id of 'nope'")

	// A scope-less token cannot toggle either way, even as the author.
	f.append(eventlog.By("alice", orgdomain.TokenIssued{Token: "alice-gist-draft", Login: "alice", Scopes: []string{"gist"}}))
	for _, query := range []string{fmt.Sprintf(toDraft, pr3), fmt.Sprintf(toReady, ops)} {
		twintest.WantNothingAppended(t, f.tw, func() { r = f.ask("token:alice-gist-draft", query) })
		if len(r.Errors) != 1 || r.Errors[0]["type"] != "INSUFFICIENT_SCOPES" {
			t.Errorf("scope gate: %s", r.Raw)
		}
	}

	// A blocked viewer can still see the public PR, but the unobserved write
	// is refused without appending, rather than guessed.
	f.append(eventlog.By("owen", orgdomain.UserBlocked{Blocker: "acme", User: "erin"}))
	twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(world.Erin, fmt.Sprintf(toDraft, pr3)) })
	if len(r.Errors) != 1 || r.Errors[0]["type"] != typeNotImplemented {
		t.Errorf("blocked viewer: %s", r.Raw)
	}

	// Already as asked (ready #3, the ops draft), not open (merged #1,
	// closed #5), another type's node, and an archived repository's draft.
	notImpl(fmt.Sprintf(toReady, pr3), "markPullRequestReadyForReview")
	notImpl(fmt.Sprintf(toDraft, ops), "convertPullRequestToDraft")
	notImpl(fmt.Sprintf(toDraft, pullNodeID(t, f, "api", 1)), "convertPullRequestToDraft")
	notImpl(fmt.Sprintf(toDraft, pullNodeID(t, f, "api", 5)), "convertPullRequestToDraft")
	notImpl(fmt.Sprintf(toDraft, issueID(t, f, "api", 14)), "convertPullRequestToDraft")
	f.append(eventlog.By("owen", orgdomain.RepoArchived{Repo: "acme/ops"}))
	notImpl(fmt.Sprintf(toReady, ops), "markPullRequestReadyForReview")
}
