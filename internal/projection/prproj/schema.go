package prproj

// Schema implements projection.Module: the pull request domain's tables, from
// docs/domain-pull-requests.md, each in its feature (features). It must come
// after orgproj's, whose tables it references. Both APIs read these rows.
//
// The conventions are orgproj's (internal/projection/orgproj/schema.go):
// database IDs are the sequence of the event that created the row, or
// ids.Child of it for the second and later comments of one review; node IDs are never stored;
// timestamps are text in projection.TimeFormat; empty optional text is NULL;
// columns marked derived are written only by systems; tables are STRICT with
// foreign keys on; and every row that belongs to a repository goes with it
// (ON DELETE CASCADE, through the repository, its pull request, its label or
// its commit), so repo_deleted deletes it; every other reference says ON
// DELETE NO ACTION (schema_test.go).
//
// Issues and pull requests are one model (card 089, docs/domain-issues.md):
// issues has a row for every number of a repository, a plain issue or a pull
// request's issue facet, with what GitHub's issue has (title, body, state,
// lock, milestone, timestamps, the closer, the comment counts); pulls has
// what only a pull request has, and issues.pull_id joins them. The facets
// (issue_labels, issue_assignees, issue_comments, reactions) hang on the
// issue, so a facet is written once for both.
//
// A pull request has two database IDs on GitHub (the pull's and the issue's).
// pulls.id is the pull's, the sequence of pr_opened; issues.id is ids.Child
// of the opening event's sequence, a plain issue's as a pull request's, so
// issue IDs rise with the numbers they were opened with.
func (m *Module) Schema() []string { return m.wiring.Tables }
