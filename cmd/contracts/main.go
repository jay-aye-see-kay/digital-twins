// Command contracts runs registered offline workflow examples, not an API coverage survey.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
)

type contract struct {
	name, test, source, limitations string
}

// Each entry is an independently required example. Subtests are registered by
// name so deleting or skipping one cannot silently improve the report.
func registry() []contract {
	const pagination = "https://docs.github.com/en/graphql/guides/using-pagination-in-the-graphql-api"
	return []contract{
		{"Ingestion as a user", "TestReadOnlyIngestionWorkflow/user", pagination, "Offline seeded world; pagination under change is believed, not captured."},
		{"Ingestion as an installation", "TestReadOnlyIngestionWorkflow/installation", pagination, "Offline seeded world; pagination under change is believed, not captured."},
		{"Open a pull request", "TestConsumerOpensPullRequest", "https://docs.github.com/en/rest/pulls/pulls#create-a-pull-request", "Same-repository branch, read back through REST and GraphQL; not issue conversion or App writes."},
		{"Pull request lifecycle", "TestConsumerPullRequestLifecycle", "https://docs.github.com/en/rest/pulls/pulls#update-a-pull-request", "One authorized actor and PR; REST/GraphQL agreement is not independent live evidence."},
		{"App reader startup", "TestAppReaderStartup", "https://docs.github.com/en/rest/apps/apps#create-an-installation-access-token-for-an-app", "Installation discovery, scoped repository and file reads; no token renewal."},
		{"Rerequest a review", "TestConsumerRerequestsReview", "https://docs.github.com/en/rest/pulls/review-requests", "A user who reviewed and isn't asked; not teams, a non-writer or a user already asked."},
		{"Read a pull request's check rollup", "TestConsumerReadsRollup", "https://docs.github.com/en/graphql/reference/objects#statuscheckrollup", "REST reports from a user and one App, read on the pull request and its head commit; state, counts and superseded attempts are believed, no capture. No required checks or Actions."},
		{"Gate on a commit's statuses", "TestConsumerGatesOnCommitStatus", "https://docs.github.com/en/rest/commits/statuses", "Statuses posted by a writer on two contexts, read as REST's combined state and newest-first history and GraphQL's Commit.status; believed, no capture; not an App's token, required contexts or check runs."},
		{"Read an App's check runs", "TestConsumerReadsAppCheckRuns", "https://docs.github.com/en/rest/checks/runs", "Two runs on a PR head, their status transitions, appended annotations, ref filters and a user's refused write; believed, no capture."},
		{"Upsert an App check run", "TestConsumerUpsertsAppCheckRun", "https://docs.github.com/en/rest/checks/runs#list-check-runs-for-a-git-reference", "Sequential client-side lookup, create, update and no-op on one head; a new head leaves the old run intact. Not concurrent writers; no capture."},
		{"See a check suite on push", "TestConsumerSeesSuiteOnPush", "https://docs.github.com/en/rest/checks/suites", "A contents push to a same-repository PR head, CI conclusions, suite rerequest and disabling automatic suites for the next push; believed, no capture. Not Actions or webhook delivery."},
		{"Find a commit's pull requests", "TestConsumerFindsPullRequestsOfCommits", "https://docs.github.com/en/rest/commits/commits#list-pull-requests-associated-with-a-commit", "Default-branch history after merge, squash and rebase, and an open head; believed, no capture; not forks."},
		{"Request and remove reviewers", "TestConsumerRequestsAndRemovesReviewers", "https://docs.github.com/en/rest/pulls/review-requests", "Seeded reviewers and authorized requester; not all refusal cases."},
		{"Threads, comments and viewed files over GraphQL", "TestConsumerTendsThreadsOverGraphQL", "https://docs.github.com/en/graphql/reference/mutations#resolvereviewthread", "Edit a comment, delete a reply, resolve and unresolve, mark and unmark a file viewed; not resolution reasons, an admin's edit, deleting a thread's first comment while it has replies, or archiving."},
		{"Review over GraphQL", "TestConsumerReviewsOverGraphQL", "https://docs.github.com/en/graphql/reference/mutations#addpullrequestreview", "Pending review with a thread, a second thread added to it, submit, reply, edit and dismiss read back over REST; not editing or deleting a pending comment."},
		{"Pull request lifecycle over GraphQL", "TestConsumerPullRequestLifecycleOverGraphQL", "https://docs.github.com/en/graphql/reference/mutations#createpullrequest", "Same-repository head; create, ask, edit with a label, close, reopen and rerequest read back over REST; not forks, teams or replacing reviewers."},
		{"Retarget a stacked pull request", "TestConsumerRetargetsStackedPullRequest", "https://docs.github.com/en/rest/pulls/pulls#update-a-pull-request", "An open same-repository pull request without approvals moved between bases over GraphQL and REST; believed, not captured; an approval under a stale-approval rule refuses the change."},
		{"Toggle draft status", "TestConsumerTogglesDraft", "https://docs.github.com/en/graphql/reference/mutations#convertpullrequesttodraft", "Open pull request; GraphQL transitions read back through both APIs."},
		{"Discard a pending review", "TestConsumerDiscardsPendingReview", "https://docs.github.com/en/rest/pulls/reviews#delete-a-pending-review-for-a-pull-request", "Author deletes a draft and its comments; not deletion of a submitted review."},
		{"Dismiss an approval", "TestConsumerDismissesApproval", "https://docs.github.com/en/rest/pulls/reviews#dismiss-a-review-for-a-pull-request", "Authorized dismissal and its effect on the review decision; not all branch policies."},
		{"Submit a pending review", "TestConsumerSubmitsPendingReview", "https://docs.github.com/en/rest/pulls/reviews#submit-a-review-for-a-pull-request", "Author-only pending review becomes visible with stable IDs; no intervening push."},
		{"Submit a review", "TestConsumerCreatesReview", "https://docs.github.com/en/rest/pulls/reviews#create-a-review-for-a-pull-request", "Current diff and individual reviewer; not team request clearing or pending review submission."},
		{"Post a review comment", "TestConsumerPostsReviewComment", createReviewComment, "Current diff (legacy positions: TestConsumerCommentsByPosition; an earlier commit: TestConsumerReviewsAnEarlierCommit)."},
		{"Comment by diff position and across the sides", "TestConsumerCommentsByPosition", createReviewComment, "One-hunk diff of the head, read back over GraphQL; placing by position and ranges across the sides are believed, not captured; not a later hunk's header or a renamed file."},
		{"Comment on an earlier commit of the pull request", "TestConsumerReviewsAnEarlierCommit", createReviewComment, "A commit_id read before a push: a line the push kept follows to the head, a changed one is outdated, read back over GraphQL; believed, not captured (card 134b). A commit not in the pull request is refused (501, believed 422); a reply or a pending review's submission on an earlier commit isn't modelled."},
		{"Reply to a review comment", "TestConsumerRepliesToReviewComment", "https://docs.github.com/en/rest/pulls/comments#create-a-reply-for-a-review-comment", "Reply to a published root comment, not another reply."},
		{"Edit and delete review comments", "TestConsumerEditsAndDeletesReviewComments", "https://docs.github.com/en/rest/pulls/comments#update-a-review-comment-for-a-pull-request", "Authors edit a comment and a submitted review and delete a reply; not an admin's edit, a pending review's comments, or a thread's first comment while it has replies."},
		{"Merge, update and revert over GraphQL", "TestConsumerMergesOverGraphQL", "https://docs.github.com/en/graphql/reference/mutations#mergepullrequest", "Squash at the head after the review rule, a merge update of a second branch, a revert opened as a pull request; not conflicts, rebase updates or auto-merge."},
		{"Merge a pull request", "TestConsumerMergesPullRequest", "https://docs.github.com/en/rest/pulls/pulls#merge-a-pull-request", "Merge commit at the head SHA after the review rule; not squash or rebase, async merges, a non-writer or a closed or draft pull request."},
		{"Follow a squash-only policy", "TestConsumerFollowsSquashOnlyPolicy", "https://docs.github.com/en/rest/repos/repos#update-a-repository", "Merge methods and squash text set over REST, read and obeyed over both APIs; the 405's words and the text are believed, not captured; not rebase."},
		{"Merge, deleting the head branch", "TestConsumerMergesDeletingHeadBranch", "https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/configuring-pull-request-merges/managing-the-automatic-deletion-of-branches", "A same-repository head nothing else uses, deleted by the merger after a REST merge, read over both APIs; believed, not captured; not a head another open pull request shares."},
		{"Merge the base of a stacked pull request", "TestConsumerMergesStackedPullRequestBase", "https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/configuring-pull-request-merges/managing-the-automatic-deletion-of-branches", "The bottom of a two-pull-request stack merged over GraphQL, its head deleted and the top retargeted onto main, read over both APIs; the event's actor, time and bump are believed, not captured; not a retarget that fails (refused by name) or a head another open pull request shares."},
		{"Rename the default branch", "TestConsumerRenamesDefaultBranch", "https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-branches-in-your-repository/renaming-a-branch", "The default branch renamed by an admin and an open pull request's head by a writer, read over both APIs: the default branch, the pull request's base and head and its BaseRefChangedEvent; the event, its actor and the bump are believed, not captured; not a fork's head or a writer renaming the default branch (refused by name)."},
		{"Choose a merge method", "TestConsumerChoosesMergeMethod", "https://docs.github.com/en/rest/pulls/pulls#get-a-pull-request", "REST's rebaseable and GraphQL's canBeRebased agreeing on a two-author pull request, squashed with a Co-authored-by trailer for the other author, read over both APIs; the test rebase and the trailer format are believed, rebaseable for clean and conflicting pull requests captured; not a rebase GitHub refuses for another reason."},
		{"Check out a pull request's test merge", "TestConsumerChecksOutTestMerge", "https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#pull_request", "A clean pull request's refs/pull/N/merge fetched and checked out with git, agreeing with merge_commit_sha and potentialMergeCommit, gone after a close; the ref's lifetime is believed, not captured, and the SHA is the twin's own; not a fork's pull request or SSH."},
		{"Update a pull request branch", "TestConsumerUpdatesPullRequestBranch", "https://docs.github.com/en/rest/pulls/pulls#update-a-pull-request-branch", "Base merged into a same-repository head at once; not a fork's head, conflicts, a non-writer or a closed pull request."},
		{"Merge a pull request asynchronously", "TestConsumerMergesPullRequestAsync", "https://docs.github.com/en/rest/pulls/pulls#merge-a-pull-request-asynchronously", "Merged in the request's tick, so the result reads merged at once; not a merge queue, failed results or a draft."},
		{"Pull request timeline sync", "TestConsumerSyncsPullRequestTimeline", "https://docs.github.com/en/graphql/reference/objects#pullrequest", "A pull request without review threads, read with itemTypes and cursors and over REST by Link header, resumed after a review; item placement is believed, not captured."},
		{"Threaded pull request timeline sync", "TestConsumerSyncsThreadedPullRequestTimeline", "https://docs.github.com/en/rest/issues/timeline", "Reviews, review threads (line-commented) and a stale approval's dismissal, read with itemTypes and cursors and over REST by Link header, resumed after a review and a push; placement is believed, not captured."},
		{"Review thread sync (100)", "TestReviewThreadIngestionWorkflow/pull-1-100-items", pagination, "Seeded threads and replies, no concurrent changes."},
		{"Review thread sync (101)", "TestReviewThreadIngestionWorkflow/pull-2-101-items", pagination, "Independent thread and reply cursors in a static world."},
		{"Pull request sync", "TestConsumerPullRequestSync", pagination, "Seeded 100/101 page boundary and selected nested review fields only."},
		{"Local downloads using request origin", "TestLocalDownloads/request-origin", "https://docs.github.com/en/rest/repos/contents#download-a-repository-archive-zip", "Local redirect routing is a twin guarantee, not a claim about GitHub's redirect host."},
		{"Local downloads using configured origin", "TestLocalDownloads/api-url", "https://docs.github.com/en/rest/repos/contents#download-a-repository-archive-zip", "Local redirect routing is a twin guarantee, not a claim about GitHub's redirect host."},
	}
}

type event struct {
	Action string `json:"Action"`
	Test   string `json:"Test"`
	Output string `json:"Output"`
}

// createReviewComment is the source of the review comment examples.
const createReviewComment = "https://docs.github.com/en/rest/pulls/comments#create-a-review-comment-for-a-pull-request"

const (
	pass = "pass"
	fail = "fail"
)

type result struct {
	status string
}

// evaluate requires a terminal pass for the exact registered name and rejects
// skipped or failed descendants even if a malformed stream reports a pass.
func evaluate(cases []contract, events []event) []result {
	results := make([]result, len(cases))
	for i, c := range cases {
		status := "missing"
		for _, e := range events {
			// A skipped parent prevents its registered children from running.
			if e.Action == "skip" && e.Test != "" && strings.HasPrefix(c.test, e.Test+"/") && status != fail {
				status = "skipped"
			}
			if e.Test != c.test && !strings.HasPrefix(e.Test, c.test+"/") {
				continue
			}
			switch e.Action {
			case fail:
				status = fail
			case "skip":
				if status != fail {
					status = "skipped"
				}
			case pass:
				if e.Test == c.test && status == "missing" {
					status = pass
				}
			}
		}
		results[i] = result{status: status}
	}
	return results
}

func parse(r io.Reader) ([]event, error) {
	dec := json.NewDecoder(r)
	var events []event
	for {
		var e event
		if err := dec.Decode(&e); err != nil {
			if errors.Is(err, io.EOF) {
				return events, nil
			}
			return events, fmt.Errorf("decode go test JSON: %w", err)
		}
		events = append(events, e)
	}
}

func selection(cases []contract) string {
	parents := map[string]bool{}
	for _, c := range cases {
		parent, _, _ := strings.Cut(c.test, "/")
		parents[regexp.QuoteMeta(parent)] = true
	}
	names := make([]string, 0, len(parents))
	for name := range parents {
		names = append(names, name)
	}
	sort.Strings(names)
	return "^(" + strings.Join(names, "|") + ")$"
}

func report(w io.Writer, cases []contract, events []event, runErr, parseErr error, stderr string) bool {
	results := evaluate(cases, events)
	ok := len(cases) > 0 && runErr == nil && parseErr == nil
	counts := map[string]int{}
	lines := []string{"Offline contract examples (registered examples only; NOT API coverage)\n"}
	for i, c := range cases {
		status := results[i].status
		counts[status]++
		if status != pass {
			ok = false
		}
		lines = append(lines, fmt.Sprintf("[%s] %s — internal/server/%s\n  Source: %s\n  Limits: %s\n", status, c.name, c.test, c.source, c.limitations))
	}
	lines = append(lines, fmt.Sprintf("Registered examples: %d; pass %d, fail %d, skipped %d, missing %d\n", len(cases), counts[pass], counts[fail], counts["skipped"], counts["missing"]))
	if !ok {
		lines = append(lines, fmt.Sprintf("Diagnostics: go test error: %v; JSON error: %v\n", runErr, parseErr))
		for _, e := range events {
			lines = append(lines, e.Output)
		}
		lines = append(lines, stderr)
	}
	_, err := io.WriteString(w, strings.Join(lines, ""))
	return ok && err == nil
}

func main() {
	cases := registry()
	cmd := exec.Command("go", "test", "-json", "-count=1", "-run", selection(cases), "./internal/server") //nolint:gosec,noctx // Fixed local command; the runner inherits the caller's lifetime.
	cmd.Env = append(os.Environ(), "GOPROXY=off", "GOSUMDB=off")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := cmd.Run()
	events, parseErr := parse(bytes.NewReader(stdout.Bytes()))
	diagnostics := stderr.String()
	if parseErr != nil {
		diagnostics += "\nRaw go test output:\n" + stdout.String()
	}
	if !report(os.Stdout, cases, events, runErr, parseErr, diagnostics) {
		os.Exit(1)
	}
}
