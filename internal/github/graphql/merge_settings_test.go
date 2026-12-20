package graphql

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/pullwrite"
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
			f.append(`{"actor":"owen","type":"repo_settings_changed","payload":{"repo":"acme/api","merge_commit_title":"PR_TITLE","merge_commit_message":"PR_BODY","squash_merge_commit_title":"PR_TITLE","squash_merge_commit_message":"PR_BODY"}}`)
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
// squash is UNPROCESSABLE in REST's words; a repository that deletes head
// branches on merge refuses a merge as NOT_IMPLEMENTED.
func TestMergeMethodNotAllowedOverGraphQL(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(`{"actor":"owen","type":"repo_settings_changed","payload":{"repo":"acme/api","allow_squash_merge":false}}`)
	f.ask(world.Owner, `{ repository(owner: "acme", name: "api") { mergeCommitAllowed squashMergeAllowed rebaseMergeAllowed } }`).
		want(t, `{"repository":{"mergeCommitAllowed":true,"squashMergeAllowed":false,"rebaseMergeAllowed":true}}`)
	wantFieldNI(t, f, world.Owner, `{ repository(owner: "acme", name: "api") { pullRequest(number: 7) { viewerMergeHeadlineText(mergeType: SQUASH) } } }`, "repository", "squash off")
	id := str(obj(obj(obj(f.ask(world.Owner, `{ repository(owner: "acme", name: "api") { pullRequest(number: 7) { id } } }`).Data)["repository"])["pullRequest"])["id"])
	var r reply
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(world.Owner, fmt.Sprintf(`mutation { mergePullRequest(input: {pullRequestId: %q, mergeMethod: SQUASH}) { clientMutationId } }`, id))
	})
	r.wantError(t, typeUnprocessable, `["mergePullRequest"]`, "Squash merges are not allowed on this repository.")

	f.append(`{"actor":"owen","type":"repo_settings_changed","payload":{"repo":"acme/api","delete_branch_on_merge":true}}`)
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(world.Owner, fmt.Sprintf(`mutation { mergePullRequest(input: {pullRequestId: %q, mergeMethod: MERGE}) { clientMutationId } }`, id))
	})
	if len(r.Errors) != 1 || r.Errors[0]["type"] != typeNotImplemented || !strings.Contains(str(r.Errors[0]["message"]), pullwrite.MergeDeletesBranch) {
		t.Errorf("delete_branch_on_merge: %s", r.Raw)
	}
}
