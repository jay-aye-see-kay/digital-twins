// Package prdomain is what the pull request domain's writes say, and its pure rules: what can be
// said of values alone, given facts (docs/projection.md#where-things-are). internal/projection/prproj
// finds the facts in the rows, and refuses and makes the writes.
//
// They record causes: a comment posted, a review submitted, commits pushed. Derived fields
// (updatedAt, counts, reviewDecision, mergeable, outdated threads, changed files) are prproj's.
//
// Plain issues live here too (docs/domain-issues.md): an issue is a number of a repository, a plain
// issue or a pull request's issue facet, and the two share the repository's number counter and the
// facet's writes (issue_labeled, issue_locked, comments, reactions).
//
// # Identifiers
//
// Writes refer to repositories by "owner/name", pull requests by their number and branches by name,
// as fixtures are written by people. Comments, reviews, threads and reactions have no natural key, so
// they are referred to by database ID: the sequence of the write that created them, or ids.Child of
// it for the second and later comments of one review. A thread's ID is its first comment's.
//
// Rules that the docs mark as believed are labelled "believed:" here.
package prdomain
