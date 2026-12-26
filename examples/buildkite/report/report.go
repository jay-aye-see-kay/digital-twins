// Package report is an analytics job over a while of an organisation's builds: which tests
// are flaky, which steps are slow, and how long jobs wait for an agent. It is an example to
// copy, and is run by the command one folder up, whose comment says how.
//
// What it takes for what:
//
//   - A step flaked if an attempt of it failed and a later one passed, in one build: the same
//     commit. Which tests it was is read from the reports (junit*.xml) that the failed attempt
//     left as artifacts, or else from its log, as `go test` writes it.
//   - A step's time is from its job's start to its end, of the attempts that passed.
//   - A wait is from when a job could run to its start, by the queue.
//
// What to keep when you change that: a build shows the latest attempt of each step alone
// unless it is asked for the others, and its jobs come in pages of their own.
package report

import (
	"bytes"
	"cmp"
	"context"
	"encoding/xml"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/buildkite/go-buildkite/v5"
)

// Report is what was found.
type Report struct {
	Builds, Jobs int
	States       map[string]int // of the builds
	Flaky        []Flaky        // the most often first
	Steps        []Times        // the slowest first
	Queues       []Times        // the longest wait first
}

// Flaky is a test that failed and then passed with nothing changed.
type Flaky struct {
	Pipeline, Step string
	Test           string // empty if nothing says which
	Builds         []int  // in which, by their numbers
}

// Times are how long something took.
type Times struct {
	Name        string
	Count       int
	Median, P95 time.Duration
}

// Reader reads an organisation's builds.
type Reader struct {
	Client       *buildkite.Client
	Organization string // its slug
}

// Read reports on the builds that were made from a time to another.
func (r Reader) Read(ctx context.Context, from, to time.Time) (Report, error) {
	f := found{states: map[string]int{}, flaky: map[flake][]int{}, steps: map[string][]time.Duration{}, waits: map[string][]time.Duration{}}
	page := &buildkite.BuildsListOptions{CreatedFrom: from, CreatedTo: to, ExcludeJobs: true, PerPage: perPage}
	for {
		builds, resp, err := r.Client.Builds.ListByOrg(ctx, r.Organization, page)
		if err != nil {
			return Report{}, fmt.Errorf("list the builds: %w", err)
		}
		for _, build := range builds {
			if err := r.build(ctx, &f, build.Pipeline.Slug, build); err != nil {
				return Report{}, fmt.Errorf("%s build %d: %w", build.Pipeline.Slug, build.Number, err)
			}
		}
		if resp.NextPage == 0 {
			break
		}
		page.Page = resp.NextPage
	}
	queues, err := r.queues(ctx)
	if err != nil {
		return Report{}, err
	}
	return f.report(queues), nil
}

const perPage = 100 // the most there is

// flake is a test of a step.
type flake struct{ pipeline, step, test string }

// found is what has been read so far.
type found struct {
	states       map[string]int
	jobs         int
	flaky        map[flake][]int
	steps, waits map[string][]time.Duration // by the step, and by the queue's ID
}

// build reads a build's jobs, those that were retried too.
func (r Reader) build(ctx context.Context, f *found, pipeline string, build buildkite.Build) error {
	f.states[build.State]++
	number, all := strconv.Itoa(build.Number), true
	jobs := map[string]buildkite.Job{}
	page := &buildkite.JobsListOptions{IncludeRetriedJobs: &all, PerPage: perPage}
	for {
		list, _, err := r.Client.Jobs.ListByBuild(ctx, r.Organization, pipeline, number, page)
		if err != nil {
			return fmt.Errorf("list its jobs: %w", err)
		}
		for _, job := range list.Items {
			jobs[job.ID] = job
			f.count(pipeline, job)
		}
		if list.Links.Next == "" {
			break
		}
		if page, err = list.Links.Next.ToOptions(); err != nil {
			return fmt.Errorf("the next page of its jobs: %w", err)
		}
	}
	tests := map[flake]bool{}
	for _, job := range jobs {
		if job.State != "failed" || !passedLater(job, jobs) {
			continue
		}
		names, err := r.failedTests(ctx, pipeline, number, job)
		if err != nil {
			return err
		}
		for _, name := range names {
			tests[flake{pipeline, stepOf(job), name}] = true
		}
	}
	for test := range tests { // once a build, however often it failed there
		f.flaky[test] = append(f.flaky[test], build.Number)
	}
	return nil
}

// count takes a job's times.
func (f *found) count(pipeline string, job buildkite.Job) {
	if job.Type != "script" {
		return
	}
	f.jobs++
	if job.StartedAt == nil {
		return
	}
	if job.RunnableAt != nil && job.ClusterQueueID != "" {
		f.waits[job.ClusterQueueID] = append(f.waits[job.ClusterQueueID], job.StartedAt.Sub(job.RunnableAt.Time))
	}
	if job.State == "passed" && job.FinishedAt != nil {
		name := pipeline + "/" + stepOf(job)
		f.steps[name] = append(f.steps[name], job.FinishedAt.Sub(job.StartedAt.Time))
	}
}

// stepOf is what a job's step is called in every build: its key, if it has one.
func stepOf(job buildkite.Job) string { return cmp.Or(job.StepKey, job.Name, job.Command) }

// passedLater is whether a retry of a job passed.
func passedLater(job buildkite.Job, jobs map[string]buildkite.Job) bool {
	for job.RetriedInJobID != "" {
		next, ok := jobs[job.RetriedInJobID]
		if !ok {
			return false
		}
		if next.State == "passed" {
			return true
		}
		job = next
	}
	return false
}

// failure is a line of a log that names a test that failed, as go test writes it.
var failure = regexp.MustCompile(`(?m)^\s*--- FAIL: (\S+)`)

// failedTests are the tests that failed in a job: those of its reports, or else of its log.
// If neither names one, it is one with no name.
func (r Reader) failedTests(ctx context.Context, pipeline, number string, job buildkite.Job) ([]string, error) {
	names := map[string]bool{}
	page := &buildkite.ArtifactListOptions{State: "finished", Path: "*junit*.xml", PerPage: perPage}
	for {
		files, resp, err := r.Client.Artifacts.ListByJob(ctx, r.Organization, pipeline, number, job.ID, page)
		if err != nil {
			return nil, fmt.Errorf("list the artifacts of %s: %w", stepOf(job), err)
		}
		for _, file := range files {
			var content bytes.Buffer
			if _, err := r.Client.Artifacts.DownloadArtifactByURL(ctx, file.DownloadURL, &content); err != nil {
				return nil, fmt.Errorf("fetch %s: %w", file.Path, err)
			}
			if err := failedCases(content.Bytes(), names); err != nil {
				return nil, fmt.Errorf("%s: %w", file.Path, err)
			}
		}
		if resp.NextPage == 0 {
			break
		}
		page.Page = resp.NextPage
	}
	if len(names) == 0 {
		var log bytes.Buffer
		if _, err := r.Client.Jobs.DownloadJobLog(ctx, r.Organization, pipeline, number, job.ID, &log); err != nil {
			return nil, fmt.Errorf("the log of %s: %w", stepOf(job), err)
		}
		for _, match := range failure.FindAllSubmatch(log.Bytes(), -1) {
			names[string(match[1])] = true
		}
	}
	if len(names) == 0 {
		return []string{""}, nil
	}
	return slices.Collect(maps.Keys(names)), nil
}

// failedCases adds the test cases that a JUnit report has as failed.
func failedCases(report []byte, names map[string]bool) error {
	type testCase struct {
		Name    string    `xml:"name,attr"`
		Failure *struct{} `xml:"failure"`
		Error   *struct{} `xml:"error"`
	}
	type suite struct {
		Cases []testCase `xml:"testcase"`
	}
	var all struct { // a <testsuites> of suites, or one <testsuite>
		suite

		Suites []suite `xml:"testsuite"`
	}
	if err := xml.Unmarshal(report, &all); err != nil {
		return fmt.Errorf("not a JUnit report: %w", err)
	}
	for _, s := range append(all.Suites, all.suite) {
		for _, c := range s.Cases {
			if c.Failure != nil || c.Error != nil {
				names[c.Name] = true
			}
		}
	}
	return nil
}

// queues are the names of the organisation's queues, by their IDs.
func (r Reader) queues(ctx context.Context) (map[string]string, error) {
	names := map[string]string{}
	clusters := &buildkite.ClustersListOptions{PerPage: perPage}
	for {
		list, resp, err := r.Client.Clusters.List(ctx, r.Organization, clusters)
		if err != nil {
			return nil, fmt.Errorf("list the clusters: %w", err)
		}
		for _, cluster := range list {
			page := &buildkite.ClusterQueuesListOptions{PerPage: perPage}
			for {
				queues, resp, err := r.Client.ClusterQueues.List(ctx, r.Organization, cluster.ID, page)
				if err != nil {
					return nil, fmt.Errorf("list the queues of %s: %w", cluster.Name, err)
				}
				for _, queue := range queues {
					names[queue.ID] = cluster.Name + "/" + queue.Key
				}
				if resp.NextPage == 0 {
					break
				}
				page.Page = resp.NextPage
			}
		}
		if resp.NextPage == 0 {
			return names, nil
		}
		clusters.Page = resp.NextPage
	}
}

// report puts what was found in order.
func (f *found) report(queues map[string]string) Report {
	out := Report{Jobs: f.jobs, States: f.states, Steps: ranked(f.steps, func(name string) string { return name })}
	for _, n := range f.states {
		out.Builds += n
	}
	out.Queues = ranked(f.waits, func(id string) string { return cmp.Or(queues[id], id) })
	for test, builds := range f.flaky {
		slices.Sort(builds)
		out.Flaky = append(out.Flaky, Flaky{Pipeline: test.pipeline, Step: test.step, Test: test.test, Builds: builds})
	}
	slices.SortFunc(out.Flaky, func(a, b Flaky) int {
		return cmp.Or(cmp.Compare(len(b.Builds), len(a.Builds)), cmp.Compare(a.Pipeline, b.Pipeline), cmp.Compare(a.Step, b.Step), cmp.Compare(a.Test, b.Test))
	})
	return out
}

// ranked sums up the times of each, the longest first by what 95 of 100 are within.
func ranked(times map[string][]time.Duration, name func(string) string) []Times {
	out := make([]Times, 0, len(times))
	for key, all := range times {
		slices.Sort(all)
		out = append(out, Times{Name: name(key), Count: len(all), Median: within(all, 50), P95: within(all, 95)})
	}
	slices.SortFunc(out, func(a, b Times) int { return cmp.Or(cmp.Compare(b.P95, a.P95), cmp.Compare(a.Name, b.Name)) })
	return out
}

// within is the time that so many of a hundred are within, of some in order.
func within(sorted []time.Duration, percent int) time.Duration {
	return sorted[(len(sorted)*percent+99)/100-1]
}
