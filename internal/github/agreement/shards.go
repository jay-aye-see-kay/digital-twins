package agreement

import (
	"slices"
	"testing"
)

// The suite runs as several test packages, one per shard (card 059): go test
// runs each package as a process of its own, side by side, and one process
// can't use more than a few cores (maxProcs). Each shard's package, in
// shards/<name>, runs TestBaseWorldAgrees, TestAgreementUnderChange,
// TestAgreementAtTheSameClockTime and TestRESTVersionsAgree on its entities
// alone. This package's own tests are the checks that need every entity
// (coverage, the memo, read traces) and the tests that compare none.
//
// An entity is the unit: it is compared whole in one shard, so a declared
// difference that never applies over its whole matrix is still stale. The
// shards are dealt by measured cost, so that they finish together: each
// shard's serial seconds in a full run (verify) and under -short (check),
// measured with -cpu 1 -parallel 1, are in the comments (card 060's: read
// traces made the full run about 38% dearer, verifying and cross-checking,
// and left -short about where it was; the shards stayed about as even as
// card 059 dealt them, so they weren't dealt again). The
// biggest entity, a repository's pull requests, is a shard alone, and
// the others are dealt to about its cost. Entities that send the same
// requests share a shard, so the memo (memo.go), which is per process,
// still answers the second: a pull request, its labels and its assignees
// all read GET /pulls/{n}; the reviews, each by ID and each one's comments
// all list GET /pulls/{n}/reviews and ask GraphQL the same reviews; and so
// on. Dealt this way, the shards' processes together send only 25 requests
// more than one process did (card 059). TestEveryEntityIsInOneShard fails on an entity in no shard or in two.
//
// A new entity goes in the shard of the entities it shares requests with,
// or the cheapest; a new domain's entities may need a shard of their own.
var shards = []shard{
	{name: "org", entities: []string{ // 7.1 s full, 3.2 s -short (card 060; 059: 5.1, 2.9)
		"collaborator permission", // 2.2 full
		"organization repositories", "user", "user repositories", "repository forks", "collaborators",
		"repository", "repository topics", "membership role", "member check", "members", "viewer repositories",
		"organization private repositories", "viewer's membership", "organization", "organization settings",
		"pending members", "outside collaborators", "public members", "viewer's organisations",
		"viewer's memberships", "installation repositories", "viewer",
	}},
	{name: "teams", entities: []string{ // card 070, not yet measured
		"teams", "team", "team members", "team repositories", "child teams", "viewer's teams", "repository teams",
		"team invitations",                                   // card 085
		"organization issue types", "repository issue types", // card 090
	}},
	{name: "social", entities: []string{ // card 068: follows, keys and social accounts
		"user followers", "user following", "viewer's followers", "viewer's following", "follow check",
		"viewer follows user", "user follows viewer", "viewer follows organization",
		"user public keys", "user social accounts", "viewer's social accounts",
	}},
	{name: "pulls", entities: []string{ // 5.5, 3.8
		"repository pull requests",
		"commit pull requests",                      // card 130
		"commit statuses", "commit combined status", // card 139
	}},
	{name: "checks", entities: []string{
		"check runs for ref", "check runs for suite", "check run", "check run annotations",
		"check suites for ref", "check suite",
		"commit check rollup", "pull request check rollup", "status combined contexts", "required commit statuses",
	}},
	{name: "pull", entities: []string{ // 6.5, 3.0: GET /pulls/{n}
		"pull request", "pull request labels", "pull request assignees",
	}},
	{name: "reviews", entities: []string{ // 6.6, 2.8: GET /pulls/{n}/reviews
		"pull request reviews", "pull request reviews by ID", "comments of each review",
	}},
	{name: "reviewcomments", entities: []string{ // 6.7, 3.3: GET /pulls/{n}/comments
		"pull request review comments", "review comments by ID", "review comment reactions",
	}},
	{name: "comments", entities: []string{ // 7.0, 3.0: GET /issues/{n}/comments, /repos/{o}/{r}/labels
		"pull request comments", "issue comments by ID", "issue comment reactions", "repository issue comments",
		"repository labels", "repository label by name",
		"repository refs", "ref", // card 107
		"git blob", "git tree", "git commit", "git tag", // card 108
		"repository commits", "commit", "commit comparison", // card 109
		"repository branches", "branch", "branch protection", // cards 110, 144
		"file contents", // card 111
	}},
	{name: "issues", entities: []string{ // 6.2, 3.3
		"repository issues", "pull request as an issue", "pull request files",
		"issue", "issue labels", // card 092
		"issue comments",                                                   // card 094
		"repository plain issues",                                          // card 093
		"repository milestones", "milestone", "labels of an issue, listed", // card 095
		"assignable users", "issue assignees", "issue reactions", // card 096
		"issue sub-issues", "issue blocked by", "issue blocking", // card 097
		"issue timeline", // card 100
	}},
	{name: "pullparts", entities: []string{ // 7.1, 3.3
		"repository review comments", "pull request commits", "pull request review requests", "pull request reactions",
		"pull request timeline", // card 128
	}},
	{name: "stars", entities: []string{ // 10.5, 3.1 (card 069, on a shared machine): stars and watching
		"stargazers", "stargazer count", "user's starred repositories", "viewer's starred repositories", "viewer's star",
		"watchers", "viewer's subscription", "user's watched repositories", "viewer's watched repositories",
	}},
}

// shard is one test package of the suite and the entities it compares.
type shard struct {
	name     string
	entities []string
}

// shardNamed is the shard of that name, or nil.
func shardNamed(name string) *shard {
	for i := range shards {
		if shards[i].name == name {
			return &shards[i]
		}
	}
	return nil
}

// shardEntities are the entities of the shard this test binary runs (Main),
// in allEntities' order.
func shardEntities(t *testing.T) []entity {
	t.Helper()
	sh := shardNamed(running)
	if sh == nil {
		t.Fatalf("this test package runs no shard (%q): only a shard's package compares entities (shards.go)", running)
	}
	var out []entity
	for _, e := range allEntities() {
		if slices.Contains(sh.entities, e.name) {
			out = append(out, e)
		}
	}
	return out
}
