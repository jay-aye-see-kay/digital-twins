package graphql

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
)

// A pull request's Projects (v2) items, which gh's `pr view` reads in a
// query of its own (PullRequestProjectItems). Projects is not a domain of
// the twin: no event creates a project or puts an issue or a pull request
// in one (TestNoProjectCause names the limit), and every write that would
// (createIssue's projectIds and projectV2Ids, updateIssue's and
// updatePullRequest's projectIds, the Projects mutations and REST
// operations) is not implemented. So every pull request is in no project,
// and its items are the empty connection, whoever asks. The item's own
// fields (ProjectV2Item and what it reaches) stay not implemented: no item
// ever resolves.

// projectScopes are what a classic token needs for a project's fields:
// read:project, which project includes (orgdomain's scope tree). GitHub's
// answer to gh's PullRequestProjectItems query for a token with gist,
// read:org and repo, quoted whole in cli/cli#12904 (gh 2.88.0's debug log,
// 2026-03-11; not one of the twin's recordings, so believed), refused the
// query with no data and one INSUFFICIENT_SCOPES error naming read:project
// for each of ProjectV2Item.id, ProjectV2.id, ProjectV2.title and the
// single select value's optionId and name: none for projectItems itself,
// totalCount or pageInfo. gh ignores that error and shows no projects.
var projectScopes = []orgdomain.Scope{"read:project"} //nolint:gochecknoglobals // a constant list

// projectFieldScopes are the scope gates of that answer (fieldScopes). The
// last two are selected under a fragment narrowing the union
// ProjectV2ItemFieldValue, which scopeErrors doesn't walk (the believed rule
// TestInsufficientScopesSkipsAbstractFragments pins), so for gh's query the
// twin refuses with three errors where GitHub gave five.
func projectFieldScopes() map[string][]orgdomain.Scope {
	return map[string][]orgdomain.Scope{
		"ProjectV2Item.id": projectScopes,
		"ProjectV2.id":     projectScopes,
		"ProjectV2.title":  projectScopes,
		"ProjectV2ItemFieldSingleSelectValue.optionId": projectScopes,
		"ProjectV2ItemFieldSingleSelectValue.name":     projectScopes,
	}
}

// ProjectItems is the empty connection: the pull request is in no project
// (above). Its arguments are checked as every connection's are, and
// includeArchived changes nothing (there is no item to archive). Not
// implemented, before anything is answered:
//   - an App's installation token: which projects permission GitHub asks
//     of an App here, and how it refuses one without it, isn't known;
//   - a classic token without read:project that selects the items (nodes
//     or edges): which of an item's fields GitHub's scope check covers,
//     beyond those in projectFieldScopes, isn't known, so the twin can't
//     say whether GitHub would answer or refuse;
//   - a cursor (after or before) with a page selected: the twin issues none,
//     and GitHub's cursors for project items, and its error for one it
//     didn't issue, aren't known. As for every connection, a cursor with no
//     page selected is ignored.
func (pr pullRequestResolver) ProjectItems(ctx context.Context, obj *model.PullRequest, after, before *string, first *int, _ *bool, last *int) (*model.ProjectV2ItemConnection, error) {
	const coord = "PullRequest.projectItems"
	id, err := pullIDOf(obj.ID)
	if err != nil {
		return nil, err
	}
	if _, err := pr.r.pulls.PullByID(ctx, viewerOf(ctx), id); err != nil {
		return nil, fail(err, fmt.Sprintf(missingPull, obj.Number))
	}
	p, err := prArgs(first, last, after, before, "projectItems").page(ctx)
	if err != nil {
		return nil, err
	}
	c := auth.CredentialFrom(ctx)
	switch {
	case c.Installation != nil:
		return nil, notImplementedArg(coord + " for an App's installation token (the projects permission GitHub asks of an App isn't known)")
	case c.OAuth && !granted(c.Scopes, projectScopes) && selects(ctx, "nodes", "edges"):
		return nil, notImplementedArg(coord + "'s items for a token without read:project (which item fields GitHub's scope check covers isn't known)")
	case p.After != "" || p.Before != "":
		return nil, notImplementedArg(coord + "(after, before) (the twin issues no project item cursor: no pull request is in a project)")
	}
	return &model.ProjectV2ItemConnection{
		Edges: []*model.ProjectV2ItemEdge{}, Nodes: []*model.ProjectV2Item{},
		PageInfo: &model.PageInfo{}, TotalCount: 0,
	}, nil
}
