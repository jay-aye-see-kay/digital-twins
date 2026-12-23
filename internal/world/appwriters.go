package world

import (
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/appkey"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// The app-writers story (card 151): GitHub Apps that automate pull requests.
// Gate is the one to test; each other App differs from it in one way.
// docs/base-world.md has the cast. It issues no tokens: a test makes them as a consumer does, with the
// App's JWT (internal/github/apptest).
const (
	StoryAppWriters = "app-writers"

	Gate    = "gate"    // the pull request writer: can't push
	Critic  = "critic"  // Gate's grants, another actor
	Mender  = "mender"  // Gate's grants and contents:write
	Watcher = "watcher" // reads what Gate reads, writes nothing

	RepoShop  = Org + "/shop"  // private, in every App's selection
	RepoSite  = Org + "/site"  // public, in none
	RepoVault = Org + "/vault" // private, in none

	// OtherOrg is frank's organisation, where Gate alone is installed too.
	OtherOrg   = "globex"
	RepoPortal = OtherOrg + "/portal" // private

	ShopPull  = 1 // acme/shop's open pull request, alice's
	ShopIssue = 2 // acme/shop's plain issue
)

// A WriterApp is one of the app-writers story's Apps, as registered and as
// installed.
type WriterApp struct {
	Slug        string
	Permissions map[string]string
	// Public lets the App be installed on an organisation that isn't its
	// owner.
	Public bool
}

// WriterApps are the app-writers story's Apps, in the order they are
// registered. Each is installed on acme for RepoShop and RepoAPI only.
func WriterApps() []WriterApp {
	grants := func(checks, contents, pulls string) map[string]string {
		return map[string]string{checksGrant: checks, contentsGrant: contents, metadata: read, pullsGrant: pulls}
	}
	return []WriterApp{
		{Slug: Gate, Permissions: grants(write, read, write), Public: true},
		{Slug: Critic, Permissions: grants(write, read, write)},
		{Slug: Mender, Permissions: grants(write, write, write)},
		{Slug: Watcher, Permissions: grants(read, read, read)},
	}
}

// WriterClientID is the client ID a writer App is registered with, which its
// JWTs name as their issuer. Its key is appkey.For(slug).
func WriterClientID(slug string) string { return "fake-client-" + slug }

const shopPriceGo = `package shop

// Price is what a basket of n items costs, in cents.
func Price(n, each int) int {
	return n * each
}
`

const shopPriceTestGo = `package shop

import "testing"

func TestTenItemsAreDiscounted(t *testing.T) {
	if got := Price(10, 100); got != 900 {
		t.Errorf("Price(10, 100) = %d, want 900", got)
	}
}
`

// app-writers: alice opens acme/shop#1 from bulk-discount into main, changing
// one file and adding another. release left main a commit ago, so moving the
// pull request onto it adds that commit's file to the diff and leaves the head. The people around it
// each stand differently to acme/shop: bob (a member with write) is asked to
// review and hasn't, dana (base read) leaves a comment-only review with a
// thread, and dave (an outside collaborator with read) comments. No verdict
// is given and no branch has a rule, so a test starts from an undecided pull
// request; acme is on Team, so that it can give acme/shop one. acme/shop#2 is a plain issue. RepoSite, RepoVault and RepoPortal
// have an open pull request each, so a write out of an App's reach has a real
// subject.
func tellAppWriters(w *story.World) {
	w.At(time.Date(2025, time.December, 1, 9, 0, 0, 0, time.UTC))
	shop := acmeRepo(w, "shop", "The shop an App reviews", orgdomain.Private)
	w.Do(Owner, orgdomain.CollaboratorAdded{Repo: RepoShop, User: Dave, Permission: orgdomain.Read})
	openFrom(storyRepo(w, "site", "Public, outside the Apps' selection"), "copy", "index.md", "Rewrite the front page")
	openFrom(acmeRepo(w, "vault", "Private, outside the Apps' selection", orgdomain.Private), "rotate", "rotation.md", "Write down the rotation")

	globex := w.Org(OtherOrg, Frank).Name("Globex")
	globex.Repo("portal").Private().AutoInit().Describe("Private, in another organisation")
	w.Wait(time.Minute) // GitHub finishes creating it before a push
	portal := w.Repo(RepoPortal).By(Frank)
	portal.Branch("login").From("main").Push(story.Commit("Add a login page").File("login.md", "Log in\n"))
	portal.OpenPR(Frank, "Add a login page").Head("login").Number()

	w.At(time.Date(2025, time.December, 2, 9, 0, 0, 0, time.UTC))
	for _, a := range WriterApps() {
		tellWriterApp(w, a)
	}

	w.At(time.Date(2025, time.December, 3, 9, 0, 0, 0, time.UTC))
	shop.By(Alice).Branch("main").Push(story.Commit("Price a basket").File("price.go", shopPriceGo))
	shop.By(Alice).Branch("release").From("main").Push(story.Commit("Prepare 1.0").File("VERSION", "1.0.0\n"))
	shop.By(Alice).Branch("main").Push(story.Commit("Start a changelog").File("CHANGELOG.md", "# Changes\n"))
	const discount = "\tif n >= 10 {\n\t\treturn n * each * 9 / 10\n\t}\n"
	price := strings.Replace(shopPriceGo, "\treturn n * each\n", discount+"\treturn n * each\n", 1)
	shop.By(Alice).Branch("bulk-discount").From("main").Push(
		story.Commit("Discount ten items or more").File("price.go", price).File("price_test.go", shopPriceTestGo))
	pr := shop.OpenPR(Alice, "Discount bulk orders").Head("bulk-discount").Body("Ten items or more are 10% off.")
	pr.RequestReview(Bob)
	pr.By(Dana).ReviewComment("One question.", story.Inline("price.go", lineOf(price, "9 / 10"), "Does this round down?"))
	pr.By(Dave).Comment("Billing will want to know about this.")
	shop.OpenIssue(Dana, "Say what currency prices are in").Number()

	// A private repository has branch protection on a paid plan only. Last, so
	// that no other event's sequence moves.
	w.Do(orgdomain.HarnessActor, orgdomain.OrgPlanSet{Org: Org, Name: "team", Space: 976562499, PrivateRepos: 10000, Seats: 10})
}

// tellWriterApp registers a writer App and installs it on acme for RepoShop
// and RepoAPI, and a public one on every repository of OtherOrg too.
func tellWriterApp(w *story.World, a WriterApp) {
	w.Do(Owner, orgdomain.AppRegistered{
		Slug: a.Slug, Name: strings.ToUpper(a.Slug[:1]) + a.Slug[1:], Owner: Org,
		Description: "A synthetic App for tests", ClientID: WriterClientID(a.Slug), URL: "https://acme.test/" + a.Slug,
		PublicKey: appkey.PublicPEM(appkey.For(a.Slug)), Permissions: a.Permissions, Public: a.Public,
	})
	w.Do(Owner, orgdomain.AppInstalled{
		App: a.Slug, Org: Org, Selection: orgdomain.SelectionSelected,
		Repos: []string{"shop", "api"}, Permissions: a.Permissions,
	})
	if a.Public {
		w.Do(Frank, orgdomain.AppInstalled{App: a.Slug, Org: OtherOrg, Selection: orgdomain.SelectionAll, Permissions: a.Permissions})
	}
}
