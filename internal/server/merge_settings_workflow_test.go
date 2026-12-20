package server

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerFollowsSquashOnlyPolicy is an ordinary client workflow over the
// real HTTP server (not a fidelity recording): owen makes acme/api
// squash-only, with the pull request's title and description as the squash
// commit's, through octokit's repos.update. A merge bot reads the policy
// from GraphQL (mergeCommitAllowed, squashMergeAllowed, rebaseMergeAllowed)
// and the text it would write (viewerMergeHeadlineText and
// viewerMergeBodyText), finds a merge commit refused (405) with nothing
// changed, and squashes #7: the squash commit has one parent and the text
// the bot was shown.
//
// Sources: "Update a repository" (allow_merge_commit, allow_squash_merge,
// allow_rebase_merge, squash_merge_commit_title and _message),
// https://docs.github.com/en/rest/repos/repos?apiVersion=2022-11-28#update-a-repository;
// "Merge a pull request" (405),
// https://docs.github.com/en/rest/pulls/pulls?apiVersion=2022-11-28#merge-a-pull-request;
// Repository.squashMergeAllowed and PullRequest.viewerMergeHeadlineText,
// https://docs.github.com/en/graphql/reference/objects#pullrequest.
// The 405's words and the squash text's " (#7)" are believed, not captured.
func TestConsumerFollowsSquashOnlyPolicy(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	owen, bob := alice, alice
	owen.token, bob.token = world.Token(world.Owner), world.Token(world.Bob)

	repo := owen.object(owen.do(http.MethodPatch, "/repos/acme/api", `{"allow_merge_commit":false,"allow_rebase_merge":false,
		"squash_merge_commit_title":"PR_TITLE","squash_merge_commit_message":"PR_BODY"}`), http.StatusOK)
	if repo["allow_merge_commit"] != false || repo["allow_rebase_merge"] != false || repo["allow_squash_merge"] != true {
		t.Fatalf("the policy: %v", repo)
	}
	var data struct {
		Repository struct {
			MergeCommitAllowed, SquashMergeAllowed, RebaseMergeAllowed bool
			PullRequest                                                struct {
				Title, Body                                  string
				ViewerMergeHeadlineText, ViewerMergeBodyText string
			}
		}
	}
	alice.graphql(`{ repository(owner:"acme",name:"api") { mergeCommitAllowed squashMergeAllowed rebaseMergeAllowed
		pullRequest(number:7) { title body viewerMergeHeadlineText(mergeType: SQUASH) viewerMergeBodyText(mergeType: SQUASH) } } }`, &data)
	r, p := data.Repository, data.Repository.PullRequest
	if r.MergeCommitAllowed || !r.SquashMergeAllowed || r.RebaseMergeAllowed || p.ViewerMergeHeadlineText != p.Title+" (#7)" || p.ViewerMergeBodyText != p.Body {
		t.Fatalf("the policy in GraphQL: %+v", data)
	}

	bob.object(bob.do(http.MethodPost, pull7+"/reviews", `{"event":"APPROVE"}`), http.StatusOK)
	refused := alice.object(alice.do(http.MethodPut, pull7+"/merge", `{"merge_method":"merge"}`), http.StatusMethodNotAllowed)
	if refused["message"] != "Merge commits are not allowed on this repository." {
		t.Errorf("the merge commit's refusal: %v", refused)
	}
	if pr := alice.object(alice.do(http.MethodGet, pull7, ""), http.StatusOK); pr["merged"] != false {
		t.Fatalf("#7 after the refusal: %v", pr["merged"])
	}

	merged := alice.object(alice.do(http.MethodPut, pull7+"/merge", `{"merge_method":"squash"}`), http.StatusOK)
	sha, _ := merged["sha"].(string)
	c := alice.object(alice.do(http.MethodGet, "/repos/acme/api/git/commits/"+sha, ""), http.StatusOK)
	if parents, _ := c["parents"].([]any); c["message"] != p.ViewerMergeHeadlineText+"\n\n"+p.ViewerMergeBodyText || len(parents) != 1 {
		t.Errorf("the squash commit: message %q, parents %v", c["message"], c["parents"])
	}
}

// TestConsumerMergesDeletingHeadBranch is an ordinary client workflow over
// the real HTTP server (not a fidelity recording): owen turns on
// delete_branch_on_merge for acme/api through octokit's repos.update; a
// merge bot reads it from GraphQL (deleteBranchOnMerge), bob approves #7,
// and alice merges it over REST. The head branch is gone from the branches
// API, and GraphQL shows #7 merged with no headRef and, last on its
// timeline, a HeadRefDeletedEvent by alice.
//
// Sources: "Update a repository" (delete_branch_on_merge),
// https://docs.github.com/en/rest/repos/repos?apiVersion=2022-11-28#update-a-repository;
// "Managing the automatic deletion of branches",
// https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/configuring-pull-request-merges/managing-the-automatic-deletion-of-branches;
// HeadRefDeletedEvent, https://docs.github.com/en/graphql/reference/objects#headrefdeletedevent.
// The deletion's actor (the merger) and its place after the merge are
// believed, not captured.
func TestConsumerMergesDeletingHeadBranch(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	owen, bob := alice, alice
	owen.token, bob.token = world.Token(world.Owner), world.Token(world.Bob)

	if repo := owen.object(owen.do(http.MethodPatch, "/repos/acme/api", `{"delete_branch_on_merge":true}`), http.StatusOK); repo["delete_branch_on_merge"] != true {
		t.Fatalf("the setting: %v", repo["delete_branch_on_merge"])
	}
	var setting struct {
		Repository struct {
			DeleteBranchOnMerge bool
			PullRequest         struct{ HeadRefName string }
		}
	}
	alice.graphql(`{ repository(owner:"acme",name:"api") { deleteBranchOnMerge pullRequest(number:7) { headRefName } } }`, &setting)
	branch := setting.Repository.PullRequest.HeadRefName
	if !setting.Repository.DeleteBranchOnMerge || branch == "" {
		t.Fatalf("the setting in GraphQL: %+v", setting)
	}

	bob.object(bob.do(http.MethodPost, pull7+"/reviews", `{"event":"APPROVE"}`), http.StatusOK)
	alice.object(alice.do(http.MethodPut, pull7+"/merge", `{}`), http.StatusOK)
	if res := alice.do(http.MethodGet, "/repos/acme/api/branches/"+branch, ""); res.status != http.StatusNotFound {
		t.Errorf("the head branch after the merge: %d", res.status)
	}
	var data struct {
		Repository struct {
			PullRequest struct {
				Merged        bool
				HeadRef       *struct{ Name string }
				TimelineItems struct {
					Nodes []struct {
						Typename    string `json:"__typename"`
						Actor       struct{ Login string }
						HeadRefName string
					}
				}
			}
		}
	}
	alice.graphql(`{ repository(owner:"acme",name:"api") { pullRequest(number:7) { merged headRef { name }
		timelineItems(last: 1) { nodes { __typename ... on HeadRefDeletedEvent { actor { login } headRefName } } } } } }`, &data)
	p := data.Repository.PullRequest
	if !p.Merged || p.HeadRef != nil || len(p.TimelineItems.Nodes) != 1 {
		t.Fatalf("#7 after the merge: %+v", p)
	}
	if n := p.TimelineItems.Nodes[0]; n.Typename != "HeadRefDeletedEvent" || n.Actor.Login != world.Alice || n.HeadRefName != branch {
		t.Errorf("the last timeline item: %+v", n)
	}
}

// mergeStackBottom makes a two-pull-request stack in acme/api, turns on
// delete_branch_on_merge and merges the bottom over GraphQL as alice. It
// returns alice's client and the top pull request.
func mergeStackBottom(t *testing.T) (lifecycleClient, map[string]any) {
	t.Helper()
	alice := newLifecycleClient(t)
	owen, bob := alice, alice
	owen.token, bob.token = world.Token(world.Owner), world.Token(world.Bob)

	alice.pushBranch("stack-base")
	base := alice.object(alice.do(http.MethodGet, "/repos/acme/api/git/ref/heads/stack-base", ""), http.StatusOK)
	alice.object(alice.do(http.MethodPost, "/repos/acme/api/git/refs", `{"ref":"refs/heads/stack-top","sha":"`+fmt.Sprint(asObject(base["object"])["sha"])+`"}`), http.StatusCreated)
	alice.object(alice.do(http.MethodPut, "/repos/acme/api/contents/top.txt", `{"message":"Add top.txt","content":"dG9wCg==","branch":"stack-top"}`), http.StatusCreated)
	bottom := alice.object(alice.do(http.MethodPost, "/repos/acme/api/pulls", `{"title":"The bottom of the stack","head":"stack-base","base":"main"}`), http.StatusCreated)
	top := alice.object(alice.do(http.MethodPost, "/repos/acme/api/pulls", `{"title":"The top of the stack","head":"stack-top","base":"stack-base"}`), http.StatusCreated)
	owen.object(owen.do(http.MethodPatch, "/repos/acme/api", `{"delete_branch_on_merge":true}`), http.StatusOK)
	bob.object(bob.do(http.MethodPost, fmt.Sprintf("/repos/acme/api/pulls/%v/reviews", bottom["number"]), `{"event":"APPROVE"}`), http.StatusOK)

	var pr struct {
		Repository struct{ PullRequest struct{ ID string } }
	}
	alice.graphql(fmt.Sprintf(`{ repository(owner:"acme",name:"api") { pullRequest(number:%v) { id } } }`, bottom["number"]), &pr)
	var merged struct {
		MergePullRequest struct{ PullRequest struct{ Merged bool } }
	}
	alice.graphql(fmt.Sprintf(`mutation { mergePullRequest(input: {pullRequestId: %q}) { pullRequest { merged } } }`, pr.Repository.PullRequest.ID), &merged)
	if !merged.MergePullRequest.PullRequest.Merged {
		t.Fatalf("the merge: %+v", merged)
	}
	return alice, top
}

// TestConsumerMergesStackedPullRequestBase is an ordinary client workflow
// over the real HTTP server (not a fidelity recording), as a stack of pull
// requests lands bottom first: alice opens stack-base into main and
// stack-top into stack-base over REST, owen turns on delete_branch_on_merge,
// bob approves the bottom and alice merges it with GraphQL's
// mergePullRequest. stack-base is gone, and the top now reads main as its
// base over both APIs, with only its own commit and file (the bottom's are
// in main now), and an
// automatic_base_change_succeeded by alice on its REST timeline and an
// AutomaticBaseChangeSucceededEvent last on its GraphQL one.
//
// Sources: "Managing the automatic deletion of branches" (open pull requests
// based on the deleted head branch are retargeted to the merged pull
// request's base),
// https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/configuring-pull-request-merges/managing-the-automatic-deletion-of-branches;
// AutomaticBaseChangeSucceededEvent,
// https://docs.github.com/en/graphql/reference/objects#automaticbasechangesucceededevent.
// The event's actor (the merger), its time and the retargeted pull
// request's updatedAt bump are believed, not captured.
func TestConsumerMergesStackedPullRequestBase(t *testing.T) {
	t.Parallel()
	alice, top := mergeStackBottom(t)
	if res := alice.do(http.MethodGet, "/repos/acme/api/branches/stack-base", ""); res.status != http.StatusNotFound {
		t.Errorf("stack-base after the merge: %d", res.status)
	}

	pull := fmt.Sprintf("/repos/acme/api/pulls/%v", top["number"])
	got := alice.object(alice.do(http.MethodGet, pull, ""), http.StatusOK)
	if asObject(got["base"])["ref"] != "main" || fmt.Sprint(got["commits"]) != "1" || fmt.Sprint(got["changed_files"]) != "1" {
		t.Errorf("the top after the merge: base %v, commits %v, changed_files %v", asObject(got["base"])["ref"], got["commits"], got["changed_files"])
	}
	changes := 0
	for _, it := range alice.list(alice.do(http.MethodGet, fmt.Sprintf("/repos/acme/api/issues/%v/timeline", top["number"]), "")) {
		if it["event"] == "automatic_base_change_succeeded" && asObject(it["actor"])["login"] == world.Alice {
			changes++
		}
	}
	if changes != 1 {
		t.Errorf("the REST timeline has %d automatic_base_change_succeeded by alice, want 1", changes)
	}
	var data struct {
		Repository struct {
			PullRequest struct {
				BaseRefName   string
				TimelineItems struct {
					Nodes []struct {
						Typename         string `json:"__typename"`
						Actor            struct{ Login string }
						OldBase, NewBase string
					}
				}
			}
		}
	}
	alice.graphql(fmt.Sprintf(`{ repository(owner:"acme",name:"api") { pullRequest(number:%v) { baseRefName
		timelineItems(last: 1) { nodes { __typename ... on AutomaticBaseChangeSucceededEvent { actor { login } oldBase newBase } } } } } }`, top["number"]), &data)
	p := data.Repository.PullRequest
	if p.BaseRefName != "main" || len(p.TimelineItems.Nodes) != 1 {
		t.Fatalf("the top in GraphQL: %+v", p)
	}
	if n := p.TimelineItems.Nodes[0]; n.Typename != "AutomaticBaseChangeSucceededEvent" || n.Actor.Login != world.Alice || n.OldBase != "stack-base" || n.NewBase != "main" {
		t.Errorf("the last timeline item: %+v", n)
	}
}
