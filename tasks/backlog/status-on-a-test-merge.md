# A status on a test merge is the twin's own 500

`POST /repos/{owner}/{repo}/statuses/{sha}` with the `merge_commit_sha` of an open pull request, or of one closed unmerged, answers 500 "twin error: … unknown reference: commit …": the handler finds the commit, as reads find test merges, and the check of `status_posted` doesn't. It was so before [429](../done/429-engine-leftovers.md), whose random requests found it.

A CI system that builds `refs/pull/N/merge` and reports on that commit does this. GitHub takes any commit it has, so probably takes this one (believed). See whether a check run on one has the same, and have the check ask what the reads do.
