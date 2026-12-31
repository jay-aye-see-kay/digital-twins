package prdomain_test

import (
	"database/sql"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/domains/domainstest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// rows is what a state has of check suites and workflow runs, for the tests of their rules.
type rows struct {
	t *testing.T
	*domainstest.State
}

func rowsOf(t *testing.T, w *story.World) rows {
	t.Helper()
	return rows{t, copied(t, w)}
}

// suiteRow is a check suite, and the workflow run that it is, in its latest attempt.
type suiteRow struct {
	App, TriggerActor string
	Rerequested       bool
	Workflow, HeadSHA string
	Runs              []int64
	Plan              prdomain.Plan
	Jobs              prdomain.RunJobs
	Attempt           int
	Stop              prdomain.Stop
	Waits             bool
	Status            prdomain.CheckStatus
	Conclusion        prdomain.CheckConclusion
}

// pullRow is a pull request, and what it spans.
type pullRow struct {
	Author               string
	State                prdomain.State
	Base, Head, HeadRepo string // HeadRepo "" for its own repository, or none
	HeadSHA              string
	Commits, Files       []string
}

// Pull is a pull request, and whether there is one.
func (r rows) Pull(repo string, number int) (is pullRow, ok bool) {
	r.t.Helper()
	list := statedb.Column[string]
	id, ok := r.id(`SELECT p.id FROM pulls p JOIN repos r ON r.id = p.repo_id WHERE r.full_name_key = ? AND p.number = ?`, repo, number)
	if !ok {
		return is, false
	}
	is = allRows(r, func(row *sql.Rows) (x pullRow, err error) {
		return x, row.Scan(&x.Author, &x.State, &x.Base, &x.Head, &x.HeadRepo, &x.HeadSHA)
	}, `SELECT a.login, i.state, p.base_branch, p.head_branch, COALESCE((SELECT full_name_key FROM repos WHERE id = p.head_repo_id AND id <> p.repo_id), ''), p.head_sha
		FROM pulls p JOIN issues i ON i.pull_id = p.id JOIN actors a ON a.id = i.author_id WHERE p.id = ?`, id)[0]
	is.Commits = allRows(r, list, `SELECT sha FROM pull_commits WHERE pull_id = ? ORDER BY pos`, id)
	is.Files = allRows(r, list, `SELECT path FROM pull_files WHERE pull_id = ? ORDER BY path`, id)
	return is, true
}

// Git is a repository's git store.
func (r rows) Git(repo string) (store *gitmodel.Store) {
	r.t.Helper()
	id, _ := r.id(`SELECT id FROM repos WHERE full_name_key = ?`, repo)
	if err := r.Rows.Ask(r.t.Context(), func(db statedb.DB) (err error) {
		store, err = prdb.Store(db, id)
		return err
	}); err != nil {
		r.t.Fatal(err)
	}
	return store
}

func allRows[T any](r rows, scan func(row *sql.Rows) (T, error), query string, args ...any) []T {
	r.t.Helper()
	out, err := statedb.QueryAll(r.t.Context(), r.DB(), scan, query, args...)
	if err != nil {
		r.t.Fatal(err)
	}
	return out
}

// CheckSuites are those of a repository, by ID. The state that a workflow run's row has is what its
// jobs come to.
func (r rows) CheckSuites(repo string) map[int64]suiteRow {
	r.t.Helper()
	out := map[int64]suiteRow{}
	for _, x := range allRows(r, func(row *sql.Rows) (x struct {
		id int64
		suiteRow
	}, err error) {
		return x, row.Scan(&x.id, &x.App, &x.TriggerActor, &x.Rerequested, &x.HeadSHA, &x.Workflow, &x.Attempt, &x.Stop, &x.Waits, &x.Status, &x.Conclusion)
	}, `SELECT s.id, g.slug, t.login, s.rerequested, s.head_sha, COALESCE(w.path, ''), COALESCE(wr.run_attempt, 0), COALESCE(a.stop, ''), COALESCE(a.waits, 0), COALESCE(a.status, ''), COALESCE(a.conclusion, '') FROM check_suites s JOIN repos p ON p.id = s.repo_id JOIN actors o ON o.id = p.owner_id JOIN apps g ON g.id = s.app_id JOIN actors t ON t.id = s.trigger_actor_id
		LEFT JOIN workflow_runs wr ON wr.suite_id = s.id LEFT JOIN workflows w ON w.id = wr.workflow_id LEFT JOIN workflow_attempts a ON a.suite_id = s.id AND a.attempt = wr.run_attempt
		WHERE o.login || '/' || p.name = ?`, repo) {
		out[x.id] = x.suiteRow
	}
	for _, w := range r.Writes() {
		if p, ok := w.Payload.(prdomain.WorkflowRunRequested); ok {
			if s, there := out[ids.Child(w.Seq, 1)]; there {
				s.Plan, s.Jobs = p.Jobs, prdomain.RunJobs{}
				out[ids.Child(w.Seq, 1)] = s
			}
		}
	}
	type run struct {
		suite, id int64
		place     int
		current   bool
		prdomain.SuiteRun
	}
	for _, x := range allRows(r, func(row *sql.Rows) (x run, err error) {
		return x, row.Scan(&x.suite, &x.id, &x.place, &x.current, &x.Status, &x.Conclusion, &x.Copied, &x.Unexpanded)
	}, `SELECT c.suite_id, c.id, COALESCE(c.job, 0), NOT c.superseded, c.status, COALESCE(c.conclusion, ''), c.copy_of IS NOT NULL, c.unexpanded FROM check_runs c ORDER BY c.id`) {
		if s, ok := out[x.suite]; ok {
			if s.Runs = append(s.Runs, x.id); x.place != 0 && x.current {
				s.Jobs[x.place] = x.SuiteRun
			}
			out[x.suite] = s
		}
	}
	for id, s := range out {
		if status, conclusion := s.Plan.State(s.Jobs, s.Stop, s.Waits); s.Plan != nil && (s.Status != status || s.Conclusion != conclusion) {
			r.t.Errorf("the run of suite %d is kept as %s %s, and its jobs say %s %s", id, s.Status, s.Conclusion, status, conclusion)
		}
	}
	return out
}

// checkRow is a check run.
type checkRow struct {
	Suite      int64
	Name       string
	Status     prdomain.CheckStatus
	Conclusion prdomain.CheckConclusion
}

// CheckRun is a check run, and whether there is one.
func (r rows) CheckRun(id int64) (is checkRow, ok bool) {
	r.t.Helper()
	all := allRows(r, func(row *sql.Rows) (x checkRow, err error) {
		return x, row.Scan(&x.Suite, &x.Name, &x.Status, &x.Conclusion)
	}, `SELECT suite_id, name, status, COALESCE(conclusion, '') FROM check_runs WHERE id = ?`, id)
	if len(all) == 0 {
		return is, false
	}
	return all[0], true
}

func (r rows) id(query string, args ...any) (id int64, ok bool) {
	r.t.Helper()
	all := allRows(r, statedb.Column[int64], query, args...)
	if len(all) == 0 {
		return 0, false
	}
	return all[0], true
}

// WorkflowJob is the check run of a job of a run's latest attempt, once it is made.
func (r rows) WorkflowJob(suite int64, name string) (id int64, ok bool) {
	r.t.Helper()
	return r.id(`SELECT id FROM check_runs WHERE suite_id = ? AND name = ? AND NOT superseded AND job IS NOT NULL`, suite, name)
}

// WorkflowArtifact is the newest artifact of a name that a run left.
func (r rows) WorkflowArtifact(suite int64, name string) (id int64, ok bool) {
	r.t.Helper()
	return r.id(`SELECT id FROM workflow_artifacts WHERE suite_id = ? AND name = ? ORDER BY id DESC`, suite, name)
}

// ConcurrencyGroups are those that something is in, by their names, case-folded.
func (r rows) ConcurrencyGroups() map[string][]prdomain.GroupMember {
	r.t.Helper()
	out := map[string][]prdomain.GroupMember{}
	for _, x := range allRows(r, func(row *sql.Rows) (x struct {
		group string
		prdomain.GroupMember
	}, err error) {
		return x, row.Scan(&x.group, &x.Suite, &x.Job)
	}, `SELECT group_key, suite_id, COALESCE(run_id, 0) FROM concurrency_members ORDER BY seq`) {
		out[x.group] = append(out[x.group], x.GroupMember)
	}
	return out
}
