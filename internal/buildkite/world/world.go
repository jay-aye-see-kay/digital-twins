// Package world is the example world of Buildkite's twin: a small organisation with a
// build in each state there is, told with the story builder and committed as a seed,
// base.jsonl. It is in the container image, and the README's commands are run on it.
// Who is who is in docs/buildkite.md, "The example world".
//
// The seed is generated from Base and never edited by hand: run `mise run gen`.
package world

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
)

//go:generate go run ./gen base.jsonl

// The cast and the places. The people and the organisation have the names that they
// have in the GitHub twin's base world.
const (
	Org = "acme"

	Owen  = "owen@acme.test"  // made the organisation; his token can do everything
	Alice = "alice@acme.test" // her token is a backend's, which starts builds and reads what became of them
	Bob   = "bob@acme.test"   // his token reads builds and nothing else

	OwenToken  = "fake-token-owen"
	AliceToken = "fake-token-alice"
	BobToken   = "fake-token-bob"

	API     = "api"     // tests, a lint that may fail, and a package after both
	Release = "release" // a block before its last step, in a queue of its own
	Docs    = "docs"    // one command, which was skipped at first
	Web     = "web"     // tests that are retried by themselves, and a block that asks what to deploy
	Shop    = "shop"    // built each weekday of June, by agents, for a report to read
)

const (
	cluster       = "Default cluster"
	apiRepository = "git@github.com:acme/api.git"
	mainBranch    = "main"
)

// apiSteps are jobs 0 to 3 of a build.
const apiSteps = `steps:
  - label: ":go: Tests"
    key: tests
    command: make test
  - label: ":mag: Lint"
    key: lint
    command: make lint
    soft_fail: true
  - wait
  - label: ":package: Package"
    key: package
    command: make package
`

// releaseSteps are jobs 0 to 2 of a build.
const releaseSteps = `steps:
  - label: ":package: Build"
    key: build
    command: make release
  - block: ":rocket: Publish?"
    key: approve
  - label: ":rocket: Publish"
    key: publish
    command: make publish
    agents:
      queue: deploy
`

const (
	docsSkipped = `steps:
  - label: ":book: Docs"
    command: make docs
    skip: Written by hand for now
`
	docsSteps = `steps:
  - label: ":book: Docs"
    command: make docs
`
)

// webSteps are jobs 0 to 2 of a build.
const webSteps = `steps:
  - label: ":jest: Tests"
    key: tests
    command: npm test
    timeout_in_minutes: 10
    retry:
      automatic:
        - exit_status: 1
          limit: 2
  - block: ":rocket: Deploy?"
    key: approve
    fields:
      - text: Version
        key: version
      - select: Regions
        key: regions
        multiple: true
        default: [eu]
        options:
          - {label: Europe, value: eu}
          - {label: Oceania, value: au}
  - label: ":rocket: Deploy"
    key: deploy
    command: npm run deploy
    retry:
      manual:
        permit_on_passed: true
`

// shopSteps are jobs 0 to 3 of a build.
const shopSteps = `steps:
  - label: ":test_tube: Unit tests"
    key: unit
    command: make unit
  - label: ":earth_africa: End to end"
    key: e2e
    command: make e2e
    artifact_paths: reports/*.xml
    retry:
      automatic:
        - exit_status: 1
          limit: 2
  - wait
  - label: ":package: Image"
    key: image
    command: make image
    agents:
      queue: deploy
`

// Base tells the example world, the same each time.
//
// It is a list of chapters. Add one at the end, on a day of its own: what is there
// keeps its IDs, which are made from an event's place in the log and its time. Begin and
// end it before July: a build ends 30 days after it was made, and those of underWay are to
// stay as they are. A twin begins where the chapters end, and ends is still to come.
func Base() *story.World {
	w := story.New(at(time.April, 7, 9, 0))
	for _, chapter := range []func(*story.World){
		people,
		pipelines,
		finished,
		blocked,
		underWay,
		again,
		june,
	} {
		chapter(w)
	}
	ends(w.Stand())
	return w
}

// at is a time of the world's year, the same as the GitHub twin's base world has.
func at(month time.Month, day, hour, minute int) time.Time {
	return time.Date(2025, month, day, hour, minute, 0, 0, time.UTC)
}

func people(w *story.World) {
	w.User(Owen, "Owen Owner").User(Alice, "Alice Author").User(Bob, "Bob Builder")
	w.Organization(Org, "Acme", Owen).Admin(Alice).Admin(Bob).
		Token(Owen, OwenToken, orgdomain.Scopes()...).
		Token(Alice, AliceToken,
			"read_agents", "read_artifacts", "read_build_logs", "read_builds", "read_clusters",
			"read_job_env", "read_organizations", "read_pipelines", "read_user", "write_builds").
		Token(Bob, BobToken, "read_builds")
}

func pipelines(w *story.World) {
	w.At(at(time.April, 8, 9, 0))
	w.TheOrganization(Org, Owen).
		Cluster(cluster, "default", "deploy").
		Pipeline("API", cluster, apiRepository, apiSteps).
		Pipeline("Release", cluster, apiRepository, releaseSteps).
		Pipeline("Docs", cluster, "git@github.com:acme/docs.git", docsSkipped)
}

// finished has the builds that are over: of api, one that passed though its lint
// failed, one that failed and one that was cancelled; of docs, one of which nothing
// ran, and one that passed.
func finished(w *story.World) {
	alice, bob := w.TheOrganization(Org, Alice), w.TheOrganization(Org, Bob)

	w.At(at(time.June, 2, 10, 0))
	passed := alice.Build(API, mainBranch, "8f0c1d2e3b4a59687766554433221100ffeeddcc", "Serve /metrics")
	for job, exit := range []int{0, 1} {
		w.Wait(5 * time.Second)
		passed.Accept(job).Start(job)
		w.Wait(time.Minute)
		passed.Finish(job, exit)
	}
	w.Wait(5 * time.Second)
	passed.Run(3, 0)

	w.At(at(time.June, 2, 11, 0))
	message := "Rework the routes"
	w.Do(Bob, builddomain.BuildCreated{
		Organization: Org, Pipeline: API, Branch: "rework-routes", Commit: "1b2a39485766758493a2b1c0d9e8f70615243342",
		Message: &message, Source: builddomain.SourceUI,
		Env: map[string]string{"RACE": "true"}, MetaData: map[string]string{"ticket": "API-42"},
	})
	failed := bob.TheBuild(API, 2).Accept(0).Start(0)
	w.Wait(40 * time.Second)
	failed.Finish(0, 2).Run(1, 0)

	w.At(at(time.June, 2, 12, 0))
	alice.Build(API, "try-arm", "2c3b4a5968778695a4b3c2d1e0f9081726354453", "Try arm64").Cancel()

	w.At(at(time.June, 2, 13, 0))
	alice.Build(Docs, mainBranch, "3d4c5b6a798897a6b5c4d3e2f1001928374655a4", "Explain the metrics")
	w.At(at(time.June, 2, 14, 0))
	configuration := docsSteps
	w.Do(Owen, pipedomain.PipelineUpdated{Organization: Org, Pipeline: Docs, Configuration: &configuration})
	alice.Build(Docs, mainBranch, "3d4c5b6a798897a6b5c4d3e2f1001928374655a4", "Explain the metrics").Run(0, 0)
}

// blocked has a release that waits for somebody to say that it can be published.
func blocked(w *story.World) {
	w.At(at(time.June, 2, 15, 0))
	w.TheOrganization(Org, Alice).Build(Release, mainBranch, "8f0c1d2e3b4a59687766554433221100ffeeddcc", "Release 1.4").Run(0, 0)
}

// underWay has the builds that nobody has ended, all of api: one with a failure and a
// job that runs, one cancelled with a job that runs, one that runs, and one that no
// agent has taken anything of.
func underWay(w *story.World) {
	alice, bob := w.TheOrganization(Org, Alice), w.TheOrganization(Org, Bob)
	w.At(at(time.June, 3, 9, 0))
	bob.Build(API, "rework-routes", "4e5d6c7b8a99a8b7c6d5e4f30112233445566778", "Rework the routes again").Accept(1).Start(1).Run(0, 1)
	w.At(at(time.June, 3, 9, 5))
	alice.Build(API, "try-arm", "5f6e7d8c9baab9c8d7e6f5041223344556677889", "Try arm64 again").Accept(0).Start(0).Cancel()
	w.At(at(time.June, 3, 9, 10))
	alice.Build(API, mainBranch, "607f8e9dacbbcad9e8f70615233445566778899a", "Count the requests").Accept(0).Start(0)
	w.At(at(time.June, 3, 9, 15))
	bob.Build(API, "faster-tests", "718a9facbdccdbeaf908172634455667788990ab", "Run the tests in parallel")
}

// ends has what underWay left running cancelled, and the agents say that it stopped, on the day
// before the first build is too old. On a step or a manual clock that is still to come. On the real time
// it has happened: otherwise those builds, too old by then, would wait for ever for an agent to
// say that it stopped.
func ends(w *story.World) {
	acme := w.TheOrganization(Org, Alice)
	w.At(at(time.July, 1, 9, 0))
	const terminated = 128 + 15 // by SIGTERM
	acme.TheBuild(API, 4).Cancel().Finish(1, terminated)
	acme.TheBuild(API, 5).Finish(0, terminated)
	acme.TheBuild(API, 6).Cancel().Finish(0, terminated)
}

// again has what was tried more than once, all of web: a build whose tests failed and then
// passed with nothing changed, which was then deployed, twice; and two whose tests ran for
// too long, and which nobody has retried. The last still runs as this ends, and is timed out
// before the next chapter.
func again(w *story.World) {
	owen, alice, bob := w.TheOrganization(Org, Owen), w.TheOrganization(Org, Alice), w.TheOrganization(Org, Bob)
	w.At(at(time.June, 4, 9, 0))
	owen.Pipeline("Web", cluster, "git@github.com:acme/web.git", webSteps)

	w.At(at(time.June, 4, 10, 0))
	flaky := alice.Build(Web, mainBranch, "8293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5", "Show the metrics").Accept(0).Start(0)
	w.Wait(3 * time.Minute)
	flaky.Finish(0, 1) // which makes job 3
	w.Wait(5 * time.Second)
	flaky.Accept(3).Start(3)
	w.Wait(3 * time.Minute)
	flaky.Finish(3, 0)
	w.Wait(10 * time.Minute)
	flaky.Unblock(1, "version", "2.1.0", "regions", "eu\nau").Run(2, 0).Retry(2).Run(4, 0)

	w.At(at(time.June, 4, 11, 0))
	bob.Build(Web, "charts", "93a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6", "Draw charts").Accept(0).Start(0)
	w.At(at(time.June, 4, 11, 15)) // the timeout is over by itself
	bob.Build(Web, "charts", "a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7", "Draw smaller charts").Accept(0).Start(0)
}

// The end to end tests of shop that are flaky.
const checkout, search = "TestCheckout", "TestSearch"

// june has a build of shop on each weekday for the rest of June, by agents, with a log and a
// report of each end to end run: enough for flaky tests, slow steps and waits to be found.
// The end to end tests fail and then pass on four days, get slower as the month goes on, and
// wait for an agent on Mondays. On one day the unit tests fail for good.
func june(w *story.World) {
	const first, last = 5, 27
	w.At(at(time.June, first, 9, 0))
	w.TheOrganization(Org, Owen).
		Pipeline("Shop", cluster, "git@github.com:acme/shop.git", shopSteps).
		Agent("linux-1", cluster, "os=linux").
		Agent("linux-2", cluster, "os=linux").
		Agent("deploy-1", cluster, "queue=deploy")
	flaked := map[int][]string{9: {checkout}, 13: {checkout}, 18: {checkout, search}, 25: {checkout}}
	const broken = 11
	for day := first; day <= last; day++ {
		begin := at(time.June, day, 9, 30)
		if begin.Weekday() == time.Saturday || begin.Weekday() == time.Sunday {
			continue
		}
		wait := 5 * time.Second
		if begin.Weekday() == time.Monday {
			wait = 10 * time.Minute
		}
		took := 4*time.Minute + time.Duration(day)*10*time.Second

		w.At(begin)
		build := w.TheOrganization(Org, Alice).Build(Shop, mainBranch, strings.Repeat(fmt.Sprintf("%08x", 0x9a1c3e5*day), 5), fmt.Sprintf("Merge what was ready on June %d", day))
		one, two, deploy := build.By("linux-1"), build.By("linux-2"), build.By("deploy-1")
		w.At(begin.Add(wait))
		one.Accept(0).Start(0)
		two.Accept(1).Start(1)
		w.Wait(time.Minute)
		if day == broken {
			one.Log(0, "--- FAIL: TestPrices (0.01s)\n    prices_test.go:31: 1099, want 999\nFAIL\n").Finish(0, 2)
		} else {
			one.Log(0, "ok  \tshop\t51.204s\n").Finish(0, 0)
		}
		w.Wait(took)
		e2e(two, 1, flaked[day])
		if flaked[day] != nil { // which makes job 4
			w.Wait(wait)
			one.Accept(4).Start(4)
			w.Wait(took)
			e2e(one, 4, nil)
		}
		if day != broken {
			w.Wait(20 * time.Second)
			deploy.Accept(3).Start(3)
			w.Wait(90 * time.Second)
			deploy.Log(3, "pushed shop:latest\n").Finish(3, 0)
		}
	}
}

// e2e ends a job of shop's end to end tests, in which some may have failed.
func e2e(build *story.Build, job int, failed []string) {
	var log, cases strings.Builder
	exit := 0
	for _, test := range []string{checkout, "TestLogin", search} {
		if slices.Contains(failed, test) {
			exit = 1
			fmt.Fprintf(&log, "--- FAIL: %s (30.00s)\n    page.go:88: timed out\n", test)
			fmt.Fprintf(&cases, `<testcase name="%s"><failure>timed out</failure></testcase>`, test)
			continue
		}
		fmt.Fprintf(&log, "--- PASS: %s (12.40s)\n", test)
		fmt.Fprintf(&cases, `<testcase name="%s"/>`, test)
	}
	build.Log(job, log.String()).
		Artifact(job, "reports/junit.xml", "text/xml", `<testsuite name="e2e">`+cases.String()+"</testsuite>").
		Finish(job, exit)
}
