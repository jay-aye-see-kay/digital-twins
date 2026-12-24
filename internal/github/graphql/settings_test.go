package graphql

import (
	"regexp"
	"strings"
	"testing"
)

// Card 066: a repository's settings, size and clone token, and an
// organisation's billing email, as REST serves them.
func TestRepositorySettingsFields(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	f.ask("erin", `{ repository(owner: "acme", name: "api") { forkingAllowed webCommitSignoffRequired pullRequestCreationPolicy
		autoMergeAllowed deleteBranchOnMerge allowUpdateBranch mergeCommitTitle mergeCommitMessage squashMergeCommitTitle squashMergeCommitMessage
		tempCloneToken templateRepository { nameWithOwner } } }`).
		want(t, `{"repository":{"forkingAllowed":true,"webCommitSignoffRequired":false,"pullRequestCreationPolicy":"ALL",
			"autoMergeAllowed":false,"deleteBranchOnMerge":false,"allowUpdateBranch":false,"mergeCommitTitle":"MERGE_MESSAGE","mergeCommitMessage":"PR_TITLE",
			"squashMergeCommitTitle":"COMMIT_OR_PR_TITLE","squashMergeCommitMessage":"COMMIT_MESSAGES","tempCloneToken":"","templateRepository":null}}`)
	r := f.ask("owen", `{ repository(owner: "acme", name: "ops") { forkingAllowed diskUsage tempCloneToken } }`)
	if !strings.Contains(r.Raw, `"forkingAllowed":false`) || !regexp.MustCompile(`"tempCloneToken":"[A-Z2-7]{29}"`).MatchString(r.Raw) ||
		!regexp.MustCompile(`"diskUsage":[1-9]`).MatchString(r.Raw) {
		t.Errorf("acme/ops: %s", r.Raw)
	}
	// totalDiskUsage adds up the whole connection, not the page.
	all := f.ask("owen", `{ organization(login: "acme") { repositories(first: 1) { totalDiskUsage nodes { diskUsage } } } }`)
	if !regexp.MustCompile(`"totalDiskUsage":[1-9][0-9]*`).MatchString(all.Raw) {
		t.Errorf("totalDiskUsage: %s", all.Raw)
	}
	f.ask("owen", `{ organization(login: "acme") { organizationBillingEmail webCommitSignoffRequired } }`).
		want(t, `{"organization":{"organizationBillingEmail":"billing@acme.test","webCommitSignoffRequired":false}}`)
	f.ask("alice", `{ organization(login: "acme") { organizationBillingEmail } }`).want(t, `{"organization":{"organizationBillingEmail":null}}`)
}
