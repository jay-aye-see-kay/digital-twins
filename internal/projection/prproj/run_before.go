package prproj

import (
	"encoding/json"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// What a write is about as it was before it, for the runs that it starts: that an edit changed
// something, or what is gone now. The rows say all the rest once it is done.

// wasBefore is what a write names, as it was: an issue or a pull request, a release, or a check run.
type wasBefore struct {
	Title, Body string
	Milestone   int
	Locked      bool
	Type        int64
	Planning    prdomain.PlanningStatus
	Auto        bool   // auto-merge was enabled
	Head        string // a pull request's
	// Issue is an issue that is about to go, as a payload has it.
	Issue   *workflowplan.Value
	Release *releaseNow
	// RunOver is that the check run had completed, and SuiteOver that all of its suite's had.
	RunOver, SuiteOver bool
}

func wasTables() []string {
	return []string{
		// The wasBefore of the write that is being done, a JSON object: a row only until run_starts
		// has read it.
		`CREATE TABLE was_before (told TEXT NOT NULL) STRICT`,
	}
}

// noteBefore keeps what the write is about to change, if a run may hang on it.
func noteBefore(tx projection.Tx, ev eventlog.Event) error {
	var was wasBefore
	switch p := ev.Payload.(type) {
	case prdomain.PREnqueued:
		was.Auto = tx.Has(`SELECT 1 FROM auto_merges a JOIN pulls p ON p.id = a.pull_id JOIN repos r ON r.id = p.repo_id WHERE r.full_name_key = ? AND p.number = ?`, key(p.Repo), p.Number)
	case prdomain.IssueEdited, prdomain.PREdited, prdomain.PRReopened, prdomain.IssueMilestoned, prdomain.IssueDemilestoned, prdomain.IssueLocked, prdomain.IssueUnlocked,
		prdomain.IssueTypeChanged, prdomain.IssueClosed, prdomain.IssueReopened, prdomain.IssueAssigned, prdomain.IssueUnassigned, prdomain.IssueDeleted, prdomain.IssueTransferred:
		repo, number := p.(prdomain.IssueEvent).Issue() //nolint:forcetypeassert // each names its issue
		is, ok := issueNow(tx.DB, `r.full_name_key = ? AND i.number = ?`, key(repo), number)
		if !ok {
			return nil
		}
		was = wasBefore{Title: is.title, Body: is.body, Milestone: is.milestone, Locked: is.locked, Type: is.typeID, Planning: is.planning()}
		tx.Get(`SELECT COALESCE(head_sha, '') FROM pulls WHERE id = ?`, []any{is.pull}, &was.Head)
		switch p.(type) {
		case prdomain.IssueDeleted, prdomain.IssueTransferred:
			was.Issue = new(issueValue(tx.DB, is))
		}
	case prdomain.ReleaseEdited:
		was.Release = releaseAt(tx.DB, p.Release)
	case prdomain.ReleasePublished:
		was.Release = releaseAt(tx.DB, p.Release)
	case prdomain.ReleaseDeleted:
		was.Release = releaseAt(tx.DB, p.Release)
	case prdomain.CheckRunUpdated:
		if prdomain.ByActions(ev) {
			return nil // a job's, whose run says it
		}
		var suite int64
		tx.Get(`SELECT suite_id, status = 'completed' FROM check_runs WHERE id = ?`, []any{p.Run}, &suite, &was.RunOver)
		was.SuiteOver = suiteOver(tx.DB, suite)
	default:
		return nil
	}
	told, err := json.Marshal(was) //nolint:musttag // the twin's own, read back as it was written
	if err != nil {
		return fmt.Errorf("%w: what was there before: %w", projection.ErrFault, err)
	}
	tx.Exec(`INSERT INTO was_before (told) VALUES (?)`, string(told))
	return nil
}

func takeBefore(tx projection.Tx) (was wasBefore) {
	if tx.Get(`SELECT told FROM was_before`, nil, projection.ScanJSON(&was)) {
		tx.Exec(`DELETE FROM was_before`)
	}
	return was
}
