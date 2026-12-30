package story_test

import (
	"fmt"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// acmeWithAPI is acme with an auto-initialised acme/api, alice and bob with
// write, and carol a member with only base read.
func acmeWithAPI() *story.World {
	w := story.New(t0())
	w.User("alice")
	w.User("bob")
	w.User("carol")
	acme := w.Org("acme", "alice")
	acme.Member("bob")
	acme.Member("carol")
	acme.Repo("api").AutoInit().
		Collaborator("alice", orgdomain.Write).
		Collaborator("bob", orgdomain.Write)
	return w
}

// A pull request is told from the branch that holds its commits. Commits carry
// the content of the files they change, because the changed files, the
// patches and where review comments sit are derived from it. Everything is
// checked, as for the organisation domain: a review on a line that isn't in the diff, or an
// approval by the author, fails the story.
func ExampleRepo_pullRequest() {
	w := acmeWithAPI()
	api := w.Repo("acme/api").By("alice")
	api.Branch("feature").From("main").Push(
		story.Commit("Add a greeting").File("greet.go", "package main\n\nfunc greet() string {\n\treturn \"hi\"\n}\n"),
	)
	pr := api.OpenPR("alice", "Add a greeting").Head("feature").Body("Says hi.")
	fmt.Println("opened as #" + strconv.Itoa(pr.Number()))

	review := pr.By("bob").RequestChanges("Say hello.", story.Inline("greet.go", 4, "hello, please"))
	pr.By("alice").Reply(review.Comment(0), "Done.")
	pr.By("alice").Resolve(review.Comment(0))
	pr.By("bob").Approve("Thanks.")
	pr.By("bob").React(prdomain.Hooray)
	pr.By("bob").Merge(gitmodel.Squash)
	show(w)
	fmt.Println(w.Err())
	// Output:
	// opened as #1
	// 1 09:00:00 alice user_created
	// 2 09:00:01 bob user_created
	// 3 09:00:02 carol user_created
	// 4 09:00:03 alice org_created
	// 5 09:00:04 alice member_invited
	// 6 09:00:05 bob invitation_accepted
	// 7 09:00:06 alice member_invited
	// 8 09:00:07 carol invitation_accepted
	// 9 09:00:08 alice repo_created
	// 10 09:00:09 alice collaborator_added
	// 11 09:00:10 alice collaborator_added
	// 12 09:00:11 alice commits_pushed
	// 13 09:00:12 alice pr_opened
	// 14 09:00:13 bob review_submitted
	// 15 09:00:14 alice review_submitted
	// 16 09:00:15 alice review_thread_resolved
	// 17 09:00:16 bob review_submitted
	// 18 09:00:17 bob reaction_added
	// 19 09:00:18 bob pr_merged
	// <nil>
}
