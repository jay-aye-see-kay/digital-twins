package world

import (
	"fmt"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/appkey"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// The app-reviewer story (card 181): an App driven by its webhook, reviewing
// one private repository's pull requests (docs/base-world.md#app-reviewer).
// Its client ID is WriterClientID(Reviewer) and its key appkey.For(Reviewer),
// so internal/github/apptest signs as it.
const (
	StoryAppReviewer = "app-reviewer"

	Reviewer = "reviewer"

	RepoLedger = Org + "/ledger" // private, the App's one repository

	LedgerPull = 1 // acme/ledger's open pull request, alice's

	// ReviewerHookURL is where the committed seed's webhook points: loopback,
	// so nothing leaves the machine. AppReviewer takes another.
	ReviewerHookURL = "http://127.0.0.1:8181/webhook"
	// ReviewerHookSecret is its webhook's secret, which signs its deliveries.
	ReviewerHookSecret = "fake-webhook-secret" //nolint:gosec // G101: a synthetic secret
)

// ReviewerPermissions are what the reviewer App asks for and is installed with.
func ReviewerPermissions() map[string]string {
	return map[string]string{checksGrant: write, contentsGrant: write, "issues": read, metadata: read, pullsGrant: write}
}

// AppReviewer is the base world and the app-reviewer story, its webhook
// pointing at hookURL: a test's own listener, whose port it learns as it
// starts. World.JSONL is its seed.
func AppReviewer(hookURL string) (*story.World, error) {
	w := Base()
	tellAppReviewerTo(w, hookURL)
	if err := w.Err(); err != nil {
		return nil, fmt.Errorf("tell %s: %w", StoryAppReviewer, err)
	}
	return w, nil
}

func tellAppReviewer(w *story.World) { tellAppReviewerTo(w, ReviewerHookURL) }

const ledgerBalanceGo = `package ledger

// Balance is the sum of the entries, in cents.
func Balance(entries []int) int {
	total := 0
	for _, e := range entries {
		total += e
	}
	return total
}
`

// app-reviewer: alice opens acme/ledger#1 from skip-voided into main. She and
// bob have write, and nobody has reviewed. The App is registered and
// installed before the pull request is opened, on this repository alone, and
// subscribed to every event its permissions let it have.
func tellAppReviewerTo(w *story.World, hookURL string) {
	w.At(time.Date(2025, time.December, 4, 9, 0, 0, 0, time.UTC))
	ledger := acmeRepo(w, "ledger", "The ledger a webhook-driven App reviews", orgdomain.Private)
	ledger.By(Alice).Branch("main").Push(story.Commit("Sum the entries").File("balance.go", ledgerBalanceGo))

	w.At(time.Date(2025, time.December, 5, 9, 0, 0, 0, time.UTC))
	permissions := ReviewerPermissions()
	w.Do(Owner, orgdomain.AppRegistered{
		Slug: Reviewer, Name: "Reviewer", Owner: Org, Description: "A synthetic App for tests",
		ClientID: WriterClientID(Reviewer), URL: "https://acme.test/" + Reviewer,
		PublicKey: appkey.PublicPEM(appkey.For(Reviewer)), Permissions: permissions,
		Webhook: &orgdomain.AppWebhook{URL: hookURL, ContentType: orgdomain.HookJSON, Secret: ReviewerHookSecret},
		Events:  orgdomain.SubscribableEvents(permissions),
	})
	w.Do(Owner, orgdomain.AppInstalled{
		App: Reviewer, Org: Org, Selection: orgdomain.SelectionSelected, Repos: []string{"ledger"}, Permissions: permissions,
	})

	w.At(time.Date(2025, time.December, 6, 9, 0, 0, 0, time.UTC))
	voided := strings.Replace(ledgerBalanceGo, "\t\ttotal += e\n", "\t\tif e == 0 {\n\t\t\tcontinue\n\t\t}\n\t\ttotal += e\n", 1)
	ledger.By(Alice).Branch("skip-voided").From("main").Push(story.Commit("Skip voided entries").File("balance.go", voided))
	ledger.OpenPR(Alice, "Skip voided entries").Head("skip-voided").Body("A voided entry is zero.").Number()

	// A private repository has branch protection on a paid plan only. Last, so
	// that no other event's sequence moves.
	w.Do(orgdomain.HarnessActor, orgdomain.OrgPlanSet{Org: Org, Name: "team", Space: 976562499, PrivateRepos: 10000, Seats: 10})
}
