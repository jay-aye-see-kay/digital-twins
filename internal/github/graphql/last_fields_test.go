package graphql

import (
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Card 085: the rest of Team, TeamMemberEdge and Topic, a status's
// emojiHTML, and the settings payloads' message. Believed, all of it: no
// capture selects these fields.

func TestTeamPagesAndAvatar(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	id := int(num(lookup(f.ask(world.Owner, `{ organization(login: "acme") { team(slug: "engineering") { databaseId } } }`).Data, "organization", "team", "databaseId")))
	const q = `{ organization(login: "acme") { team(slug: "engineering") { avatarUrl small: avatarUrl(size: 40) newTeamUrl newTeamResourcePath
		members(first: 1) { edges { memberAccessUrl memberAccessResourcePath node { login } } } } } }`
	f.ask(world.Dana, q).want(t, fmt.Sprintf(`{"organization":{"team":{
		"avatarUrl":"https://avatars.githubusercontent.com/t/%[1]d?s=400&v=4","small":"https://avatars.githubusercontent.com/t/%[1]d?s=40&v=4",
		"newTeamUrl":"https://github.com/orgs/acme/new-team","newTeamResourcePath":"/orgs/acme/new-team",
		"members":{"edges":[{"memberAccessUrl":"https://github.com/orgs/acme/people/owen","memberAccessResourcePath":"/orgs/acme/people/owen","node":{"login":"owen"}}]}}}}`, id))
}

// TestTeamMemberStatuses: the statuses of the team's members, its child
// team's included, as Organization.memberStatuses holds them; a member
// outside the team isn't listed, and a viewer who can't see the team gets
// no team.
func TestTeamMemberStatuses(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	acme := str(lookup(f.ask(world.Owner, `{ organization(login: "acme") { id } }`).Data, "organization", "id"))
	set := func(login, input string) {
		if r := f.ask(login, `mutation { changeUserStatus(input: {`+input+`}) { clientMutationId } }`); len(r.Errors) != 0 {
			t.Fatalf("%s's status: %s", login, r.Raw)
		}
	}
	set(world.Bob, `message: "In engineering"`)
	set(world.Mia, fmt.Sprintf(`message: "In platform", organizationId: %q`, acme))
	set(world.Dana, `message: "In no team"`)
	const q = `{ organization(login: "acme") { team(slug: "engineering") { memberStatuses(first: 10) { totalCount nodes { message user { login } } } } } }`
	f.ask(world.Alice, q).want(t, `{"organization":{"team":{"memberStatuses":{"totalCount":2,"nodes":[`+
		`{"message":"In platform","user":{"login":"mia"}},{"message":"In engineering","user":{"login":"bob"}}]}}}}`)
	const asc = `{ organization(login: "acme") { team(slug: "engineering") { memberStatuses(first: 10, orderBy: {field: UPDATED_AT, direction: ASC}) { nodes { message } } } } }`
	f.ask(world.Owner, asc).want(t, `{"organization":{"team":{"memberStatuses":{"nodes":[{"message":"In engineering"},{"message":"In platform"}]}}}}`)
	const platform = `{ organization(login: "acme") { team(slug: "platform") { memberStatuses(first: 10) { nodes { message } } } } }`
	f.ask(world.Dana, platform).want(t, `{"organization":{"team":{"memberStatuses":{"nodes":[{"message":"In platform"}]}}}}`)
	f.ask(world.Erin, q).want(t, `{"organization":{"team":null}}`)
}

// TestTopicFields: a topic's repositories are those given it that the
// viewer can see; its related topics and stars are none.
func TestTopicFields(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("owen", orgdomain.RepoTopicsReplaced{Repo: "acme/api", Names: []string{"shared"}}),
		eventlog.By("owen", orgdomain.RepoTopicsReplaced{Repo: "acme/ops", Names: []string{"shared"}}))
	const q = `{ topic(name: "shared") { stargazerCount viewerHasStarred relatedTopics { name } more: relatedTopics(first: 10) { name }
		stargazers(first: 5) { totalCount nodes { login } }
		repositories(first: 10) { totalCount nodes { nameWithOwner } } } }`
	want := func(repos string, n int) string {
		return fmt.Sprintf(`{"topic":{"stargazerCount":0,"viewerHasStarred":false,"relatedTopics":[],"more":[],
			"stargazers":{"totalCount":0,"nodes":[]},"repositories":{"totalCount":%d,"nodes":[%s]}}}`, n, repos)
	}
	f.ask(world.Alice, q).want(t, want(`{"nameWithOwner":"acme/api"},{"nameWithOwner":"acme/ops"}`, 2))
	f.ask(world.Erin, q).want(t, want(`{"nameWithOwner":"acme/api"}`, 1))
	// The dotfiles topic is frank's public repository's (the base world).
	f.ask(world.Erin, `{ topic(name: "dotfiles") { repositories(first: 5, privacy: PUBLIC) { nodes { nameWithOwner } } } }`).
		want(t, `{"topic":{"repositories":{"nodes":[{"nameWithOwner":"frank/dotfiles"}]}}}`)
	for _, args := range []string{`isLocked: true`, `sponsorableOnly: true`, `affiliations: [OWNER]`, `ownerAffiliations: [OWNER]`} {
		r := f.ask(world.Alice, `{ topic(name: "shared") { repositories(first: 5, `+args+`) { totalCount } } }`)
		if len(r.Errors) != 1 || r.Errors[0]["type"] != typeNotImplemented {
			t.Errorf("%s: %s", args, r.Raw)
		}
	}
}

// TestTopicStarsAreNone guards topicModel's constants: nobody can star a
// topic (addStar on one is not implemented), so its count is 0. When a
// topic's star is modelled this fails, and the constants must read it.
func TestTopicStarsAreNone(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	id := str(lookup(f.ask(world.Erin, `{ topic(name: "dotfiles") { id } }`).Data, "topic", "id"))
	r := f.ask(world.Erin, fmt.Sprintf(`mutation { addStar(input: {starrableId: %q}) { clientMutationId } }`, id))
	if len(r.Errors) != 1 || r.Errors[0]["type"] != typeNotImplemented {
		t.Fatalf("a topic can be starred now, so Topic.stargazerCount, stargazers and viewerHasStarred must read the stars: %s", r.Raw)
	}
}

// TestStatusEmojiHTML: null without an emoji; with one, its Unicode emoji
// in a div (captured: org-writes-graphql 036); a custom one, not modelled.
func TestStatusEmojiHTML(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const q = `{ viewer { status { emojiHTML } } }`
	f.ask(world.Bob, `mutation { changeUserStatus(input: {message: "Plain"}) { clientMutationId } }`)
	f.ask(world.Bob, q).want(t, `{"viewer":{"status":{"emojiHTML":null}}}`)
	f.ask(world.Bob, `mutation { changeUserStatus(input: {emoji: ":books:", message: "Reading"}) { clientMutationId } }`)
	f.ask(world.Bob, q).want(t, `{"viewer":{"status":{"emojiHTML":"<div>📚</div>"}}}`)
	f.ask(world.Bob, `mutation { changeUserStatus(input: {emoji: ":octocat:", message: "Reading"}) { clientMutationId } }`)
	if r := f.ask(world.Bob, q); len(r.Errors) != 1 || r.Errors[0]["type"] != typeNotImplemented {
		t.Errorf("a custom emoji's HTML: %s", r.Raw)
	}
}

func TestSettingPayloadMessages(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	acme := str(lookup(f.ask(world.Owner, `{ organization(login: "acme") { id } }`).Data, "organization", "id"))
	ops := str(lookup(f.ask(world.Owner, `{ repository(owner: "acme", name: "ops") { id } }`).Data, "repository", "id"))
	f.ask(world.Owner, fmt.Sprintf(`mutation { a: updateRepositoryWebCommitSignoffSetting(input: {repositoryId: %q, webCommitSignoffRequired: true}) { message }
		b: updateOrganizationWebCommitSignoffSetting(input: {organizationId: %q, webCommitSignoffRequired: true}) { message }
		c: updateOrganizationAllowPrivateRepositoryForkingSetting(input: {organizationId: %q, forkingEnabled: true}) { message } }`, ops, acme, acme)).
		want(t, `{"a":{"message":"Web commit signoff setting was successfully updated."},"b":{"message":"Web commit signoff setting was successfully updated."},`+
			`"c":{"message":"Allow private repository forking setting was successfully updated."}}`)
}
