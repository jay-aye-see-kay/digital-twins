package graphql

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// A repository's merge settings over GraphQL (card 133, believed): the
// merge methods it allows, read and obeyed by mergePullRequest, and the
// commit title and message settings viewerMergeHeadlineText and
// viewerMergeBodyText and the merge follow.

const mergeTextQuery = `{ repository(owner: "acme", name: "api") { pullRequest(number: %d) { id title body
	viewerMergeHeadlineText(mergeType: %s) viewerMergeBodyText(mergeType: %s) } } }`

// TestMergeTextFollowsSettings: under the pull request title and
// description settings, the text asked for is the title with its number and
// the description, and the merge writes it.
func TestMergeTextFollowsSettings(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		method string
		number int
	}{{"MERGE", 7}, {"SQUASH", 3}} {
		t.Run(tc.method, func(t *testing.T) {
			t.Parallel()
			f := newBase(t)
			f.append(eventlog.By("owen", orgdomain.RepoSettingsChanged{Repo: "acme/api", RepoSettingsChange: orgdomain.RepoSettingsChange{SquashMergeCommitTitle: new("PR_TITLE"), SquashMergeCommitMessage: new("PR_BODY"), MergeCommitTitle: new("PR_TITLE"), MergeCommitMessage: new("PR_BODY")}}))
			r := f.ask(world.Owner, fmt.Sprintf(mergeTextQuery, tc.number, tc.method, tc.method))
			pr := obj(obj(obj(r.Data)["repository"])["pullRequest"])
			if len(r.Errors) != 0 || pr["viewerMergeHeadlineText"] != fmt.Sprintf("%s (#%d)", str(pr["title"]), tc.number) || pr["viewerMergeBodyText"] != pr["body"] {
				t.Fatalf("asking the merge text: %s", r.Raw)
			}
			m := f.ask(world.Owner, fmt.Sprintf(`mutation { mergePullRequest(input: {pullRequestId: %q, mergeMethod: %s}) {
				pullRequest { mergeCommit { messageHeadline messageBody } } } }`, str(pr["id"]), tc.method))
			commit := obj(lookup(obj(m.Data)["mergePullRequest"], "pullRequest", "mergeCommit"))
			if len(m.Errors) != 0 || commit["messageHeadline"] != pr["viewerMergeHeadlineText"] || commit["messageBody"] != pr["viewerMergeBodyText"] {
				t.Errorf("asked %s, merged: %s", r.Raw, m.Raw)
			}
		})
	}
}

// TestMergeMethodNotAllowedOverGraphQL: with squash turned off, the
// repository reads it, the text for a squash is NOT_IMPLEMENTED, and a
// squash is UNPROCESSABLE in REST's words.
func TestMergeMethodNotAllowedOverGraphQL(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("owen", orgdomain.RepoSettingsChanged{Repo: "acme/api", RepoSettingsChange: orgdomain.RepoSettingsChange{AllowSquashMerge: new(false)}}))
	f.ask(world.Owner, `{ repository(owner: "acme", name: "api") { mergeCommitAllowed squashMergeAllowed rebaseMergeAllowed } }`).
		want(t, `{"repository":{"mergeCommitAllowed":true,"squashMergeAllowed":false,"rebaseMergeAllowed":true}}`)
	wantFieldNI(t, f, world.Owner, `{ repository(owner: "acme", name: "api") { pullRequest(number: 7) { viewerMergeHeadlineText(mergeType: SQUASH) } } }`, "repository", "squash off")
	id := str(obj(obj(obj(f.ask(world.Owner, `{ repository(owner: "acme", name: "api") { pullRequest(number: 7) { id } } }`).Data)["repository"])["pullRequest"])["id"])
	var r reply
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(world.Owner, fmt.Sprintf(`mutation { mergePullRequest(input: {pullRequestId: %q, mergeMethod: SQUASH}) { clientMutationId } }`, id))
	})
	r.wantError(t, typeUnprocessable, `["mergePullRequest"]`, "Squash merges are not allowed on this repository.")

}

// TestMergeDeletesHeadBranchOverGraphQL: in a repository that deletes head
// branches on merge, mergePullRequest appends the merge and the head
// branch's head_ref_deleted by the merger (card 133b, believed): the pull
// request reads merged with no headRef, its head repository kept, and its
// timeline ends with the merge, the close and the deletion, all by owen.
func TestMergeDeletesHeadBranchOverGraphQL(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("owen", orgdomain.RepoSettingsChanged{Repo: "acme/api", RepoSettingsChange: orgdomain.RepoSettingsChange{DeleteBranchOnMerge: new(true)}}))
	id := str(obj(obj(obj(f.ask(world.Owner, `{ repository(owner: "acme", name: "api") { pullRequest(number: 7) { id } } }`).Data)["repository"])["pullRequest"])["id"])
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Owner, fmt.Sprintf(`mutation { mergePullRequest(input: {pullRequestId: %q}) { pullRequest { merged headRefName headRef { name } headRepository { nameWithOwner } } actor { login } } }`, id))
	},
		twintest.Want{Actor: world.Owner, Payload: prdomain.PRMerged{Repo: "acme/api", Number: 7, Method: gitmodel.MergeCommit}},
		twintest.Want{Actor: world.Owner, Payload: prdomain.HeadRefDeleted{Repo: "acme/api", Number: 7}})
	pr := obj(obj(r.Data)["mergePullRequest"])["pullRequest"]
	if len(r.Errors) != 0 || obj(pr)["merged"] != true || obj(pr)["headRef"] != nil || obj(obj(pr)["headRepository"])["nameWithOwner"] != "acme/api" {
		t.Fatalf("the merge: %s", r.Raw)
	}
	f.ask(world.Owner, `{ repository(owner: "acme", name: "api") { pullRequest(number: 7) { timelineItems(last: 3) { nodes { __typename
		... on MergedEvent { actor { login } } ... on ClosedEvent { actor { login } } ... on HeadRefDeletedEvent { actor { login } headRefName headRef { name } } } } } } }`).
		want(t, `{"repository":{"pullRequest":{"timelineItems":{"nodes":[{"__typename":"MergedEvent","actor":{"login":"owen"}},{"__typename":"ClosedEvent","actor":{"login":"owen"}},`+
			`{"__typename":"HeadRefDeletedEvent","actor":{"login":"owen"},"headRefName":"`+str(obj(pr)["headRefName"])+`","headRef":null}]}}}}`)
}

// TestMergeRetargetsStackedPullOverGraphQL: mergePullRequest, deleting a
// head branch another open pull request is based on, moves that one onto
// the merged one's base (card 133c, believed): it reads its new baseRefName
// and its timeline ends with an AutomaticBaseChangeSucceededEvent by the
// merger, naming the old base and the new. A retarget the twin can't make
// is refused by name, appending nothing.
func TestMergeRetargetsStackedPullOverGraphQL(t *testing.T) {
	t.Parallel()
	stack := func(t *testing.T) (*fixture, string, string, string) {
		t.Helper()
		f := newBase(t)
		f.append(eventlog.By("owen", orgdomain.RepoSettingsChanged{Repo: "acme/api", RepoSettingsChange: orgdomain.RepoSettingsChange{DeleteBranchOnMerge: new(true)}}))
		pr := obj(obj(obj(f.ask(world.Owner, `{ repository(owner: "acme", name: "api") { pullRequest(number: 7) { id headRefName baseRefName } } }`).Data)["repository"])["pullRequest"])
		head, base := str(pr["headRefName"]), str(pr["baseRefName"])
		f.append(eventlog.By("owen", prdomain.PREdited{Repo: "acme/api", Number: 4, Base: new(head)}))
		return f, str(pr["id"]), head, base
	}
	t.Run("retargeted", func(t *testing.T) {
		t.Parallel()
		f, id, head, base := stack(t)
		r := f.ask(world.Owner, fmt.Sprintf(`mutation { mergePullRequest(input: {pullRequestId: %q}) { pullRequest { merged } } }`, id))
		if len(r.Errors) != 0 {
			t.Fatalf("the merge: %s", r.Raw)
		}
		f.ask(world.Owner, `{ repository(owner: "acme", name: "api") { pullRequest(number: 4) { baseRefName timelineItems(last: 1) { nodes { __typename
			... on AutomaticBaseChangeSucceededEvent { actor { login } oldBase newBase pullRequest { number } } } } } } }`).
			want(t, `{"repository":{"pullRequest":{"baseRefName":"`+base+`","timelineItems":{"nodes":[{"__typename":"AutomaticBaseChangeSucceededEvent",`+
				`"actor":{"login":"owen"},"oldBase":"`+head+`","newBase":"`+base+`","pullRequest":{"number":4}}]}}}}`)
		f.ask(world.Owner, `{ repository(owner: "acme", name: "api") { pullRequest(number: 4) { timelineItems(first: 5, itemTypes: [AUTOMATIC_BASE_CHANGE_SUCCEEDED_EVENT]) { totalCount } } } }`).
			want(t, `{"repository":{"pullRequest":{"timelineItems":{"totalCount":1}}}}`)
	})
	t.Run("can't be retargeted", func(t *testing.T) {
		t.Parallel()
		f, id, _, base := stack(t)
		head4 := str(obj(obj(obj(f.ask(world.Owner, `{ repository(owner: "acme", name: "api") { pullRequest(number: 4) { headRefName } } }`).Data)["repository"])["pullRequest"])["headRefName"])
		f.append(eventlog.By("owen", prdomain.PROpened{Repo: "acme/api", Title: "Into the base", Base: base, Head: head4}))
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() {
			r = f.ask(world.Owner, fmt.Sprintf(`mutation { mergePullRequest(input: {pullRequestId: %q}) { clientMutationId } }`, id))
		})
		if len(r.Errors) != 1 || r.Errors[0]["type"] != typeNotImplemented || !strings.Contains(str(r.Errors[0]["message"]), "automatic_base_change_failed") {
			t.Errorf("the refusal: %s", r.Raw)
		}
	})
}
