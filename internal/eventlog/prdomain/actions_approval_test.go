package prdomain_test

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// TestForkApprovalPolicy (card 383): whose pull requests from forks wait for approval is
// the repository's policy, else its organisation's. By default somebody who has had a pull
// request merged doesn't wait; with all_external_contributors they do, as "all users that
// are not a member or owner of this repository"; a member never does. Documented:
// https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/enabling-features-for-your-repository/managing-github-actions-settings-for-a-repository
func TestForkApprovalPolicy(t *testing.T) {
	t.Parallel()
	s := startWorld(t, workflowText("pull_request"))
	s.Do("dave", orgdomain.RepoForked{Source: "acme/api", Owner: "dave", Name: "api"})
	fork := s.Repo("dave/api").By("dave")
	n := 0
	open := func(what string, want ...string) {
		t.Helper()
		n++
		branch := string("abcdefgh"[n])
		fork.Branch(branch).From("main").Push(story.Commit(what).File(branch+".go", what))
		s.mark()
		s.Do("dave", prdomain.PROpened{Repo: "acme/api", Title: what, Base: "main", Head: branch, HeadRepo: "dave/api"})
		s.want(what, want...)
	}
	const waits = "!a.yml pull_request opened: approval-needed"
	open("a first contribution", waits)
	s.Do("bob", prdomain.PRMerged{Repo: "acme/api", Number: 1, Method: gitmodel.Squash})
	open("known by now", "a.yml pull_request dave c: known by now")
	s.Do("alice", orgdomain.ActionsSettingsChanged{Org: "acme", ForkApproval: new(orgdomain.ApproveAllExternal)})
	open("the organisation has all wait", waits)
	s.Do("alice", orgdomain.ActionsSettingsChanged{Repo: "acme/api", ForkApproval: new(orgdomain.ApproveFirstTime)})
	open("the repository's own policy holds", "a.yml pull_request dave e: the repository's own policy holds")
	s.Do("alice", orgdomain.ActionsSettingsChanged{Repo: "acme/api", ForkApproval: new(orgdomain.ApproveAllExternal)})
	open("the repository has all wait", waits)
	// A member's pull request from a fork never waits.
	s.Do("alice", orgdomain.MemberInvited{Org: "acme", Invitee: "dave", Role: orgdomain.RoleMember})
	s.Do("dave", orgdomain.InvitationAccepted{Org: "acme", Invitee: "dave"})
	open("a member", "a.yml pull_request dave g: a member")
}
