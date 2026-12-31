package agreement

import "testing"

// shard names one test package of the suite, shards/<name>. Each entity says
// which it runs in (entity.shard).
//
// The suite runs as several test packages, one per shard (card 059): go test
// runs each package as a process of its own, side by side, and one process
// can't use more than a few cores (maxProcs). Each shard's package, in
// shards/<name>, runs TestBaseWorldAgrees, TestAgreementUnderChange,
// and TestRESTVersionsAgree on its entities
// alone. This package's own tests are the checks that need every entity
// (coverage, the memo) and the tests that compare none.
//
// An entity is the unit: it is compared whole in one shard, so a declared
// difference that never applies over its whole matrix is still stale. The
// shards are dealt by measured cost, so that they finish together: each
// shard's serial seconds in a full run (verify) and under -short (check),
// measured with -cpu 1 -parallel 1, are in the comments (card 422). The
// biggest entity, a repository's pull requests, was a shard alone (a commit's
// pull requests and statuses have joined it since), and the others are dealt
// to about its cost. Entities that send the same
// requests share a shard, so the memo (memo.go), which is per process,
// still answers the second: a pull request, its labels and its assignees
// all read GET /pulls/{n}; the reviews, each by ID and each one's comments
// all list GET /pulls/{n}/reviews and ask GraphQL the same reviews; and so
// on. Dealt this way, the shards' processes together send only 25 requests
// more than one process did (card 059).
//
// A new entity goes in the shard of the entities it shares requests with,
// or the cheapest; a new domain's entities may need a shard of their own: a
// constant here, a line in shards, and a package in shards/ (a copy of
// another's, naming it). TestEveryEntityIsInOneShard fails on an entity that
// names no shard or an unknown one, and on a shard without its package.
type shard string

// The shards, with their measured serial seconds and the requests or subjects
// that keep their entities together.
const (
	// shardOrg: 16.1 s full, 4.7 s -short. Users, organisations, repositories and
	// who belongs to them.
	shardOrg shard = "org"
	// shardTeams: 4.2 s full, 1.4 s -short. Teams, their invitations (card 085),
	// and issue types (card 090).
	shardTeams shard = "teams"
	// shardSocial: 10.3 s full, 4.3 s -short. Follows, keys and social accounts, and
	// the searches of repositories and users (card 273).
	shardSocial shard = "social"
	// shardPulls: 19.6 s full, 8.7 s -short. The biggest entity, a repository's
	// pull requests, with a commit's pull requests (card 130) and statuses (card
	// 139).
	shardPulls shard = "pulls"
	// shardChecks: 45.6 s full, 13.8 s -short. Check runs, suites and rollups, the
	// required statuses, and rulesets (card 231): the entities that need a
	// fixture, which no other shard's worlds have (check_run_fixture.go,
	// tellRulesets).
	shardChecks shard = "checks"
	// shardPull: 13.7 s full, 4.0 s -short. They read GET /pulls/{n}.
	shardPull shard = "pull"
	// shardReviews: 15.8 s full, 3.9 s -short. They read GET
	// /pulls/{n}/reviews.
	shardReviews shard = "reviews"
	// shardReviewComments: 16.4 s full, 5.3 s -short. They read GET
	// /pulls/{n}/comments.
	shardReviewComments shard = "reviewcomments"
	// shardComments: 34.4 s full, 8.9 s -short. They read GET
	// /issues/{n}/comments and /repos/{o}/{r}/labels; and the git domain's: refs (card 107), objects (108), commits (109), branches (110,
	// 144) and file contents (111).
	shardComments shard = "comments"
	// shardIssues: 38.0 s full, 17.0 s -short. A repository's issues, a pull
	// request as an issue and its files; and the plain issues' own (cards 092 to 097, 100).
	shardIssues shard = "issues"
	// shardPullParts: 35.6 s full, 11.7 s -short. The rest of a pull request's lists.
	shardPullParts shard = "pullparts"
	// shardStars: 8.2 s full, 2.5 s -short. Stars and watching.
	shardStars shard = "stars"
)

// shards are every shard.
var shards = []shard{
	shardOrg, shardTeams, shardSocial, shardPulls, shardChecks, shardPull, shardReviews, shardReviewComments,
	shardComments, shardIssues, shardPullParts, shardStars,
}

// shardEntities are the entities of the shard this test binary runs (Main),
// in allEntities' order.
func shardEntities(t *testing.T) []entity {
	t.Helper()
	if running == "" {
		t.Fatal("this test package runs no shard: only a shard's package compares entities (shards.go)")
	}
	var out []entity
	for _, e := range allEntities() {
		if e.shard == running {
			out = append(out, e)
		}
	}
	return out
}
