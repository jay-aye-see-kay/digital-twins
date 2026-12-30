package server

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The mutations that change an issue's labels or assignees alone, whose events are one
// batch as updateIssue's are.
func facetUpdateWays() []updateWay {
	labels, assignees := mutated("addLabelsToLabelable", "labelableId"), mutated("addAssigneesToAssignable", "assignableId")
	labels.name, assignees.name = "labels", "assignees"
	return []updateWay{labels, assignees}
}

// facetUpdates are those mutations of several events, and of the same thing twice. #13
// has the label bug and bob.
var facetUpdates = []updateRung{ //nolint:gochecknoglobals // a constant table
	{"several added", nil, world.Bob, 13, []updateAsk{
		{`labelIds: [<label docs>, <label bug>, <label feature>]`, `ok
+0 issue_labeled {"label":"docs"}
+0 issue_labeled {"label":"feature"}`},
		{`assigneeIds: [<user mia>, <user bob>, <user alice>]`, `ok
+0 issue_assigned {"user":"alice"}
+0 issue_assigned {"user":"mia"}`},
	}},
	{"one named twice", nil, world.Bob, 13, []updateAsk{
		{`labelIds: [<label docs>, <label docs>]`, `ok
+0 issue_labeled {"label":"docs"}`},
		{`assigneeIds: [<user mia>, <user mia>]`, `ok
+0 issue_assigned {"user":"mia"}`},
	}},
	{"one taken off twice", nil, world.Bob, 13, []updateAsk{
		{`removeLabelsFromLabelable! labelIds: [<label bug>, <label bug>]`, `ok
+0 issue_unlabeled {"label":"bug"}`},
		{`removeAssigneesFromAssignable! assigneeIds: [<user bob>, <user bob>]`, `ok
+0 issue_unassigned {"user":"bob"}`},
	}},
	{"several taken off", []eventlog.Draft{
		eventlog.By("bob", prdomain.IssueLabeled{Repo: "acme/api", Number: 13, Label: "docs"}),
		eventlog.By("bob", prdomain.IssueAssigned{Repo: "acme/api", Number: 13, User: "alice"}),
	}, world.Bob, 13, []updateAsk{
		{`removeLabelsFromLabelable! labelIds: [<label docs>, <label bug>]`, `ok
+0 issue_unlabeled {"label":"docs"}
+0 issue_unlabeled {"label":"bug"}`},
		{`removeAssigneesFromAssignable! assigneeIds: [<user bob>, <user alice>]`, `ok
+0 issue_unassigned {"user":"alice"}
+0 issue_unassigned {"user":"bob"}`},
	}},
	{"all replaced", nil, world.Bob, 13, []updateAsk{
		notSent,
		{`replaceActorsForAssignable! actorIds: [<user mia>]`, `ok
+0 issue_unassigned {"user":"bob"}
+0 issue_unassigned {"user":"alice"}
+0 issue_assigned {"user":"mia"}`},
	}},
	{"all cleared", nil, world.Bob, 13, []updateAsk{
		{`clearLabelsFromLabelable! `, `ok
+0 issue_unlabeled {"label":"bug"}
+0 issue_unlabeled {"label":"docs"}`},
		notSent,
	}},
}

// TestFacetUpdates makes each of facetUpdates.
func TestFacetUpdates(t *testing.T) {
	t.Parallel()
	climb(t, nil, facetUpdateWays(), facetUpdates)
}
