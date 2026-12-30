package scale

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const month = 30 * 24 * time.Hour

const monthly = `name: CI
on: [push, pull_request]
jobs:
  lint:
    runs-on: ubuntu-latest
    steps: [{run: make lint}]
  test:
    runs-on: ${{ matrix.os }}
    strategy:
      fail-fast: false
      matrix: {os: [ubuntu-latest, macos-latest], go: ['1.25', '1.26']}
    steps: [{run: make test}]
  deploy:
    needs: [lint, test]
    if: github.ref == 'refs/heads/main'
    runs-on: [self-hosted, prod]
    steps: [{run: make deploy}]
`

// Apart is how long a month has from one of so many pushes to the next.
func Apart(pushes int) time.Duration { return (month / time.Duration(pushes)).Truncate(time.Second) }

// MonthlyRules are how the jobs of Month go, as bodies of /__control/runners: one test in ten
// fails, those of macOS take longer, and each leaves a log by its steps and a report.
func MonthlyRules() []string {
	const steps = `"steps":[{"name":"Set up job","run_for":2,"log":"Runner ready\n"},{"name":"Run make test",%s"log":%q},{"name":"Complete job","run_for":0,"always":true,"log":"Cleaning up\n"}],
		"artifacts":[{"name":"junit-*","files":{"junit.xml":%q}}]`
	return []string{
		`{"name":"test","share":0.1,"start_after":5,"run_for":70,"outcome":{"conclusion":"failure",` + fmt.Sprintf(steps, `"conclusion":"failure",`, "--- FAIL: TestCheckout\nFAIL\n", `<testsuite tests="2" failures="1"/>`) + `}}`,
		`{"name":"test","labels":["matrix.os=macos-*"],"start_after":40,"run_for":240,"outcome":{"conclusion":"success",` + fmt.Sprintf(steps, "", "ok\n", `<testsuite tests="2"/>`) + `}}`,
		`{"name":"test","start_after":5,"run_for":90,"outcome":{"conclusion":"success",` + fmt.Sprintf(steps, "", "ok\n", `<testsuite tests="2"/>`) + `}}`,
		`{"name":"deploy","runner":"prod-1","start_after":2,"run_for":30,"outcome":{"conclusion":"success","log":"deployed\n"}}`,
		`{"start_after":5,"run_for":20,"outcome":{"conclusion":"success","log":"no issues\n"}}`,
	}
}

// Month tells the base world, and after it a month of pushes to a repository of its own, evenly
// apart and every fourth to a branch, and nothing else: the runs of its workflow file are the
// twin's to start, and its jobs the rules' to run, where there are any.
func Month(pushes int, rules bool) (*story.World, error) {
	w := world.Base()
	w.Wait(time.Hour)
	w.Do(world.Owner, orgdomain.RepoCreated{Owner: world.Org, Name: "mono", Visibility: orgdomain.Public, AutoInit: true})
	if rules {
		for _, body := range MonthlyRules() {
			var rule runners.Scripted[prdomain.JobOutcome]
			if err := json.Unmarshal([]byte(body), &rule); err != nil {
				return nil, fmt.Errorf("a month's rule: %w", err)
			}
			w.Do(eventlog.HarnessActor, rule)
		}
	}
	w.Wait(orgdomain.SetupTime)
	repo := w.Repo(Repo).By(world.Owner)
	repo.Branch("main").Push(story.Commit("Everything").File(world.CIWorkflow, monthly))
	repo.Branch(Branch(1)).From("main").Push(story.Commit("Try").File(File(0), text(0, 0)))
	for n := range pushes {
		w.Wait(Apart(pushes))
		branch := "main"
		if n%4 == 3 {
			branch = Branch(1)
		}
		repo.Branch(branch).Push(story.Commit(fmt.Sprintf("Change %d", n)).File(File(n%Files), text(n%Files, n+1)))
	}
	if err := w.Err(); err != nil {
		return nil, fmt.Errorf("tell a month: %w", err)
	}
	return w, nil
}
