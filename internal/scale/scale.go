// Package scale is a GitHub world of a real repository's size, told to any number of
// events, and a benchmark of the twin over it: what a push, a check report, the reads
// that matter and a start cost as the world grows.
//
//	mise run t -- ./internal/scale -run TestScale -v                            # small, as the suite runs it
//	TWIN_SCALE=5000,50000 mise run t -- ./internal/scale -run TestScale -v -timeout 60m
package scale

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The world's one large repository, and what is in it.
const (
	Repo = world.Org + "/mono"
	// Files is how many files each commit of main has.
	Files = 60
	// PushesPerPull is how many pushes to main there are to a pull request opened, all of
	// which stay open.
	PushesPerPull = 10
	// runsPerPush are the runs of a push to main beside the one its workflow file starts.
	runsPerPush = 4
)

const workflow = `name: CI
on: [push, pull_request]
jobs:
  build:
    runs-on: ubuntu-latest
    steps: [{run: make build}]
  test:
    runs-on: ubuntu-latest
    steps: [{run: make test}]
  lint:
    runs-on: ubuntu-latest
    steps: [{run: make lint}]
`

// File is the path of the n-th file of the repository.
func File(n int) string { return fmt.Sprintf("pkg%d/file%d.go", n%8, n) }

// Branch is the head of the n-th pull request, from 1, which is its number.
func Branch(n int) string { return fmt.Sprintf("change-%d", n) }

// World tells the base world, and after it a repository of its own until there are at
// least so many events: pushes to main, each with a run of its workflow file and more of
// others, and pull requests opened between them, approved and reported on. Main is
// protected: it asks for a review and a check. pulls is how many are open.
func World(events int) (w *story.World, pulls int, err error) {
	w = world.Base()
	w.Wait(time.Hour)
	w.Do(world.Owner, orgdomain.RepoCreated{Owner: world.Org, Name: "mono", Visibility: orgdomain.Public, AutoInit: true})
	for _, login := range []string{world.Alice, world.Bob} {
		w.Do(world.Owner, orgdomain.CollaboratorAdded{Repo: Repo, User: login, Permission: orgdomain.Write})
	}
	repo := w.Repo(Repo).By(world.Owner)
	first := story.Commit("Everything").File(world.CIWorkflow, workflow)
	for n := range Files - 2 { // and the README and the workflow
		first.File(File(n), text(n, 0))
	}
	repo.Branch("main").Push(first)
	repo.RequireChecks("main", false, prdomain.RequiredCheck{Context: "test"})
	if err := w.Err(); err != nil {
		return nil, 0, fmt.Errorf("begin a large world: %w", err)
	}
	told := func() int {
		all, _ := w.Events() // whose error w has
		return len(all)
	}
	nightly := repo.Workflow(".github/workflows/nightly.yml", "Nightly").On("main").Plans("build", "test", "lint")
	for push := 1; told() < events; push++ {
		n := push % (Files - 2)
		repo.Branch("main").Push(story.Commit(fmt.Sprintf("Change %d", push)).File(File(n), text(n, push)))
		sha := repo.RefSHA("main")
		runs := []*story.WorkflowRunRef{repo.Workflow(world.CIWorkflow, "CI").Started(sha, "push")}
		for range runsPerPush {
			runs = append(runs, nightly.RunTitled(sha, "schedule", "Nightly"))
		}
		for _, run := range runs {
			finish(run)
		}
		if push%PushesPerPull == 1 {
			pulls++
			openPull(repo, pulls)
		}
		if err := w.Err(); err != nil {
			return nil, 0, fmt.Errorf("tell a large world: %w", err)
		}
	}
	return w, pulls, nil
}

func finish(run *story.WorkflowRunRef) {
	for _, job := range []string{"build", "test", "lint"} {
		run.Job(job).Starts().Succeeds()
	}
}

func openPull(repo *story.RepoRef, n int) {
	branch := Branch(n)
	repo.Branch(branch).By(world.Alice).From("main").Push(story.Commit("Try "+branch).File(fmt.Sprintf("changes/%d.go", n), text(n, 0)))
	pr := repo.OpenPR(world.Alice, "Change "+branch).Head(branch)
	repo.PR(pr.Number()).By(world.Bob).Approve("Fine")
	sha := repo.RefSHA(branch)
	repo.Status(sha, "ci/build").By(world.Bob).Success()
	finish(repo.Workflow(world.CIWorkflow, "CI").Started(sha, "pull_request"))
}

// text is a file of some twenty lines, whose version changes one of them.
func text(n, version int) string {
	lines := slices.Repeat([]string{fmt.Sprintf("// file %d has a line that says little", n)}, 20)
	lines[n%len(lines)] = fmt.Sprintf("const version = %d", version)
	return strings.Join(lines, "\n") + "\n"
}
