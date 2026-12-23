package world

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// tellPulls adds the pull requests to the base world, and three plain issues
// among the last of them (issues.go): twenty pull requests across
// five repositories, from 2025-04-16 to 2025-06-03, in the order things
// happen (the log never goes back in time). docs/base-world.md has the cast,
// so later cards can say "acme/api#5". Each pull request has a purpose; where
// one exists to exercise a rule, the doc says which.
//
// The files are small and real-looking, so patches and review comments read
// like a project. A pull request's story only touches files nothing else
// merged in parallel changes, because the twin merges without detecting
// conflicts ("head wins"), and each merged pull request is built on the main
// it will merge into.
func tellPulls(w *story.World) {
	p := &pulls{w: w, routes: scaffoldRoutes, readme: scaffoldReadme}
	p.apiSetup()
	p.api1()
	p.api2()
	p.api3()
	p.api4()
	p.api3Dana()
	p.api5()
	p.api6()
	p.ops1()
	p.api7()
	p.billingScaffold()
	p.api8()
	p.billing1()
	p.api9()
	p.billing2()
	p.api9Merge()
	p.api10()
	p.ops2()
	p.api11()
	p.api12()
	p.apiIssue13()
	p.late()
	p.apiIssue14()
	p.ops3()
	p.opsIssue4()
	p.dotfiles()
	p.notes()
}

// pulls is the story being told: the world, and what later steps need from
// earlier ones (main's files in acme/api, the milestones, the handles of the
// pull requests that are touched again).
type pulls struct {
	w        *story.World
	v10, v11 *story.Milestone
	// routes and readme are main's files in acme/api as the next story finds
	// them, updated when a pull request that changes one merges. routes9 is
	// routes once api#9 merges.
	routes, readme, routes9 string
	pr1, pr3, pr9           *story.PR
	issue13                 *story.Issue
}

func (p *pulls) repo(name, actor string) *story.RepoRef { return p.w.Repo(name).By(actor) }
func (p *pulls) api(actor string) *story.RepoRef        { return p.repo(RepoAPI, actor) }
func (p *pulls) ops(actor string) *story.RepoRef        { return p.repo(RepoOps, actor) }

// billing is dave's: the only one who writes in acme/billing.
func (p *pulls) billing() *story.RepoRef { return p.repo(RepoBilling, Dave) }

// hour moves the story to a time in 2025.
func (p *pulls) hour(month time.Month, day, h, m int) { p.w.At(date(month, day, h, m)) }

// open settles a pull request at the current time, so the next step comes after it.
func (p *pulls) open(pr *story.PR) *story.PR {
	pr.Number()
	return pr
}

// aliceID is her database ID: her user_created event's sequence.
const aliceID = 4

// acme/api gets labels, milestones, a review rule and a scaffold pushed
// straight to main. "bug" is one of GitHub's default labels, which every new
// repository has.
func (p *pulls) apiSetup() {
	// ---- 2025-04-16: acme/api gets labels, milestones, a review rule and a scaffold.
	p.hour(time.April, 16, 10, 0)
	p.api(Alice).
		Label("feature", "a2eeef", "New feature or request").
		Label("docs", "0075ca", "Improvements or additions to documentation").
		Label("wip", "fbca04", "Work in progress").
		Label("release", "5319e7", "")
	p.v10 = p.api(Alice).Milestone("v1.0")
	p.v11 = p.api(Alice).Milestone("v1.1")
	p.api(Owner).RequireReviews("main", 1, true)

	p.hour(time.April, 16, 10, 15)
	// The rule sends alice to a pull request, so owen, an admin, pushes her
	// commit.
	p.api(Owner).Branch("main").Push(story.Commit("Scaffold the API").AuthoredBy(Alice, gitmodel.NoReplyEmail(aliceID, Alice)).
		File("paginate.go", scaffoldPaginate).File("config.go", scaffoldConfig).
		File("handlers.go", scaffoldHandlers).File("routes.go", scaffoldRoutes).File("README.md", scaffoldReadme))
}

// api#1 is a small feature, approved with a comment and merged with a merge commit.
func (p *pulls) api1() {
	// api#1: a small feature, approved with a comment, merged with a merge
	// commit, its branch deleted. Later, someone comments on it after the merge.
	p.routes = replace(p.routes, "\tmux.HandleFunc(\"/v1/users\", ListUsers)\n", "\tmux.HandleFunc(\"/healthz\", Health)\n\tmux.HandleFunc(\"/v1/users\", ListUsers)\n")
	p.hour(time.April, 16, 11, 5)
	p.api(Alice).Branch("health-check").From("main").Push(
		story.Commit("Add a health handler").File("health.go", healthGo),
		story.Commit("Route /healthz").File("routes.go", p.routes))
	p.hour(time.April, 16, 11, 20)
	p.pr1 = p.open(p.api(Alice).OpenPR(Alice, "Add a health check endpoint").Head("health-check").
		Body("Load balancers need something to probe.\n\nAdds `/healthz`, which answers 200 and `ok`."))
	p.pr1.Label("feature").Milestone(p.v10.Number()).Assign(Alice).RequestReview(Bob)
	p.hour(time.April, 16, 14, 30)
	p.pr1.By(Bob).Approve("Nice and small.", story.Inline("health.go", lineOf(healthGo, "_, _ = w.Write"), "Good that the ignored error is explicit."))
	p.hour(time.April, 16, 14, 35)
	p.pr1.By(Bob).Merge(gitmodel.MergeCommit)
	p.pr1.By(Alice).DeleteHeadBranch()
}

// api#2 has changes requested, a reply and a resolved thread, then is approved and squash-merged.
func (p *pulls) api2() {
	// api#2: changes requested, a reply, a resolved thread, then approved and
	// squash-merged.
	paginate := replace(scaffoldPaginate, "start := page * perPage", "start := (page - 1) * perPage")
	p.hour(time.April, 17, 9, 30)
	p.api(Bob).Branch("fix-pagination").From("main").Push(
		story.Commit("Page numbers start at 1").File("paginate.go", paginate),
		story.Commit("Test the first and last page").File("paginate_test.go", paginateTest))
	p.hour(time.April, 17, 9, 40)
	pr2 := p.open(p.api(Bob).OpenPR(Bob, "Fix the pagination off-by-one").Head("fix-pagination").
		Body("Page 1 skipped the first `per_page` items.\n\nFixes the start offset and adds a test."))
	pr2.Label("bug").Milestone(p.v10.Number())
	p.hour(time.April, 17, 10, 50)
	changes := pr2.By(Alice).RequestChanges("This reads right, one question.",
		story.Inline("paginate.go", lineOf(paginate, "(page - 1)"), "What happens for page 0?"))
	p.hour(time.April, 17, 11, 30)
	pr2.By(Bob).Reply(changes.Comment(0), "It returns the items before the first page: I'll leave that to the callers.")
	p.hour(time.April, 17, 11, 35)
	pr2.By(Alice).Resolve(changes.Comment(0))
	p.hour(time.April, 17, 13, 10)
	pr2.By(Alice).Approve("Fair enough.")
	p.hour(time.April, 17, 13, 12)
	pr2.By(Alice).Merge(gitmodel.Squash)
	p.hour(time.April, 17, 13, 20)
	pr2.By(Bob).DeleteHeadBranch()
}

// api#3 is the busy one, up to the push that makes bob's approval stale.
func (p *pulls) api3() {
	// api#3: the busy one. Reviews from a member, a read-only member, a
	// stranger and the App's bot; replies, resolutions, a push that makes
	// threads outdated, an approval that a later push makes stale.
	config := configV1
	p.hour(time.April, 22, 9, 0)
	p.api(Alice).Branch("rework-config").From("main").Push(
		story.Commit("Read the configuration from a file").File("config.go", config),
		story.Commit("Test the defaults").File("config_test.go", configTest))
	p.hour(time.April, 22, 9, 15)
	p.pr3 = p.open(p.api(Alice).OpenPR(Alice, "Rework configuration loading").Head("rework-config").Body("Moves the configuration into a file named by `CONFIG`, with defaults.\n\nRefs the v1.1 plan."))
	p.pr3.Label("feature").Milestone(p.v11.Number()).Assign(Alice).RequestReview(Bob)
	p.hour(time.April, 22, 14, 0)
	first := p.pr3.By(Bob).ReviewComment("A few thoughts.",
		story.Inline("config.go", lineOf(config, "Timeout: 30"), "Should 30 be a named constant?"),
		story.Inline("config.go", lineOf(config, "return Config{}, err"), "Wrap this with the path, please."),
		story.InlineRange("config_test.go", lineOf(configTest, "cfg, err := LoadConfig()"), lineOf(configTest, "t.Errorf(\"addr"), "Compare the whole struct instead?"))
	p.hour(time.April, 22, 14, 30)
	dana := p.pr3.By(Dana).Comment("Can we keep reading `ADDR` too, for the old deployments?")
	p.hour(time.April, 22, 15, 10)
	p.pr3.By(Erin).Comment("+1, I need this for my setup.")
	p.hour(time.April, 22, 16, 0)
	p.pr3.By(AppBot).ReviewComment("", story.Inline("config.go", lineOf(config, "os.Getenv(\"CONFIG\")"), "Checked: the path is not logged."))
	p.pr3.By(AppBot).React(prdomain.Eyes)
	p.hour(time.April, 23, 9, 5)
	p.pr3.By(Alice).Reply(first.Comment(0), "Yes, next commit.")
	p.pr3.By(Alice).Reply(first.Comment(1), "Done.")
	dana.React(prdomain.ThumbsUp)
	p.pr3.By(Erin).ReactToReviewComment(first.Comment(1), prdomain.Heart)
	config = replace(config, "\"encoding/json\"\n", "\"encoding/json\"\n\t\"fmt\"\n")
	config = replace(config, "\t\treturn Config{}, err\n", "\t\treturn Config{}, fmt.Errorf(\"read %s: %w\", path, err)\n")
	config = replace(config, "// Config is the service configuration.", "const defaultTimeout = 30\n\n// Config is the service configuration.")
	config = replace(config, "Timeout: 30}", "Timeout: defaultTimeout}")
	p.hour(time.April, 23, 9, 30)
	p.api(Alice).Branch("rework-config").Push(
		story.Commit("Wrap the read error with the path").File("config.go", replace(configV1, "\t\treturn Config{}, err\n", "\t\treturn Config{}, fmt.Errorf(\"read %s: %w\", path, err)\n")),
		story.Commit("Name the default timeout").File("config.go", config))
	p.hour(time.April, 23, 9, 40)
	p.pr3.By(Alice).Resolve(first.Comment(0))
	p.hour(time.April, 23, 11, 20)
	p.pr3.By(Bob).Approve("Good now, thanks.")
	p.hour(time.April, 23, 11, 45)
	p.api(Alice).Branch("rework-config").Push(story.Commit("Read PORT as well").File("config.go", replace(config, "Addr: \":8080\"", "Addr: \":\" + os.Getenv(\"PORT\")")))
}

// api#4 is a draft that stays one.
func (p *pulls) api4() {
	// api#4: a draft that stays one.
	p.hour(time.April, 23, 15, 50)
	p.api(Bob).Branch("rate-limiting").From("main").Push(story.Commit("Sketch a token bucket").File("ratelimit.go", "package api\n\n// TODO: a token bucket per client.\ntype limiter struct{}\n"))
	p.hour(time.April, 23, 16, 0)
	pr4 := p.open(p.api(Bob).OpenPR(Bob, "WIP: Add rate limiting").Head("rate-limiting").Body("Just a sketch to talk about.").AsDraft())
	pr4.Label("wip")
}

// api3Dana is api#3 the next morning: a read-only member approves, after api#4 was opened.
func (p *pulls) api3Dana() {
	// api#3 again, the next morning: a read-only member approves (which doesn't
	// count towards the rule), after api#4 was opened, so updated order differs
	// from created order.
	p.hour(time.April, 24, 9, 30)
	p.pr3.By(Dana).Approve("Looks fine to me, though I can't merge.")
}

// api#5 is closed, not merged.
func (p *pulls) api5() {
	// api#5: closed, not merged.
	routesNoLegacy := replace(p.routes, "\tmux.HandleFunc(\"/v1/legacy\", ListUsers)\n", "")
	p.hour(time.April, 24, 9, 50)
	p.api(Alice).Branch("drop-v1").From("main").Push(story.Commit("Remove the legacy route").File("routes.go", routesNoLegacy))
	p.hour(time.April, 24, 10, 0)
	pr5 := p.open(p.api(Alice).OpenPR(Alice, "Remove deprecated v1 routes").Head("drop-v1").Body("Nothing calls `/v1/legacy` any more."))
	p.hour(time.April, 24, 11, 0)
	pr5.By(Bob).RequestChanges("Two customers still call it, per the access logs.")
	p.hour(time.April, 24, 15, 0)
	pr5.By(Alice).Close()
}

// api#6 is documentation, rebase-merged.
func (p *pulls) api6() {
	// api#6: documentation, rebase-merged.
	p.readme = "[![ci](https://example.com/acme/api/badge.svg)](https://example.com/acme/api)\n\n" + p.readme
	p.hour(time.April, 25, 15, 40)
	p.api(Bob).Branch("readme-badges").From("main").Push(story.Commit("Add the CI badge").File("README.md", p.readme))
	p.hour(time.April, 25, 15, 55)
	pr6 := p.open(p.api(Bob).OpenPR(Bob, "Update the README badges").Head("readme-badges"))
	pr6.Label("docs")
	p.hour(time.April, 25, 16, 5)
	pr6.By(Alice).Approve("")
	p.hour(time.April, 25, 16, 10)
	pr6.By(Alice).Merge(gitmodel.Rebase)
}

// ops#1 is the first pull request of the private repository acme/ops.
func (p *pulls) ops1() {
	// ---- 2025-05-02: acme/ops.
	p.ops(Alice).Label("ops", "c5def5", "Operations")
	p.hour(time.May, 2, 9, 0)
	p.ops(Bob).Branch("deploy-runbook").From("main").Push(story.Commit("Write the deploy runbook").
		File("docs/runbook.md", "# Deploy runbook\n\n1. Check the dashboards.\n2. Run `make deploy`.\n3. Watch the error rate for ten minutes.\n"))
	p.hour(time.May, 2, 9, 10)
	opsPR1 := p.open(p.ops(Bob).OpenPR(Bob, "Add the deploy runbook").Head("deploy-runbook"))
	opsPR1.Label("ops")
	p.hour(time.May, 2, 10, 0)
	opsPR1.By(Alice).Approve("Thank you, this was only in Bob's head.")
	p.hour(time.May, 2, 10, 5)
	opsPR1.By(Alice).Merge(gitmodel.Squash)
}

// api#7 has a burst of events in one second.
func (p *pulls) api7() {
	// api#7: events in the same second. Ties are normal on GitHub, and the ID
	// is what orders them.
	p.hour(time.May, 5, 10, 30)
	p.api(Alice).Branch("request-logging").From("main").Push(story.Commit("Log each request").File("middleware.go", requestLog))
	p.hour(time.May, 5, 10, 40)
	pr7 := p.open(p.api(Alice).OpenPR(Alice, "Add request logging").Head("request-logging").Body("Logs the method, the path and how long it took.").AsDraft())
	p.hour(time.May, 5, 10, 45)
	pr7.Ready()
	p.hour(time.May, 5, 11, 30)
	p.w.Step(0)
	pr7.By(Bob).Comment("Could this log to a structured logger instead?")
	pr7.By(Alice).React(prdomain.ThumbsUp)
	pr7.By(Dana).ReviewComment("", story.Inline("middleware.go", lineOf(requestLog, "time.Since(start)"), "Maybe sample these in production?"))
	pr7.By(AppBot).React(prdomain.Eyes)
	p.w.Step(time.Second)
}

// billingScaffold gives acme/billing something to fix, straight on main.
func (p *pulls) billingScaffold() {
	// ---- 2025-05-06.
	p.hour(time.May, 6, 8, 0)
	p.billing().Branch("main").Push(story.Commit("Scaffold totals").File("totals.go",
		"package billing\n\n// Total sums the line items, in cents.\nfunc Total(items []int) int {\n\tsum := 0\n\tfor _, c := range items {\n\t\tsum += c\n\t}\n\treturn sum\n}\n"))
}

// api#8 is a typo, opened and merged within minutes.
func (p *pulls) api8() {
	// api#8: a typo, opened and merged within minutes.
	p.hour(time.May, 6, 8, 40)
	p.api(Bob).Branch("fix-typo").From("main").Push(story.Commit("Fix a typo in the README").File("README.md", replace(p.readme, "Rnuning", "Running")))
	p.hour(time.May, 6, 8, 59)
	pr8 := p.open(p.api(Bob).OpenPR(Bob, "Fix a typo in the README").Head("fix-typo"))
	pr8.Label("docs")
	p.hour(time.May, 6, 9, 0)
	pr8.By(Alice).Approve("")
	pr8.By(Alice).Merge(gitmodel.Squash)
	p.readme = replace(p.readme, "Rnuning", "Running")
}

// billing#1 is an outside collaborator's pull request in a private repository.
func (p *pulls) billing1() {
	// billing#1: a private repository, an outside collaborator's pull request,
	// reviewed by a member who has only the base permission.
	invoice := "package billing\n\nimport \"fmt\"\n\n// Export renders an invoice as CSV.\nfunc Export(id int, total int) string {\n\treturn fmt.Sprintf(\"%d,%d\\n\", id, total)\n}\n"
	p.billing().Label("finance", "0e8a16", "Money")
	p.hour(time.May, 6, 9, 30)
	p.billing().Branch("invoice-export").From("main").Push(story.Commit("Export an invoice as CSV").File("invoice.go", invoice))
	p.hour(time.May, 6, 9, 40)
	bill1 := p.open(p.billing().OpenPR(Dave, "Add invoice export").Head("invoice-export").Body("CSV, one line per invoice."))
	bill1.Label("finance")
	p.hour(time.May, 6, 13, 0)
	bill1Review := bill1.By(Alice).ReviewComment("Two small things.", story.Inline("invoice.go", lineOf(invoice, "fmt.Sprintf"), "Cents or dollars? The name should say."))
	p.hour(time.May, 6, 13, 30)
	bill1.By(Dave).Reply(bill1Review.Comment(0), "Cents. I'll rename `total` to `cents`.")
}

// api#9 is the long one, with a dismissed review, an unknown author email and a stranger's reaction.
func (p *pulls) api9() {
	// ---- 2025-05-07: api#9, the long one with a dismissed review, an unknown
	// author email, a stranger's reaction.
	p.hour(time.May, 7, 9, 0)
	handlersV2 := replace(scaffoldHandlers, "\tw.Header().Set(\"Content-Type\", \"application/json\")\n\tif err := json.NewEncoder(w).Encode(users); err != nil {\n\t\thttp.Error(w, err.Error(), http.StatusInternalServerError)\n\t}\n", "\twriteJSON(w, users)\n")
	handlersV2 = replace(handlersV2, "// ListUsers writes", "func writeJSON(w http.ResponseWriter, v any) {\n\tw.Header().Set(\"Content-Type\", \"application/json\")\n\tif err := json.NewEncoder(w).Encode(v); err != nil {\n\t\thttp.Error(w, err.Error(), http.StatusInternalServerError)\n\t}\n}\n\n// ListUsers writes")
	routesUser := replace(p.routes, "\tmux.HandleFunc(\"/v1/users\", ListUsers)\n", "\tmux.HandleFunc(\"/v1/users\", ListUsers)\n\tmux.HandleFunc(\"/v1/users/{login}\", GetUser)\n")
	p.routes9 = routesUser
	p.api(Alice).Branch("refactor-handlers").From("main").Push(
		story.Commit("Extract writeJSON").File("handlers.go", handlersV2),
		story.Commit("Add GetUser").File("handlers.go", handlersRefactored),
		story.Commit("Route /v1/users/{login}").File("routes.go", routesUser))
	p.hour(time.May, 7, 9, 20)
	p.pr9 = p.open(p.api(Alice).OpenPR(Alice, "Refactor the handlers").Head("refactor-handlers").Body("Pulls the JSON writing into one helper, and adds `GET /v1/users/{login}`."))
	p.pr9.Label("feature").Milestone(p.v11.Number()).RequestReview(Bob)
	p.hour(time.May, 8, 10, 0)
	pr9Changes := p.pr9.By(Bob).RequestChanges("The helper needs a doc comment, and the new handler a test.",
		story.Inline("handlers.go", lineOf(handlersRefactored, "func writeJSON"), "Please document this."))
	p.hour(time.May, 8, 10, 30)
	dots := p.pr9.By(Erin).Comment("Will `{login}` work with dots in the name?")
	dots.Edit("Will `{login}` work with dots in the name (john.doe)?")
	p.pr9.By(Erin).ReactToReviewComment(pr9Changes.Comment(0), prdomain.ThumbsUp)
	handlersV3 := replace(handlersRefactored, "func writeJSON", "// writeJSON writes v as JSON, or a 500 if it can't be encoded.\nfunc writeJSON")
	p.hour(time.May, 8, 11, 0)
	p.api(Alice).Branch("refactor-handlers").Push(
		story.Commit("Document writeJSON").File("handlers.go", handlersV3),
		story.Commit("Test GetUser").File("handlers_test.go",
			"package api\n\nimport (\n\t\"net/http/httptest\"\n\t\"testing\"\n)\n\nfunc TestGetUser(t *testing.T) {\n\treq := httptest.NewRequest(\"GET\", \"/v1/users/alice\", nil)\n\treq.SetPathValue(\"login\", \"alice\")\n\trec := httptest.NewRecorder()\n\tGetUser(rec, req)\n\tif rec.Code != 200 {\n\t\tt.Fatalf(\"status = %d\", rec.Code)\n\t}\n}\n").
			AuthoredBy("Sam Stranger", "sam@example.com"))
	p.hour(time.May, 8, 11, 10)
	pr9Changes.By(Alice).Dismiss("Addressed in the last two commits.")
	p.hour(time.May, 9, 9, 0)
	p.pr9.By(Bob).Approve("Thanks for the doc comment.")
}

// billing#2 merges within one second of its comment.
func (p *pulls) billing2() {
	p.hour(time.May, 9, 9, 30)
	// billing#2: the same-second burst, in a private repository.
	p.billing().Branch("fix-rounding").From("main").Push(
		story.Commit("Total in cents, not floats").File("totals.go", "package billing\n\n// Total sums the line items, in cents.\nfunc Total(items []int) int {\n\ttotal := 0\n\tfor _, c := range items {\n\t\ttotal += c\n\t}\n\treturn total\n}\n"),
		story.Commit("Test Total").File("totals_test.go", "package billing\n\nimport \"testing\"\n\nfunc TestTotal(t *testing.T) {\n\tif got := Total([]int{1, 2, 3}); got != 6 {\n\t\tt.Fatalf(\"total = %d\", got)\n\t}\n}\n"))
	p.hour(time.May, 9, 9, 35)
	bill2 := p.open(p.billing().OpenPR(Dave, "Fix rounding of totals").Head("fix-rounding"))
	bill2.Label("finance")
	p.hour(time.May, 9, 9, 40)
	p.w.Step(0)
	bill2.By(Dave).Comment("Merging, it's only a rename and a test.")
	bill2.By(Dave).Merge(gitmodel.MergeCommit)
	bill2.By(Dave).DeleteHeadBranch()
	p.w.Step(time.Second)
}

// api9Merge merges api#9.
func (p *pulls) api9Merge() {
	// ---- 2025-05-12: api#9 merges, and api#10 starts with old commits.
	p.hour(time.May, 12, 8, 0)
	p.pr9.By(Bob).Merge(gitmodel.Squash)
	p.routes = p.routes9
	p.pr9.By(Alice).DeleteHeadBranch()
}

// api#10 starts with commits written months before.
func (p *pulls) api10() {
	p.hour(time.May, 12, 8, 30)
	p.api(Bob).Branch("openapi-spec").From("main").Push(
		story.Commit("Draft the OpenAPI spec").File("openapi.yaml", openAPI).
			AuthoredAt(time.Date(2024, 11, 18, 14, 2, 0, 0, time.UTC)).CommittedAt(time.Date(2024, 11, 18, 14, 2, 0, 0, time.UTC)),
		story.Commit("Describe /healthz").File("openapi.yaml", openAPI).
			AuthoredAt(time.Date(2024, 12, 3, 9, 41, 0, 0, time.UTC)))
	p.hour(time.May, 12, 9, 0)
	pr10 := p.open(p.api(Bob).OpenPR(Bob, "Add the OpenAPI spec").Head("openapi-spec").Body("Written months ago on a branch I forgot about; rebased now."))
	pr10.Label("docs").Milestone(p.v11.Number())
	p.hour(time.May, 12, 10, 0)
	pr10.By(Alice).ReviewComment("Is this still accurate?", story.Inline("openapi.yaml", lineOf(openAPI, "version: 1.1.0"), "We haven't released 1.1.0 yet."))
	p.hour(time.May, 12, 17, 0)
	pr10.By(Bob).Close()
	p.hour(time.May, 13, 8, 30)
	pr10.By(Bob).Reopen()
	p.hour(time.May, 13, 8, 40)
	pr10.By(Alice).Lock("too heated")
	p.hour(time.May, 13, 8, 50)
	pr10.By(Alice).Unlock()
	p.hour(time.May, 14, 9, 50)
	pr10.By(Alice).Approve("Fine, we can fix the version later.")
	p.hour(time.May, 14, 10, 0)
	pr10.By(Alice).Merge(gitmodel.Squash)
}

// ops#2 waits for its reviewer.
func (p *pulls) ops2() {
	// ops#2: a pull request waiting for its reviewer.
	oncall := "# On-call rota\n\n| Week | Primary | Secondary |\n| --- | --- | --- |\n| 20 | alice | bob |\n| 21 | bob | alice |\n"
	p.hour(time.May, 14, 11, 0)
	p.ops(Alice).Branch("oncall-rota").From("main").Push(story.Commit("Add the on-call rota for May").File("docs/oncall.md", oncall))
	p.hour(time.May, 14, 11, 10)
	opsPR2 := p.open(p.ops(Alice).OpenPR(Alice, "Update the on-call rota").Head("oncall-rota"))
	opsPR2.Label("ops").RequestReview(Bob)
	p.hour(time.May, 14, 14, 0)
	opsPR2.By(Bob).Approve("", story.Inline("docs/oncall.md", lineOf(oncall, "| 21 |"), "I'm away in week 21, can we swap?"))
}

// api#11 is force-pushed.
func (p *pulls) api11() {
	// ---- 2025-05-15: api#11, a force push.
	p.hour(time.May, 15, 9, 0)
	routesV3 := replace(p.routes, "\tmux := http.NewServeMux()\n", "\tmux := http.NewServeMux()\n\tmux.Handle(\"/metrics\", Metrics())\n")
	p.api(Alice).Branch("rework-routes").From("main").Push(
		story.Commit("Serve /metrics").File("routes.go", routesV3),
		story.Commit("Add a metrics handler").File("metrics.go", "package api\n\nimport \"net/http\"\n\n// Metrics serves Prometheus metrics.\nfunc Metrics() http.Handler { return http.NotFoundHandler() }\n"))
	p.hour(time.May, 15, 9, 10)
	pr11 := p.open(p.api(Alice).OpenPR(Alice, "Serve /metrics").Head("rework-routes"))
	p.hour(time.May, 15, 10, 0)
	pr11.By(Bob).Comment("Can you squash these two? The first doesn't build alone.")
	p.hour(time.May, 16, 9, 0)
	p.api(Alice).Branch("rework-routes").From("main").Force().Push(
		story.Commit("Serve /metrics").File("routes.go", routesV3).
			File("metrics.go", "package api\n\nimport \"net/http\"\n\n// Metrics serves Prometheus metrics.\nfunc Metrics() http.Handler { return http.NotFoundHandler() }\n"))
	p.hour(time.May, 16, 9, 30)
	pr11.By(Bob).Approve("Better, thanks.")
	pr11.By(Alice).Edit(new("Serve /metrics from the router"), nil, nil)
}

// api#12 goes into a release branch.
func (p *pulls) api12() {
	// ---- 2025-05-19: api#12, into a release branch.
	p.hour(time.May, 19, 9, 0)
	p.api(Alice).Branch("release").From("main").Push(story.Commit("Prepare 1.0.1").File("VERSION", "1.0.1\n"))
	p.hour(time.May, 19, 9, 20)
	p.api(Bob).Branch("hotfix-health").From("release").Push(story.Commit("Answer the health check with JSON").File("health.go", replace(healthGo, "[]byte(\"ok\")", "[]byte(`{\"status\":\"ok\"}`)")))
	p.hour(time.May, 19, 9, 30)
	pr12 := p.open(p.api(Bob).OpenPR(Bob, "Hotfix: answer the health check with JSON").Head("hotfix-health").Base("release").Body("The load balancer in staging parses the body."))
	pr12.Label("release").Label("bug")
	p.hour(time.May, 19, 9, 35)
	pr12.By(Alice).Approve("")
	p.hour(time.May, 19, 9, 40)
	pr12.By(Alice).Merge(gitmodel.MergeCommit)
	pr12.By(Bob).DeleteHeadBranch()
}

// late touches a month-old merged pull request, and closes what is finished
// (api#13, a plain issue, among them).
func (p *pulls) late() {
	// ---- 2025-05-20 and after: late comments, and what stays open.
	p.hour(time.May, 20, 9, 0)
	p.v10.Close()
	p.hour(time.May, 20, 10, 0)
	p.pr1.By(Erin).Comment("Does this answer on HEAD requests too?") // a month-old merged pull request is touched again
	p.pr1.By(Bob).React(prdomain.Rocket)
	p.hour(time.May, 20, 11, 0)
	p.issue13.By(Bob).Close("") // completed: fixed on main
	p.hour(time.May, 20, 14, 0)
	p.billing().Branch("usage-pricing").From("main").Push(story.Commit("Sketch usage-based pricing").File("pricing.go", "package billing\n\n// Price is a placeholder.\nfunc Price(units int) int { return units * 3 }\n"))
	p.hour(time.May, 20, 14, 10)
	bill3 := p.open(p.billing().OpenPR(Dave, "Spike: usage-based pricing").Head("usage-pricing").AsDraft())
	p.hour(time.May, 21, 9, 0)
	bill3.By(Dave).Close()
}

// ops#3 is a draft in the private repository.
func (p *pulls) ops3() {
	p.hour(time.May, 28, 9, 0)
	p.ops(Bob).Branch("rotate-certs").From("main").Push(story.Commit("Script the certificate rotation").File("scripts/rotate-certs.sh", "#!/bin/sh\nset -eu\n\nfor host in $(cat hosts.txt); do\n\tssh \"$host\" sudo certbot renew\ndone\n"))
	p.hour(time.May, 28, 9, 10)
	opsPR3 := p.open(p.ops(Bob).OpenPR(Bob, "Rotate the TLS certificates").Head("rotate-certs").Body("Not ready: needs the host list.").AsDraft())
	opsPR3.Label("ops")
	p.hour(time.May, 28, 10, 0)
	opsPR3.By(Dana).Comment("Do we have the host list somewhere?")
	p.hour(time.May, 28, 11, 0)
	opsPR3.By(Alice).ReviewComment("", story.Inline("scripts/rotate-certs.sh", lineOf("#!/bin/sh\nset -eu\n\nfor host in $(cat hosts.txt); do\n\tssh \"$host\" sudo certbot renew\ndone\n", "ssh"), "`-o BatchMode=yes`, or this hangs in cron."))
}

// dotfiles#1 is in a user-owned public repository.
func (p *pulls) dotfiles() {
	// ---- 2025-06: frank's own repositories.
	p.hour(time.June, 2, 20, 0)
	p.repo(RepoDotfiles, Frank).Branch("fish").From("main").Push(story.Commit("Add a fish config").File(".config/fish/config.fish", "set -x EDITOR vim\nalias ll 'ls -la'\n"))
	p.hour(time.June, 2, 20, 10)
	dot1 := p.open(p.repo(RepoDotfiles, Frank).OpenPR(Frank, "Add a fish config").Head("fish"))
	p.hour(time.June, 2, 20, 30)
	dot1.By(Erin).Comment("Nice setup! Stealing the `ll` alias.")
	dot1.By(Erin).React(prdomain.Hooray)
	p.hour(time.June, 2, 21, 0)
	dot1.By(Frank).Merge(gitmodel.Squash)
}

// notes#1 is in a user-owned private repository.
func (p *pulls) notes() {
	p.hour(time.June, 3, 9, 0)
	p.repo(RepoNotes, Frank).Branch("april-notes").From("main").Push(story.Commit("Write up the April meetings").File("notes/2025-04.md", "# April\n\n- Planning: ship the API in May.\n- Retro: fewer meetings.\n"))
	p.hour(time.June, 3, 9, 5)
	notes1 := p.open(p.repo(RepoNotes, Frank).OpenPR(Frank, "Meeting notes (April)").Head("april-notes"))
	p.hour(time.June, 3, 9, 30)
	notes1.By(Alice).Approve("Looks accurate.")
}
