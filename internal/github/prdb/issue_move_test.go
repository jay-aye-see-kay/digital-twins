package prdb_test

import (
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
)

// TestIssueMovesProject is card 092's rows: an issue opened with a type
// (and the type's deletion clearing it), a deleted issue's number staying
// used, and a transfer remapping labels and the milestone by name and
// taking the target's next number.
func TestIssueMovesProject(t *testing.T) {
	t.Parallel()
	w := mini(time.Second)
	w.Do("alice", orgdomain.RepoCreated{Owner: "acme", Name: "web", Visibility: orgdomain.Public, AutoInit: true})
	w.Wait(orgdomain.SetupTime)
	api, web := w.Repo("acme/api").By("alice"), w.Repo("acme/web").By("alice")
	api.Label("only-here", "", "")
	api.Milestone("v1")
	api.Milestone("v2")
	web.Milestone("v2")
	w.Do("alice", orgdomain.IssueTypeCreated{Org: "acme", Name: "Epic", Enabled: true})

	typed := api.OpenIssue("alice", "Typed").WithType("Epic")
	typed.Number()
	typed.By("alice").Close(prdomain.NotPlanned)
	gone := api.OpenIssue("alice", "Gone")
	gone.Number()
	gone.By("alice").Delete()
	moving := api.OpenIssue("alice", "Moving").WithLabels("bug", "only-here").InMilestone(2)
	moving.Number()
	moving.By("alice").TransferTo("acme/web")
	api.OpenIssue("alice", "After").Number()
	tw := load(t, w)

	issue := `SELECT %s FROM issues i JOIN repos r ON r.id = i.repo_id WHERE r.full_name_key = ? AND i.title = ?`
	col := func(c, repo, title string) string { return tw.value(fmt.Sprintf(issue, c), repo, title) }
	if got := tw.value(`SELECT t.name FROM issues i JOIN issue_types t ON t.id = i.type_id WHERE i.title = 'Typed'`); got != "Epic" {
		t.Errorf("type: %s", got)
	}
	if got := col("i.number", "acme/api", "After"); got != "4" {
		t.Errorf("the number after a deleted and a transferred issue: %s, want 4 (numbers aren't reused)", got)
	}
	if got := col("i.number", "acme/web", "Moving"); got != "1" {
		t.Errorf("the transferred issue's number: %s", got)
	}
	checkTransferred(t, tw)

	// Deleting the type clears it from the issue.
	id, err := strconv.ParseInt(tw.value(`SELECT type_id FROM issues WHERE title = 'Typed'`), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	w.Do("alice", orgdomain.IssueTypeDeleted{Org: "acme", ID: id})
	tw = load(t, w)
	if got := tw.value(`SELECT COALESCE(type_id, 'none') FROM issues WHERE title = 'Typed'`); got != "none" {
		t.Errorf("a deleted type stays on its issue: %s", got)
	}
}

// checkTransferred is TestIssueMovesProject's transferred issue's labels
// and milestone, and the numbers gone from acme/api.
func checkTransferred(t *testing.T, tw *twin) {
	t.Helper()
	labels := `SELECT group_concat(l.name || '@' || lr.name, ',') FROM issue_labels il JOIN labels l ON l.id = il.label_id JOIN repos lr ON lr.id = l.repo_id
		JOIN issues i ON i.id = il.issue_id WHERE i.title = 'Moving'`
	if got := tw.value(labels); got != "bug@web" {
		t.Errorf("transferred labels: %s, want web's bug only", got)
	}
	if got := tw.value(`SELECT m.title || '@' || r.name FROM issues i JOIN milestones m ON m.id = i.milestone_id JOIN repos r ON r.id = m.repo_id WHERE i.title = 'Moving'`); got != "v2@web" {
		t.Errorf("transferred milestone: %s, want web's v2", got)
	}
	if got := tw.value(`SELECT group_concat(kind || ' ' || number, ',') FROM (SELECT kind, number FROM gone_issues ORDER BY number)`); got != "deleted 2,transferred 3" {
		t.Errorf("gone numbers: %s", got)
	}
}
