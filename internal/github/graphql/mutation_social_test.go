package graphql

import (
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestStarMutations (card 079): bob stars and unstars acme/ops, each one
// event with the repository as the payload; again is the payload with
// nothing appended.
func TestStarMutations(t *testing.T) {
	f := newBase(t)
	ops := str(obj(obj(f.ask(world.Bob, `{ repository(owner: "acme", name: "ops") { id } }`).Data)["repository"])["id"])
	star := func(field string) string {
		return fmt.Sprintf(`mutation { %s(input: {starrableId: %q, clientMutationId: "m"}) { clientMutationId starrable { ... on Repository { nameWithOwner viewerHasStarred stargazerCount } } } }`, field, ops)
	}
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.ask(world.Bob, star("addStar")) },
		twintest.Want{Actor: world.Bob, Payload: orgdomain.RepoStarred{Repo: "acme/ops"}})
	r.want(t, `{"addStar":{"clientMutationId":"m","starrable":{"nameWithOwner":"acme/ops","viewerHasStarred":true,"stargazerCount":2}}}`)
	twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(world.Bob, star("addStar")) })
	r.want(t, `{"addStar":{"clientMutationId":"m","starrable":{"nameWithOwner":"acme/ops","viewerHasStarred":true,"stargazerCount":2}}}`)
	twintest.WantAppended(t, f.tw, func() { r = f.ask(world.Bob, star("removeStar")) },
		twintest.Want{Actor: world.Bob, Payload: orgdomain.RepoUnstarred{Repo: "acme/ops"}})
	r.want(t, `{"removeStar":{"clientMutationId":"m","starrable":{"nameWithOwner":"acme/ops","viewerHasStarred":false,"stargazerCount":1}}}`)
	twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(world.Bob, star("removeStar")) })
	r.want(t, `{"removeStar":{"clientMutationId":"m","starrable":{"nameWithOwner":"acme/ops","viewerHasStarred":false,"stargazerCount":1}}}`)
}

// TestUpdateSubscription (card 079): erin watches acme/api, ignores it and
// stops; the same state again appends nothing.
func TestUpdateSubscription(t *testing.T) {
	f := newBase(t)
	api := str(obj(obj(f.ask(world.Erin, `{ repository(owner: "acme", name: "api") { id } }`).Data)["repository"])["id"])
	set := func(state string) string {
		return fmt.Sprintf(`mutation { updateSubscription(input: {subscribableId: %q, state: %s}) { subscribable { ... on Repository { viewerSubscription } } } }`, api, state)
	}
	var r reply
	erin := f.notifier(world.Erin)
	for _, c := range []struct {
		state string
		want  orgdomain.Subscription
	}{{"SUBSCRIBED", orgdomain.Subscribed}, {"IGNORED", orgdomain.Ignored}, {"UNSUBSCRIBED", orgdomain.Unsubscribed}} {
		twintest.WantAppended(t, f.tw, func() { r = f.ask(erin, set(c.state)) },
			twintest.Want{Actor: world.Erin, Payload: orgdomain.RepoSubscriptionSet{Repo: "acme/api", State: c.want}})
		r.want(t, `{"updateSubscription":{"subscribable":{"viewerSubscription":"`+c.state+`"}}}`)
		twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(erin, set(c.state)) })
		r.want(t, `{"updateSubscription":{"subscribable":{"viewerSubscription":"`+c.state+`"}}}`)
	}
}

// TestFollowMutations (card 079): erin follows and unfollows frank and
// acme; following twice appends nothing.
func TestFollowMutations(t *testing.T) {
	f := newBase(t)
	frank := str(obj(obj(f.ask(world.Erin, `{ user(login: "frank") { id } }`).Data)["user"])["id"])
	acme := str(obj(obj(f.ask(world.Erin, `{ organization(login: "acme") { id } }`).Data)["organization"])["id"])
	var r reply
	user := func(field string) string {
		return fmt.Sprintf(`mutation { %s(input: {userId: %q}) { user { login viewerIsFollowing } } }`, field, frank)
	}
	twintest.WantAppended(t, f.tw, func() { r = f.ask(world.Erin, user("followUser")) },
		twintest.Want{Actor: world.Erin, Payload: orgdomain.UserFollowed{Login: world.Erin, Target: world.Frank}})
	r.want(t, `{"followUser":{"user":{"login":"frank","viewerIsFollowing":true}}}`)
	twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(world.Erin, user("followUser")) })
	twintest.WantAppended(t, f.tw, func() { r = f.ask(world.Erin, user("unfollowUser")) },
		twintest.Want{Actor: world.Erin, Payload: orgdomain.UserUnfollowed{Login: world.Erin, Target: world.Frank}})
	r.want(t, `{"unfollowUser":{"user":{"login":"frank","viewerIsFollowing":false}}}`)
	twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(world.Erin, user("unfollowUser")) })

	org := func(field string) string {
		return fmt.Sprintf(`mutation { %s(input: {organizationId: %q}) { organization { login viewerIsFollowing } } }`, field, acme)
	}
	twintest.WantAppended(t, f.tw, func() { r = f.ask(world.Erin, org("followOrganization")) },
		twintest.Want{Actor: world.Erin, Payload: orgdomain.UserFollowed{Login: world.Erin, Target: world.Org}})
	r.want(t, `{"followOrganization":{"organization":{"login":"acme","viewerIsFollowing":true}}}`)
	twintest.WantAppended(t, f.tw, func() { r = f.ask(world.Erin, org("unfollowOrganization")) },
		twintest.Want{Actor: world.Erin, Payload: orgdomain.UserUnfollowed{Login: world.Erin, Target: world.Org}})
	r.want(t, `{"unfollowOrganization":{"organization":{"login":"acme","viewerIsFollowing":false}}}`)
}

// TestSocialMutationRefusals (card 079): each refusal appends nothing.
func TestSocialMutationRefusals(t *testing.T) {
	f := newBase(t)
	f.append(eventlog.By("frank", orgdomain.UserBlocked{Blocker: "frank", User: "erin"}))
	id := func(q, root string) string { return str(obj(obj(f.ask(world.Owner, q).Data)[root])["id"]) }
	billing := id(`{ repository(owner: "acme", name: "billing") { id } }`, "repository")
	dotfiles := id(`{ repository(owner: "frank", name: "dotfiles") { id } }`, "repository")
	erin := id(`{ user(login: "erin") { id } }`, "user")
	notifier := f.notifier(world.Erin)
	frank := id(`{ user(login: "frank") { id } }`, "user")
	topic, team := ids.Node(ids.Topic, 1), ids.TeamNode(1, 2)
	nf := func(id string) string { return "Could not resolve to a node with the global id of '" + id + "'." }
	star := func(id string) string {
		return fmt.Sprintf(`addStar(input: {starrableId: %q}) { clientMutationId }`, id)
	}
	watch := func(id string) string {
		return fmt.Sprintf(`updateSubscription(input: {subscribableId: %q, state: SUBSCRIBED}) { clientMutationId }`, id)
	}
	follow := func(id string) string { return fmt.Sprintf(`followUser(input: {userId: %q}) { clientMutationId }`, id) }
	cases := []struct {
		name, login, field, mutation, typ, message string
	}{
		{"star unseen", world.Erin, "addStar", star(billing), typeNotFound, nf(billing)},
		{"star a user", world.Erin, "addStar", star(frank), typeNotFound, nf(frank)},
		{"star a topic", world.Erin, "addStar", star(topic), typeNotImplemented, "not implemented: starring a Topic"},
		{"star a blocker's", world.Erin, "addStar", star(dotfiles), typeForbidden, msgBlockedSocial},
		{"star as the bot", world.AppBot, "addStar", star(dotfiles), typeForbidden, "Resource not accessible by integration"},
		{"watch unseen", notifier, "updateSubscription", watch(billing), typeNotFound, nf(billing)},
		{"watch a blocker's", notifier, "updateSubscription", watch(dotfiles), typeForbidden, msgBlockedSocial},
		{"watch a team", notifier, "updateSubscription", watch(team), typeNotImplemented, "not implemented: a Team's subscription"},
		{"follow yourself", world.Erin, "followUser", follow(erin), typeUnprocessable, orgdomain.FollowSelfMessage},
		{"follow a blocker", world.Erin, "followUser", follow(frank), typeForbidden, msgBlockedSocial},
		{"follow a repository", world.Erin, "followUser", follow(billing), typeNotFound, nf(billing)},
		{"follow a user as an organisation", world.Erin, "followOrganization",
			fmt.Sprintf(`followOrganization(input: {organizationId: %q}) { clientMutationId }`, frank), typeNotFound, nf(frank)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var r reply
			twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(c.login, "mutation { "+c.mutation+" }") })
			r.wantError(t, c.typ, `["`+c.field+`"]`, c.message)
		})
	}
}
