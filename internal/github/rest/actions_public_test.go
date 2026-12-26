package rest

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/testinput"
)

// The twin's runs and jobs beside those of public repositories, as docs/public-ci.md
// has them: observed, not captured, and reduced, so what the reduction leaves out
// isn't compared. A body becomes a set of facts, such as "conclusion is null" or
// "html_url is https://github.com/{repo}/actions/runs/{id}", and facts are compared
// among bodies of one kind, such as a job that succeeded.

const publicCI = "../../../captures/20261226T113921Z-public-ci"

// publicBodies are the runs, those asked for as one of their attempts, and the jobs that
// there are, as they were answered.
func publicBodies(t *testing.T) (runs, attempts, jobs []map[string]any) {
	t.Helper()
	testinput.Files(t, publicCI)
	files, err := filepath.Glob(filepath.Join(publicCI, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		data, err := os.ReadFile(f) //nolint:gosec // G304: the repository's own files
		if err != nil {
			t.Fatal(err)
		}
		var x struct {
			Response struct {
				Body json.RawMessage `json:"body"`
			} `json:"response"`
		}
		if err := json.Unmarshal(data, &x); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		var body map[string]any
		if json.Unmarshal(x.Response.Body, &body) != nil {
			continue // a list, or a note
		}
		if _, one := body["workflow_id"]; one {
			attempts = append(attempts, body)
		}
		for key, into := range map[string]*[]map[string]any{"workflow_runs": &runs, "jobs": &jobs} {
			list, _ := body[key].([]any)
			for _, v := range list {
				if o, ok := v.(map[string]any); ok {
					*into = append(*into, o)
				}
			}
		}
	}
	return runs, attempts, jobs
}

// ofAttempt are the bodies of one attempt.
func ofAttempt(bodies []map[string]any, attempt float64) []map[string]any {
	return slices.DeleteFunc(slices.Clone(bodies), func(body map[string]any) bool { return body["run_attempt"] != attempt })
}

var digits = regexp.MustCompile(`\d+`)

// factsOf is a body's facts: each field's type, a string's form if it is a time or
// an address, and how its times stand to each other. ids are its own numbers by
// name, for its addresses, and repo its repository.
func factsOf(body map[string]any, repo string, own map[string]string) map[string]bool {
	out := map[string]bool{}
	for k, v := range body {
		out[k+" is "+formOf(v, repo, own)] = true
	}
	at := func(k string) string { s, _ := body[k].(string); return s }
	for _, pair := range [][2]string{{"created_at", "run_started_at"}, {"created_at", "started_at"}, {"started_at", "completed_at"}, {"created_at", "updated_at"}} {
		if a, b := at(pair[0]), at(pair[1]); a != "" && b != "" {
			out[fmt.Sprintf("%s to %s: %+d", pair[0], pair[1], strings.Compare(b, a))] = true
		}
	}
	return out
}

func formOf(v any, repo string, own map[string]string) string {
	switch v := v.(type) {
	case nil:
		return "null"
	case string:
		if strings.HasPrefix(v, "https://") {
			v = strings.Replace(v, repo, "{repo}", 1)
			return digits.ReplaceAllStringFunc(v, func(n string) string { return "{" + own[n] + "}" })
		}
		if len(v) == len("2026-12-26T00:00:00Z") && v[4] == '-' && v[10] == 'T' {
			return "a time ending " + v[19:]
		}
		return "a string"
	case []any:
		return "a list"
	case map[string]any:
		return "an object"
	}
	return fmt.Sprintf("a %T", v)
}

func number(v any) string { n, _ := v.(float64); return fmt.Sprintf("%.0f", n) }

// stateOf says which bodies are compared: what a run's or a job's fields hang on.
func stateOf(body map[string]any) string {
	kind := fmt.Sprint(body["status"], " ", body["conclusion"])
	if _, job := body["runner_id"]; job && body["runner_id"] == nil {
		kind += ", no runner"
	}
	return kind
}

// runFacts and jobFacts are the facts of a run and a job, whose repository is in
// their address.
func runFacts(run map[string]any) map[string]bool {
	return factsOf(run, repoIn(run), map[string]string{number(run["id"]): "id", number(run["check_suite_id"]): "suite"})
}

func jobFacts(job map[string]any) map[string]bool {
	out := factsOf(job, repoIn(job), map[string]string{number(job["id"]): "id", number(job["run_id"]): "run"})
	// GitHub's own runners; another's names are its owner's. None was seen in progress.
	if job["runner_group_name"] == "GitHub Actions" && job["status"] == "completed" {
		out[fmt.Sprintf("on GitHub's own, named after its ID: %t, in group %v", job["runner_name"] == "GitHub Actions "+number(job["runner_id"]), job["runner_group_id"])] = true
	}
	if list, ok := job["steps"].([]any); ok { // the twin's, as the reduction leaves them: those that didn't pass
		job = map[string]any{"steps": map[string]any{"others": slices.DeleteFunc(slices.Clone(list), func(s any) bool {
			step, _ := s.(map[string]any)
			return step["conclusion"] == "success"
		})}}
	}
	steps, _ := job["steps"].(map[string]any)
	others, _ := steps["others"].([]any)
	for _, s := range others {
		if s, ok := s.(map[string]any); ok && s["conclusion"] != nil {
			for f := range factsOf(s, "", nil) {
				out["a step's "+f] = true
			}
		}
	}
	delete(out, "steps is a list")
	delete(out, "steps is an object")
	return out
}

func repoIn(body map[string]any) string {
	_, rest, _ := strings.Cut(fmt.Sprint(body["html_url"]), "github.com/")
	repo, _, _ := strings.Cut(rest, "/actions/")
	return repo
}

// left out by the reduction (public.jq): the twin has them.
var reducedAway = regexp.MustCompile(`^(logs|artifacts|cancel|rerun|workflow)_url is `)

// publicDiffers are the facts that differ, each with why.
var publicDiffers = map[string]string{ //nolint:gochecknoglobals // a constant table
	"run, completed skipped: created_at to updated_at":                "GitHub's run of a lone skipped job is over a second after it was made; the twin skips in the same second",
	"job, completed cancelled, no runner: started_at to completed_at": "each public one was made as its run was stopped; the twin's was queued, and cancelled with no runner later",
}

// TestActionsBodiesMatchPublic: each fact of a run or a job of the twin's was seen of
// one in the same state, and each one that all of those had is the twin's. What
// differs is in publicDiffers, and what only some of the public ones have in
// docs/public-ci.md.
func TestActionsBodiesMatchPublic(t *testing.T) {
	t.Parallel()
	runs, _, jobs := publicBodies(t)
	f := newActionsWorld(t)
	ours := func(path string) map[string]any { return f.asPublic(t, path) }
	ourRuns, ourJobs := make([]map[string]any, 0, len(f.run)), make([]map[string]any, 0, len(f.job))
	for name := range f.run {
		ourRuns = append(ourRuns, ours(f.runPath(name)))
	}
	for name := range f.job {
		ourJobs = append(ourJobs, ours(f.jobPath(name)))
	}
	compareFacts(t, "run", ofAttempt(runs, 1), ourRuns, runFacts, 6)
	compareFacts(t, "job", ofAttempt(jobs, 1), ourJobs, jobFacts, 5)
}

// asPublic is an answer with GitHub's own addresses, as the twin's are on the origin it is
// asked at, or nil for one refused by name (TestActionsJob).
func (f actionsWorld) asPublic(t *testing.T, path string) map[string]any {
	t.Helper()
	r := f.get("", path)
	if r.Status != http.StatusOK {
		return nil
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(strings.ReplaceAll(r.Raw, "http://twin.test/", "https://api.github.com/")), &body); err != nil {
		t.Fatal(err)
	}
	return body
}

// compareFacts compares bodies kind by kind, and says so if fewer kinds than seen
// were on both sides.
func compareFacts(t *testing.T, what string, public, twins []map[string]any, facts func(map[string]any) map[string]bool, seen int) {
	t.Helper()
	some, all := map[string]map[string]bool{}, map[string]map[string]bool{}
	for _, body := range public {
		kind, had := stateOf(body), facts(body)
		if some[kind] == nil {
			some[kind], all[kind] = map[string]bool{}, maps.Clone(had)
		}
		maps.Copy(some[kind], had)
		maps.DeleteFunc(all[kind], func(fact string, _ bool) bool { return !had[fact] })
	}
	compared := map[string]bool{}
	differs := func(kind, fact, format string) {
		field, _, _ := strings.Cut(fact, ": ")
		if publicDiffers[what+", "+kind+": "+field] == "" {
			t.Errorf("%s, %s: "+format, what, kind, fact)
		}
	}
	for _, body := range twins {
		kind := stateOf(body)
		if body == nil || some[kind] == nil {
			continue
		}
		compared[kind] = true
		had := facts(body)
		for _, fact := range slices.Sorted(maps.Keys(had)) {
			if !some[kind][fact] && !reducedAway.MatchString(fact) {
				differs(kind, fact, "the twin's %s, and no public one's")
			}
		}
		for _, fact := range slices.Sorted(maps.Keys(all[kind])) {
			if !had[fact] {
				differs(kind, fact, "every public one's %s, and not the twin's")
			}
		}
	}
	if len(compared) != seen {
		t.Errorf("%s: compared %v, want %d kinds", what, slices.Sorted(maps.Keys(compared)), seen)
	}
}

// TestActionsIDsMatchPublic: a job's ID is its check run's, and the node IDs of runs,
// their suites and jobs have the form and the prefixes the twin makes.
func TestActionsIDsMatchPublic(t *testing.T) {
	t.Parallel()
	runs, attempts, jobs := publicBodies(t)
	is := func(node any, kind ids.Kind, id any) {
		got, _, entity, err := ids.ParseRepoNode(fmt.Sprint(node))
		if err != nil || got != kind || strconv.FormatInt(entity, 10) != number(id) {
			t.Errorf("%v is %s %d (%v), want %s %s", node, got, entity, err, kind, number(id))
		}
	}
	for _, r := range slices.Concat(runs, attempts) {
		is(r["node_id"], ids.WorkflowRun, r["id"])
		is(r["check_suite_node_id"], ids.CheckSuite, r["check_suite_id"])
	}
	for _, j := range jobs {
		is(j["node_id"], ids.CheckRun, j["id"])
		if !strings.HasSuffix(fmt.Sprint(j["check_run_url"]), "/check-runs/"+number(j["id"])) {
			t.Errorf("job %s is check run %v", number(j["id"]), j["check_run_url"])
		}
	}
}
