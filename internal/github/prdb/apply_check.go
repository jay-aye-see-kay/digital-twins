package prdb

import (
	"maps"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Card 140: check runs, and the suites their first run makes. A run's row
// holds its state as its writes left it (the effective status, the times
// filled in when not given); whether it reads stale is decided at read time
// (read_check.go), from stale_at and the read clock. Images are not kept: no
// API reads them back.

func checkTables() []string { //nolint:funlen // tables
	return []string{
		`CREATE TABLE check_suites (
		-- id is ids.Child of the write that made it (a run's create,
		-- check_suite_created or a push)
		id INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		app_id INTEGER NOT NULL REFERENCES apps (id) ON DELETE NO ACTION,
		trigger_actor_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		head_sha TEXT NOT NULL,
		-- the push it is of (card 141, check_pushes): NULL when none
		head_branch TEXT,
		before_sha TEXT,
		after_sha TEXT,
		-- set by a rerequest, cleared when a run in it is created or
		-- updated: it reads queued, with no conclusion, meanwhile
		rerequested INTEGER NOT NULL DEFAULT 0 CHECK (rerequested IN (0, 1)),
		created_at TEXT NOT NULL,
		-- moves with its runs and rerequests (believed)
		updated_at TEXT NOT NULL
	) STRICT`,
		`CREATE INDEX check_suites_by_commit ON check_suites (repo_id, head_sha, app_id, id)`,
		`CREATE TABLE check_runs (
		-- id is the sequence of the check_run_created
		id INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		suite_id INTEGER NOT NULL REFERENCES check_suites (id) ON DELETE CASCADE,
		app_id INTEGER NOT NULL REFERENCES apps (id) ON DELETE NO ACTION,
		head_sha TEXT NOT NULL,
		name TEXT NOT NULL,
		-- a GitHub Actions job's place in its run's plan (workflow_plan_jobs)
		job INTEGER,
		-- and the attempt it is of; whether a later attempt has it no more, as it is run
		-- again there or was copied into it, from copy_of; and whether it stands for its
		-- whole matrix, ended before that was expanded (prdomain.SuiteRun)
		attempt INTEGER,
		superseded INTEGER NOT NULL DEFAULT 0 CHECK (superseded IN (0, 1)),
		copy_of INTEGER,
		-- the place of the job that made it with its token, and whether that is run again
		-- (prdomain.GateReport.Older)
		maker INTEGER,
		replaced INTEGER NOT NULL DEFAULT 0 CHECK (replaced IN (0, 1)),
		unexpanded INTEGER NOT NULL DEFAULT 0 CHECK (unexpanded IN (0, 1)),
		-- the outputs a job was told to have, a JSON object, NULL if nobody did; whether it
		-- set none then, as no runner ended it; and the write that did (prdomain.SuiteRun)
		outputs TEXT,
		no_outputs INTEGER NOT NULL DEFAULT 0,
		ended_seq INTEGER,
		-- when a job was queued, when a runner took it, and when it was told to stop; and
		-- whether another in its concurrency group is to end it (prdomain.JobNow)
		queued_at TEXT,
		began_at TEXT,
		told_at TEXT,
		evicted INTEGER NOT NULL DEFAULT 0,
		-- what a reviewer said of a job that waits for its environment (prdomain.JobGate); and its
		-- deployment, 0 for none, with the last status the twin gave that, and what its runner made
		-- of the environment's url (prdomain.JobDeployment)
		reviewed TEXT NOT NULL DEFAULT '',
		deployment_id INTEGER NOT NULL DEFAULT 0,
		deployed TEXT NOT NULL DEFAULT '',
		environment_url TEXT NOT NULL DEFAULT '',
		-- as the writes left it; completed exactly when it has a conclusion
		status TEXT NOT NULL CHECK (status IN ('queued', 'in_progress', 'completed', 'pending', 'waiting')), -- pending and waiting are a job's alone
		-- waiting_since is when a job began to wait for its environment, NULL once it doesn't
		waiting_since TEXT,
		conclusion TEXT CHECK (conclusion IN ('action_required', 'cancelled', 'failure', 'neutral', 'success', 'skipped', 'timed_out')),
		started_at TEXT,
		completed_at TEXT,
		details_url TEXT,
		external_id TEXT,
		output_title TEXT,
		output_summary TEXT,
		output_text TEXT,
		annotations_count INTEGER NOT NULL DEFAULT 0,
		-- the buttons that its App gives it once it is completed ([]prdomain.CheckAction), as
		-- JSON, which no API reads back
		actions TEXT NOT NULL DEFAULT '[]',
		created_at TEXT NOT NULL,
		-- created_at plus prdomain.CheckRunStaleAfter: from then an
		-- incomplete run reads completed and stale. NULL for a GitHub Actions
		-- job, which never does (prdomain's actions_limits.go)
		stale_at TEXT,
		CHECK ((status = 'completed') = (conclusion IS NOT NULL))
	) STRICT`,
	}
}

func checkRunIndexes() []string {
	return []string{
		`CREATE INDEX check_runs_by_commit ON check_runs (repo_id, head_sha, id)`,
		`CREATE INDEX check_runs_by_suite ON check_runs (suite_id, id)`,
		// Those that a later attempt hasn't replaced, which every write of a check's reads.
		`CREATE INDEX check_runs_current_by_commit ON check_runs (repo_id, head_sha, id) WHERE superseded = 0`,
		`CREATE INDEX check_runs_current_by_suite ON check_runs (suite_id, id) WHERE superseded = 0`,
	}
}

// checkAnnotationTables are check runs' annotations (card 140).
func checkAnnotationTables() []string {
	return []string{
		`CREATE TABLE check_annotations (
		-- id is ids.Child of the create or update that supplied the annotation
		id INTEGER PRIMARY KEY,
		run_id INTEGER NOT NULL REFERENCES check_runs (id) ON DELETE CASCADE,
		-- from 1, in the order the run's writes gave them
		pos INTEGER NOT NULL,
		path TEXT NOT NULL,
		start_line INTEGER NOT NULL,
		end_line INTEGER NOT NULL,
		start_column INTEGER,
		end_column INTEGER,
		level TEXT NOT NULL CHECK (level IN ('notice', 'warning', 'failure')),
		message TEXT NOT NULL,
		title TEXT,
		raw_details TEXT,
		UNIQUE (run_id, pos)
	) STRICT`,
	}
}

// applyCheckRunCreated records a run, in its App's suite for the commit,
// making the suite if it is the first.
func applyCheckRunCreated(tx statedb.Tx, w write.Write, p prdomain.CheckRunCreated) {
	repo := repoIDOf(tx, p.Repo)
	app := actorIDOf(tx, w.Actor) // an App's bot has its App's ID
	suite := suiteOfNew(tx, w, repo, app, p)
	if p.CopyOf != 0 {
		copyJob(tx, w, p.CopyOf)
		return
	}
	status, conclusion := p.Status, p.Conclusion
	if status == "" {
		status = prdomain.CheckQueued
	}
	var completed any
	if conclusion != "" {
		status, completed = prdomain.CheckCompleted, ts(w)
		if p.CompletedAt != nil {
			completed = statedb.FormatTime(*p.CompletedAt)
		}
	}
	started := ts(w) // believed: a run made without started_at starts when made
	if p.StartedAt != nil {
		started = statedb.FormatTime(*p.StartedAt)
	}
	var title, summary, text *string
	if p.Output != nil {
		title, summary, text = p.Output.Title, p.Output.Summary, p.Output.Text
	}
	var job any
	var unexpanded bool
	var stale any = statedb.FormatTime(w.At.Add(prdomain.CheckRunStaleAfter))
	var queued, ended any
	if p.Job != 0 {
		job, stale, queued = p.Job, nil, ts(w)
		if conclusion != "" {
			ended = w.Seq
			unexpanded = standsForMatrix(tx, suite, p.Job)
		}
	}
	tx.Exec(`INSERT INTO check_runs (id, repo_id, suite_id, app_id, head_sha, name, job, attempt, unexpanded, status, conclusion,
		started_at, completed_at, details_url, external_id, output_title, output_summary, output_text, created_at, stale_at, maker, waiting_since, queued_at, no_outputs, ended_seq)
		VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, (SELECT run_attempt FROM workflow_runs WHERE suite_id = ?3 AND ?7 IS NOT NULL), ?8, ?9, ?10, ?11, ?12, ?13, ?14, ?15, ?16, ?17, ?18, ?19, (SELECT job FROM check_runs WHERE id = ?20),
			CASE WHEN ?9 = 'waiting' THEN ?18 END, ?21, ?22 IS NOT NULL, ?22)`,
		w.Seq, repo, suite, app, p.HeadSHA, p.Name, job, b2i(unexpanded), string(status), null(string(conclusion)),
		started, completed, p.DetailsURL, p.ExternalID, title, summary, text, ts(w), stale, w.Job, queued, ended)
	annotate(tx, w.Seq, w.Seq, p.Output)
	setActions(tx, w.Seq, p.Actions)
	if p.Job != 0 {
		jobInGroup(tx, w, suite, w.Seq, p.Concurrency)
	}
}

// setActions gives a check run its buttons, in place of any that it had, if a write has some.
func setActions(tx statedb.Tx, run int64, actions []prdomain.CheckAction) {
	if len(actions) == 0 {
		return
	}
	tx.Exec(`UPDATE check_runs SET actions = ? WHERE id = ?`, inJSON(actions), run)
}

// suiteOfNew is the suite a new run is in: the one that a GitHub Actions job names, its
// workflow run's; the job's, of a run that a job makes with its token; or its App's for the
// commit.
func suiteOfNew(tx statedb.Tx, w write.Write, repo, app int64, p prdomain.CheckRunCreated) (suite int64) {
	switch suite = p.CheckSuite; {
	case w.Job != 0:
		suite = statedb.One[int64](tx.DB, `SELECT suite_id FROM check_runs WHERE id = ?`, w.Job)
	case suite == 0:
		return suiteFor(tx, w, repo, app, p.HeadSHA)
	}
	tx.Exec(`UPDATE check_suites SET updated_at = ?, rerequested = 0 WHERE id = ?`, ts(w), suite)
	return suite
}

// suiteFor is the App's suite for the commit, made now, with the write's
// child ID, if there is none (believed: one per App per head SHA).
func suiteFor(tx statedb.Tx, w write.Write, repo, app int64, sha string) int64 {
	if id := appSuite(tx.DB, repo, app, sha); id != 0 {
		tx.Exec(`UPDATE check_suites SET updated_at = ?, rerequested = 0 WHERE id = ?`, ts(w), id)
		return id
	}
	id := ids.Child(w.Seq, 1)
	insertSuite(tx, w, newSuite{id: id, repo: repo, app: app, sha: sha})
	return id
}

// annotate appends an output's annotations to a run's. The ID of each is a child of the
// write, or the next one free after a job copied with more than a write has children for
// (copyJob): so IDs always rise.
func annotate(tx statedb.Tx, seq, run int64, out *prdomain.CheckOutput) {
	if out == nil || len(out.Annotations) == 0 {
		return
	}
	n := statedb.One[int](tx.DB, `SELECT annotations_count FROM check_runs WHERE id = ?`, run)
	for i, a := range out.Annotations {
		tx.ExecAll(`INSERT INTO check_annotations (id, run_id, pos, path, start_line, end_line, start_column, end_column,
			level, message, title, raw_details) VALUES (max(?, (SELECT COALESCE(max(id), 0) + 1 FROM check_annotations)), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			ids.Child(seq, i+1), run, n+i+1, a.Path, a.StartLine, a.EndLine, a.StartColumn, a.EndColumn, string(a.Level), a.Message, a.Title, a.RawDetails)
	}
	tx.Exec(`UPDATE check_runs SET annotations_count = ? WHERE id = ?`, n+len(out.Annotations), run)
}

// jobTimes sets since when a job waits for its environment, when it is queued after it waited,
// when a runner takes it and what ends it. One that ended without a runner, or that the twin
// ended itself, set no outputs.
func jobTimes(db statedb.DB, set map[string]any, was string, p prdomain.CheckRunUpdated, w write.Write) {
	if p.Status == prdomain.CheckWaiting {
		set["waiting_since"], set["reviewed"] = ts(w), ""
	} else if was == string(prdomain.CheckWaiting) && (p.Status != "" || p.Conclusion != "") {
		set["waiting_since"] = nil
	}
	if p.Status == prdomain.CheckQueued && (was == string(prdomain.CheckPending) || was == string(prdomain.CheckWaiting)) {
		set["queued_at"] = ts(w)
	}
	if p.Runner != nil {
		set["began_at"] = ts(w)
	}
	if p.EnvironmentURL != nil {
		set["environment_url"] = *p.EnvironmentURL
	}
	if p.Conclusion == "" {
		return
	}
	set["ended_seq"] = w.Seq
	switch {
	case was != string(prdomain.CheckInProgress) && p.Runner == nil:
		set["no_outputs"] = 1
	case p.Outputs != nil:
		set["outputs"] = inJSON(p.Outputs)
	default:
		var suite int64
		if db.Get(`SELECT suite_id FROM check_runs WHERE id = ? AND job IS NOT NULL`, []any{p.Run}, &suite) {
			if r, ok := runNow(db, suite, w.At); ok && ownStep(r, w.At, p) {
				set["no_outputs"] = 1
			}
		}
	}
}

func setOutput(set map[string]any, o *prdomain.CheckOutput) {
	if o == nil {
		return
	}
	set["output_summary"] = *o.Summary
	if o.Title != nil {
		set["output_title"] = *o.Title
	}
	if o.Text != nil {
		set["output_text"] = *o.Text
	}
}

// applyCheckRunUpdated changes the fields an update gives. A conclusion
// completes the run; completed_at, when not given, is the time it completed
// (believed), kept if it had already.
func applyCheckRunUpdated(tx statedb.Tx, w write.Write, p prdomain.CheckRunUpdated) {
	var suite int64
	var status string
	tx.Row(`SELECT suite_id, status FROM check_runs WHERE id = ?`, []any{p.Run}, &suite, &status)
	set := map[string]any{}
	if p.Name != nil {
		set["name"] = *p.Name
	}
	if p.Status != "" {
		set["status"] = string(p.Status)
	}
	jobTimes(tx.DB, set, status, p, w)
	if p.Conclusion != "" {
		set["status"], set["conclusion"] = string(prdomain.CheckCompleted), string(p.Conclusion)
		if status != string(prdomain.CheckCompleted) {
			set["completed_at"] = ts(w)
		}
	}
	if p.CompletedAt != nil {
		set["completed_at"] = statedb.FormatTime(*p.CompletedAt)
	}
	if p.StartedAt != nil {
		set["started_at"] = statedb.FormatTime(*p.StartedAt)
	} else if p.Runner != nil { // a job starts as it gets one
		set["started_at"] = ts(w)
	}
	if p.DetailsURL != nil {
		set["details_url"] = *p.DetailsURL
	}
	if p.ExternalID != nil {
		set["external_id"] = *p.ExternalID
	}
	setOutput(set, p.Output)
	if len(set) > 0 {
		cols := slices.Sorted(maps.Keys(set))
		args := make([]any, 0, len(cols)+1)
		for i, col := range cols {
			args = append(args, set[col])
			cols[i] = col + " = ?"
		}
		// One statement, so the status and conclusion change together.
		tx.Exec(`UPDATE check_runs SET `+strings.Join(cols, ", ")+` WHERE id = ?`, append(args, p.Run)...)
	}
	annotate(tx, w.Seq, p.Run, p.Output)
	setActions(tx, p.Run, p.Actions)
	reportJob(tx, w, p)
	tx.Exec(`UPDATE check_suites SET updated_at = ?, rerequested = 0 WHERE id = ?`, ts(w), suite)
	jobInGroup(tx, w, suite, p.Run, p.Concurrency)
}

// checkFeature is card 140's: check runs, their suites' rows and their
// annotations.
func checkFeature() feature {
	why := "domain-checks.md updatedAt: a check run is the commit's (C9)"
	return feature{
		tables: slices.Concat(checkTables(), checkRunIndexes(), checkAnnotationTables()),
		// What they bump (card 140): a check run is on a commit, not on a pull request, and moves
		// nothing (believed: docs/domain-checks.md C9).
		writes: []change{
			{statedb.Checked(checkCheckRunCreated, applyCheckRunCreated), none(orgdb.Believed, why)},
			{statedb.Checked(checkCheckRunUpdated, applyCheckRunUpdated), none(orgdb.Believed, why)},
			// A button pressed is told to the run's App, by its webhook, and to nobody else.
			{statedb.Checked(checkCheckRunActionRequested, nil), none(orgdb.Believed, "a button pressed changes no check, and moves nothing")},
		},
	}
}
