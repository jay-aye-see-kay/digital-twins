package world

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// The code-owners story (card 196): a repository whose CODEOWNERS file routes
// reviews and whose main asks for a code owner's
// (docs/base-world.md#code-owners).
const (
	StoryCodeOwners = "code-owners"

	RepoCheckout = Org + "/checkout" // public
)

// acme/checkout's pull requests, all alice's, by the state each shows.
const (
	CheckoutWaiting  = 1 // a user and a team asked, nobody has reviewed
	CheckoutApproved = 2 // the team's bob approved: it can merge
	CheckoutLate     = 3 // bob approved, then a push brought in dana's file
	CheckoutDraft    = 4 // a draft of dana's file: nobody is asked
	CheckoutOwn      = 5 // only alice owns its file, so bob's approval isn't enough
)

// CheckoutOwners is acme/checkout's CODEOWNERS file. Nobody is called zoe.
const CheckoutOwners = `# Who reviews what: the last line that matches a file wins.
*           @acme/engineering
/payments/  @dana @zoe
/docs/      @alice
`

func tellCodeOwners(w *story.World) {
	w.At(time.Date(2025, time.December, 8, 9, 0, 0, 0, time.UTC))
	checkout := storyRepo(w, "checkout", "Reviews routed by a CODEOWNERS file")
	// An owner needs write: dana's own, and the team's.
	w.Do(Owner, orgdomain.CollaboratorAdded{Repo: RepoCheckout, User: Dana, Permission: orgdomain.Write})
	w.Do(Owner, orgdomain.TeamRepoAdded{Org: Org, Team: TeamEng, Repo: RepoCheckout, Permission: orgdomain.Write})
	checkout.By(Owner).Branch("main").Push(story.Commit("Start the checkout").
		File(".github/CODEOWNERS", CheckoutOwners).
		File("cart.go", "package checkout\n").
		File("payments/charge.go", "package payments\n").
		File("docs/refunds.md", "# Refunds\n"))
	checkout.By(Owner).Protect("main", prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, CodeOwners: true}})

	w.At(time.Date(2025, time.December, 9, 9, 0, 0, 0, time.UTC))
	open := func(branch, title string, commit *story.CommitSpec) *story.PR {
		w.Wait(time.Hour)
		checkout.By(Alice).Branch(branch).From("main").Push(commit)
		return checkout.OpenPR(Alice, title).Head(branch)
	}
	open("currency", "Charge in the shopper's currency", story.Commit("Charge in the shopper's currency").
		File("currency.go", "package checkout\n").
		File("payments/charge.go", "package payments\n\n// Charge takes a currency.\n")).Number()

	approved := open("empty-cart", "Empty the cart", story.Commit("Empty the cart").
		File("cart.go", "package checkout\n\n// Empty empties the cart.\n"))
	approved.Number()
	approved.By(Bob).Approve("Ship it.")

	late := open("refunds", "Refund an order", story.Commit("Refund an order").File("refund.go", "package checkout\n"))
	late.Number()
	late.By(Bob).Approve("Looks right.")
	checkout.By(Alice).Branch("refunds").Push(story.Commit("Pay the refund").File("payments/refund.go", "package payments\n"))

	open("split", "Split a payment", story.Commit("Split a payment").File("payments/split.go", "package payments\n")).AsDraft().Number()

	own := open("explain-refunds", "Explain refunds", story.Commit("Explain refunds").File("docs/refunds.md", "# Refunds\n\nWithin 30 days.\n"))
	own.Number()
	own.By(Bob).Approve("Clear.")
}
