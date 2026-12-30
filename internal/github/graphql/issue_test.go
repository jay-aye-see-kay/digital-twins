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

// issueID is the node ID of a repository's issue by number, as alice sees it.
func issueID(t *testing.T, f *fixture, repo string, number int) string {
	t.Helper()
	r := f.ask(world.Alice, fmt.Sprintf(`{ repository(owner: "acme", name: %q) { issue(number: %d) { id } } }`, repo, number))
	return str(obj(obj(obj(r.Data)["repository"])["issue"])["id"])
}

// TestIssueReadsGraphQL (card 092): a plain issue's core fields by number,
// as either, and by node ID; a pull request's number isn't an issue; a
// private repository's issue is hidden from who can't read it.
func TestIssueReadsGraphQL(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { issue(number: 14) {
		number title body state stateReason closed closedAt locked activeLockReason url resourcePath
		author { login } authorAssociation editor { login } milestone { title } labels(first: 5) { totalCount nodes { name } }
		issueType { name } duplicateOf { number } viewerDidAuthor createdViaEmail includesCreatedEdit titleHTML
		repository { nameWithOwner } } } }`).
		want(t, `{"repository":{"issue":{"number":14,"title":"Document the rate limits","body":"What should a client expect before it is throttled?","state":"OPEN","stateReason":null,"closed":false,"closedAt":null,"locked":false,"activeLockReason":null,"url":"https://github.com/acme/api/issues/14","resourcePath":"/acme/api/issues/14","author":{"login":"dana"},"authorAssociation":"MEMBER","editor":null,"milestone":null,"labels":{"totalCount":1,"nodes":[{"name":"docs"}]},"issueType":null,"duplicateOf":null,"viewerDidAuthor":false,"createdViaEmail":false,"includesCreatedEdit":false,"titleHTML":"Document the rate limits","repository":{"nameWithOwner":"acme/api"}}}}`)
	f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { issue(number: 1) { number } } }`).
		wantError(t, typeNotFound, `["repository","issue"]`, "Could not resolve to an Issue with the number of 1.")
	f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { a: issueOrPullRequest(number: 1) { __typename } b: issueOrPullRequest(number: 14) { __typename ... on Issue { number } } } }`).
		want(t, `{"repository":{"a":{"__typename":"PullRequest"},"b":{"__typename":"Issue","number":14}}}`)

	id := issueID(t, f, "api", 14)
	f.ask(world.Erin, fmt.Sprintf(`{ node(id: %q) { __typename ... on Issue { number } } }`, id)).
		want(t, `{"node":{"__typename":"Issue","number":14}}`)
	ops := issueID(t, f, "ops", 4)
	f.ask(world.Alice, fmt.Sprintf(`{ node(id: %q) { ... on Issue { state stateReason closedAt } } }`, ops)).
		want(t, `{"node":{"state":"CLOSED","stateReason":"NOT_PLANNED","closedAt":"2025-05-28T13:00:00Z"}}`)
	f.ask(world.Erin, fmt.Sprintf(`{ node(id: %q) { id } }`, ops)).
		wantError(t, typeNotFound, `["node"]`, fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", ops))
	twintest.WantNothingAppended(t, f.tw, func() {
		r := f.ask(world.Erin, fmt.Sprintf(`mutation { closeIssue(input: {issueId: %q}) { clientMutationId } }`, ops))
		r.wantError(t, typeNotFound, `["closeIssue"]`, fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", ops))
	})
}

// TestIssueMutationsGraphQL (card 092): each mutation as its events, what
// changes nothing as nothing, and the refusals.
func TestIssueMutationsGraphQL(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	apiID := str(obj(obj(f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { id } }`).Data)["repository"])["id"])
	var r reply

	// Erin, who can only read, opens one; a blank title is refused beside
	// the payload.
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Erin, fmt.Sprintf(`mutation { createIssue(input: {repositoryId: %q, title: "Retry on 503", body: "Please.", clientMutationId: "c"}) { clientMutationId issue { number title state author { login } } } }`, apiID))
	}, twintest.Want{Actor: world.Erin, Payload: prdomain.IssueOpened{Repo: "acme/api", Title: "Retry on 503", Body: "Please."}})
	created := obj(obj(r.Data)["createIssue"])
	number := int(num(obj(created["issue"])["number"]))
	r.want(t, fmt.Sprintf(`{"createIssue":{"clientMutationId":"c","issue":{"number":%d,"title":"Retry on 503","state":"OPEN","author":{"login":"erin"}}}}`, number))
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(world.Erin, fmt.Sprintf(`mutation { createIssue(input: {repositoryId: %q, title: " "}) { issue { number } } }`, apiID))
	})
	r.wantError(t, "UNPROCESSABLE", `["createIssue"]`, "Title can't be blank")
	id := issueID(t, f, "api", number)
	issueLifecycle(t, f, id, number)
	issueLockAndType(t, f, id, number)
	issueMove(t, f, id, number)

	// Once acme blocks erin, erin can't open an issue in its repositories
	// (review fixes for 091; believed, GitHub's answer not recorded).
	f.append(eventlog.By(world.Owner, orgdomain.UserBlocked{Blocker: "acme", User: "erin"}))
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(world.Erin, fmt.Sprintf(`mutation { createIssue(input: {repositoryId: %q, title: "Again"}) { issue { number } } }`, apiID))
	})
	if len(r.Errors) != 1 || r.Errors[0]["type"] != "NOT_IMPLEMENTED" {
		t.Errorf("a blocked user's createIssue: %v", r.Errors)
	}
}

// issueLifecycle is TestIssueMutationsGraphQL's edit, closes and reopen.
func issueLifecycle(t *testing.T, f *fixture, id string, number int) {
	t.Helper()
	var r reply
	// Its author retitles it; alice closes it as not planned, then as
	// completed (the reason changes), and reopens it.
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Erin, fmt.Sprintf(`mutation { updateIssue(input: {id: %q, title: "Retry on 502 and 503"}) { issue { title editor { login } } } }`, id))
	}, twintest.Want{Actor: world.Erin, Payload: prdomain.IssueEdited{Repo: "acme/api", Number: number, Title: new("Retry on 502 and 503")}})
	r.want(t, `{"updateIssue":{"issue":{"title":"Retry on 502 and 503","editor":null}}}`)
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Alice, fmt.Sprintf(`mutation { closeIssue(input: {issueId: %q, stateReason: NOT_PLANNED}) { issue { state stateReason } } }`, id))
	}, twintest.Want{Actor: world.Alice, Payload: prdomain.IssueClosed{Repo: "acme/api", Number: number, Reason: prdomain.NotPlanned}})
	r.want(t, `{"closeIssue":{"issue":{"state":"CLOSED","stateReason":"NOT_PLANNED"}}}`)
	twintest.WantNothingAppended(t, f.tw, func() {
		f.ask(world.Alice, fmt.Sprintf(`mutation { closeIssue(input: {issueId: %q, stateReason: NOT_PLANNED}) { clientMutationId } }`, id)).
			want(t, `{"closeIssue":{"clientMutationId":null}}`)
	})
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Alice, fmt.Sprintf(`mutation { reopenIssue(input: {issueId: %q}) { issue { state stateReason closedAt } } }`, id))
	}, twintest.Want{Actor: world.Alice, Payload: prdomain.IssueReopened{Repo: "acme/api", Number: number}})
	r.want(t, `{"reopenIssue":{"issue":{"state":"OPEN","stateReason":"REOPENED","closedAt":null}}}`)
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(world.Erin, fmt.Sprintf(`mutation { closeIssue(input: {issueId: %q}) { clientMutationId } }`, issueID(t, f, "api", 14)))
	})
	r.wantError(t, typeForbidden, `["closeIssue"]`, "erin does not have the correct permissions to execute `CloseIssue`")

	// As a duplicate of #14, and unmarked.
	dup := issueID(t, f, "api", 14)
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Alice, fmt.Sprintf(`mutation { closeIssue(input: {issueId: %q, duplicateIssueId: %q}) { issue { stateReason duplicateOf { number } } } }`, id, dup))
	}, twintest.Want{Actor: world.Alice, Payload: prdomain.IssueClosed{Repo: "acme/api", Number: number, Reason: prdomain.Duplicate, DuplicateOf: 14}})
	r.want(t, `{"closeIssue":{"issue":{"stateReason":"DUPLICATE","duplicateOf":{"number":14}}}}`)
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Alice, fmt.Sprintf(`mutation { unmarkIssueAsDuplicate(input: {duplicateId: %q, canonicalId: %q}) { duplicate { ... on Issue { state stateReason duplicateOf { number } } } } }`, id, dup))
	}, twintest.Want{Actor: world.Alice, Payload: prdomain.IssueReasonChanged{Repo: "acme/api", Number: number, Reason: prdomain.Duplicate}})
	r.want(t, `{"unmarkIssueAsDuplicate":{"duplicate":{"state":"CLOSED","stateReason":"DUPLICATE","duplicateOf":null}}}`)

}

// issueLockAndType is TestIssueMutationsGraphQL's locks and types.
func issueLockAndType(t *testing.T, f *fixture, id string, number int) {
	t.Helper()
	var r reply
	// Locked and unlocked; locking a locked one changes nothing.
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Alice, fmt.Sprintf(`mutation { lockLockable(input: {lockableId: %q, lockReason: SPAM}) { lockedRecord { locked activeLockReason } } }`, id))
	}, twintest.Want{Actor: world.Alice, Payload: prdomain.IssueLocked{Repo: "acme/api", Number: number, Reason: "spam"}})
	r.want(t, `{"lockLockable":{"lockedRecord":{"locked":true,"activeLockReason":"SPAM"}}}`)
	twintest.WantNothingAppended(t, f.tw, func() {
		f.ask(world.Alice, fmt.Sprintf(`mutation { lockLockable(input: {lockableId: %q}) { lockedRecord { locked } } }`, id)).
			want(t, `{"lockLockable":{"lockedRecord":{"locked":true}}}`)
	})
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Alice, fmt.Sprintf(`mutation { unlockLockable(input: {lockableId: %q}) { unlockedRecord { locked } } }`, id))
	}, twintest.Want{Actor: world.Alice, Payload: prdomain.IssueUnlocked{Repo: "acme/api", Number: number}})
	r.want(t, `{"unlockLockable":{"unlockedRecord":{"locked":false}}}`)

	// A type, and none.
	bug := str(obj(obj(obj(f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { issueType(name: "Bug") { id } } }`).Data)["repository"])["issueType"])["id"])
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Alice, fmt.Sprintf(`mutation { updateIssueIssueType(input: {issueId: %q, issueTypeId: %q}) { issue { issueType { name } } } }`, id, bug))
	}, twintest.Want{Actor: world.Alice, Payload: prdomain.IssueTypeChanged{Repo: "acme/api", Number: number, Type: "Bug"}})
	r.want(t, `{"updateIssueIssueType":{"issue":{"issueType":{"name":"Bug"}}}}`)
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Alice, fmt.Sprintf(`mutation { updateIssueIssueType(input: {issueId: %q, issueTypeId: null}) { issue { issueType { name } } } }`, id))
	}, twintest.Want{Actor: world.Alice, Payload: prdomain.IssueTypeChanged{Repo: "acme/api", Number: number}})
	r.want(t, `{"updateIssueIssueType":{"issue":{"issueType":null}}}`)

}

// issueMove is TestIssueMutationsGraphQL's transfer and delete.
func issueMove(t *testing.T, f *fixture, id string, number int) {
	t.Helper()
	var r reply
	// Transferred to the private ops, where it takes the next number; then
	// deleted there by the owner (alice, with write, can't).
	opsID := str(obj(obj(f.ask(world.Alice, `{ repository(owner: "acme", name: "ops") { id } }`).Data)["repository"])["id"])
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Alice, fmt.Sprintf(`mutation { transferIssue(input: {issueId: %q, repositoryId: %q}) { issue { number repository { nameWithOwner } } } }`, id, opsID))
	}, twintest.Want{Actor: world.Alice, Payload: prdomain.IssueTransferred{Repo: "acme/api", Number: number, To: "acme/ops"}})
	moved := obj(obj(obj(r.Data)["transferIssue"])["issue"])
	movedNumber := int(num(moved["number"]))
	r.want(t, fmt.Sprintf(`{"transferIssue":{"issue":{"number":%d,"repository":{"nameWithOwner":"acme/ops"}}}}`, movedNumber))
	f.ask(world.Alice, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { issue(number: %d) { number } } }`, number)).
		wantError(t, typeNotFound, `["repository","issue"]`, fmt.Sprintf("Could not resolve to an Issue with the number of %d.", number))
	movedID := issueID(t, f, "ops", movedNumber)
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(world.Alice, fmt.Sprintf(`mutation { deleteIssue(input: {issueId: %q}) { clientMutationId } }`, movedID))
	})
	r.wantError(t, typeNotFound, `["deleteIssue"]`, fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", movedID))
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Owner, fmt.Sprintf(`mutation { deleteIssue(input: {issueId: %q}) { repository { nameWithOwner } } }`, movedID))
	}, twintest.Want{Actor: world.Owner, Payload: prdomain.IssueDeleted{Repo: "acme/ops", Number: movedNumber}})
	r.want(t, `{"deleteIssue":{"repository":{"nameWithOwner":"acme/ops"}}}`)
	f.ask(world.Owner, fmt.Sprintf(`{ node(id: %q) { id } }`, movedID)).
		wantError(t, typeNotFound, `["node"]`, fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", movedID))
}
