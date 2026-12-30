package lab

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// The repositories new-repos creates (and deletes).
const (
	CapEmpty = Org + "/cap-empty-20261202t040356z"
	CapInit  = Org + "/cap-init-20261202t040356z"
)

// newRepos is captures/20261202T040356Z-new-repos: admin creates a public
// empty repository and a private auto_init one, pushes a first commit to the
// empty one, opens an issue in the other with two labels and deletes the
// labels, then deletes both repositories. GitHub gives each its default
// labels, as the twin does. Issue #1 is a plain issue (card 089), opened at
// its created_at (04:04:45) with the labels the POST sent, in its order.
func newRepos() []act {
	return []act{
		// At the 201's Date, where the replay sends the create (card 072);
		// GitHub's created_at was 3 s earlier.
		{dec2(4, 3, 59), func(w *story.World) {
			w.Do(Admin, orgdomain.RepoCreated{Owner: Org, Name: "cap-empty-20261202t040356z", Visibility: orgdomain.Public})
		}},
		// Private on GitHub Free: no wiki (has_wiki false), which the
		// state derives from the plan.
		{dec2(4, 4, 9), func(w *story.World) {
			w.Do(Admin, orgdomain.RepoCreated{Owner: Org, Name: "cap-init-20261202t040356z", Visibility: orgdomain.Private, AutoInit: true})
		}},
		{dec2(4, 4, 37), func(w *story.World) {
			contentsPush(w, CapEmpty, Admin, "main", "", "First", "README.md", "hi\n", dec2(4, 4, 36))
		}},
		{dec2(4, 4, 44), func(w *story.World) { w.Repo(CapInit).By(Admin).Label("capture", "123456", "A capture label") }},
		{dec2(4, 4, 45), func(w *story.World) {
			w.Repo(CapInit).By(Admin).OpenIssue(Admin, "Capture: labelled").WithLabels("capture", "bug").Number()
		}},
		{dec2(4, 4, 48), func(w *story.World) { w.Repo(CapInit).By(Admin).DeleteLabel("capture") }},
		{dec2(4, 4, 50), func(w *story.World) { w.Repo(CapInit).By(Admin).DeleteLabel("bug") }},
		{dec2(4, 4, 53), func(w *story.World) { w.Repo(CapEmpty).By(Admin).Delete() }},
		{dec2(4, 4, 54), func(w *story.World) { w.Repo(CapInit).By(Admin).Delete() }},
	}
}
