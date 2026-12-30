package prproj

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// What an App's token is shown of other repositories than the one it asks about (card 349,
// docs/server.md#apps). RepoVisible keeps the repositories it reaches; of a private one of
// those, an issue also takes issues:read, and a pull request pull_requests:read. What asks
// for one repository by name is refused before it is read, by the API (rest's
// installationGate, graphql's); a list across repositories, a link or a search has nobody
// to refuse it, so the reads themselves leave out what the token may not have. It is then
// in no list, count or title, as for somebody who can't see the repository.

// The App permissions that show an issue and a pull request.
const (
	permContents = "contents"
	permIssues   = "issues"
	permPulls    = "pull_requests"
)

const (
	shownPublic = `(r.visibility = 'public')`
	shownIssues = `(r.visibility = 'public' OR i.pull_id IS NULL)`
	shownPulls  = `(r.visibility = 'public' OR i.pull_id IS NOT NULL)`
)

// issuesShown is the condition, on an issue i of a repository r, that its viewer may read
// it by their token's permissions: an issue, or a pull request's.
func issuesShown(ctx context.Context, v Viewer) string {
	return shownBy(ctx, v, permPulls)
}

// issueFacetsShown is issuesShown where a pull request is read as an issue, by the
// permission for either: over REST (issues/get), and in its comments.
func issueFacetsShown(ctx context.Context, v Viewer) string {
	return shownBy(ctx, v, permPulls, permIssues)
}

// shownBy is the condition, with the permissions that show a pull request.
func shownBy(ctx context.Context, v Viewer, forPulls ...string) string {
	g := orgproj.GrantOf(ctx, v)
	if g == nil {
		return `1`
	}
	issues, pulls := g.Permissions[permIssues] != "", false
	for _, p := range forPulls {
		pulls = pulls || g.Permissions[p] != ""
	}
	switch {
	case issues && pulls:
		return `1`
	case issues:
		return shownIssues
	case pulls:
		return shownPulls
	}
	return shownPublic
}
