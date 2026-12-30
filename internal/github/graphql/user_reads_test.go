package graphql

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Card 067's User fields (docs/graphql-organisation.md).

func TestUserProfile(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const fields = `bio company location websiteUrl twitterUsername pronouns isHireable userViewType
		isEmployee isBountyHunter isCampusExpert isDeveloperProgramMember isGitHubStar`
	// Alice filled in every field (the base world); dana none. The same for
	// every viewer.
	for _, v := range []string{"owen", "dana", "erin", world.AppBot} {
		f.ask(v, `{ user(login: "alice") { `+fields+` } }`).want(t, `{"user":{"bio":"Writes the API.","company":"Acme",`+
			`"location":"Wellington","websiteUrl":"https://alice.example","twitterUsername":"alice_author","pronouns":"she/her",`+
			`"isHireable":true,"userViewType":"PUBLIC","isEmployee":false,"isBountyHunter":false,"isCampusExpert":false,`+
			`"isDeveloperProgramMember":false,"isGitHubStar":false}}`)
		f.ask(v, `{ user(login: "dana") { `+fields+` } }`).want(t, `{"user":{"bio":null,"company":null,`+
			`"location":null,"websiteUrl":null,"twitterUsername":null,"pronouns":null,`+
			`"isHireable":false,"userViewType":"PUBLIC","isEmployee":false,"isBountyHunter":false,"isCampusExpert":false,`+
			`"isDeveloperProgramMember":false,"isGitHubStar":false}}`)
	}
	// A website without a scheme isn't guessed at.
	f.append(eventlog.By("dana", orgdomain.UserProfileChanged{Login: "dana", Blog: new("dana.example")}))
	if r := f.ask("owen", `{ user(login: "dana") { websiteUrl } }`); len(r.Errors) != 1 || r.Errors[0]["type"] != "NOT_IMPLEMENTED" {
		t.Errorf("a website without a scheme: %s", r.Raw)
	}
}

func TestUserProfileHTML(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.ask("erin", `{ user(login: "alice") { bioHTML companyHTML } }`).
		want(t, `{"user":{"bioHTML":"<div>Writes the API.</div>","companyHTML":"<div>Acme</div>"}}`)
	f.append(eventlog.By("bob", orgdomain.UserProfileChanged{Login: "bob", Company: new("@acme")}))
	// No text, or one with a mention, isn't rendered: said so, not guessed.
	for _, q := range []string{`{ user(login: "dana") { bioHTML } }`, `{ user(login: "bob") { companyHTML } }`} {
		if r := f.ask("erin", q); len(r.Errors) != 1 || r.Errors[0]["type"] != "NOT_IMPLEMENTED" {
			t.Errorf("%s: %s", q, r.Raw)
		}
	}
}

func TestUserIsViewer(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	f.ask("alice", `{ viewer { isViewer } user(login: "bob") { isViewer } }`).
		want(t, `{"viewer":{"isViewer":true},"user":{"isViewer":false}}`)
	f.ask(world.AppBot, `{ user(login: "bob") { isViewer } }`).want(t, `{"user":{"isViewer":false}}`)
}

func TestUserOrganizationAndRepository(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	// bob's acme membership is concealed: a fellow member and bob see it,
	// a non-member doesn't (as User.organizations).
	const q = `{ user(login: "bob") { organization(login: "ACME") { login viewerIsAMember } } }`
	f.ask("bob", q).want(t, `{"user":{"organization":{"login":"acme","viewerIsAMember":true}}}`)
	f.ask("owen", q).want(t, `{"user":{"organization":{"login":"acme","viewerIsAMember":true}}}`)
	f.ask("erin", q).want(t, `{"user":{"organization":null}}`)
	f.ask("owen", `{ user(login: "erin") { organization(login: "acme") { login } } }`).want(t, `{"user":{"organization":null}}`)
	// The user's own repository, by name, as Query.repository.
	f.ask("erin", `{ user(login: "frank") { repository(name: "dotfiles") { nameWithOwner } } }`).
		want(t, `{"user":{"repository":{"nameWithOwner":"frank/dotfiles"}}}`)
	if r := f.ask("erin", `{ user(login: "frank") { repository(name: "notes") { nameWithOwner } } }`); len(r.Errors) != 1 || r.Errors[0]["type"] != "NOT_FOUND" {
		t.Errorf("a private repository erin can't read: %s", r.Raw)
	}
}

func TestUserOrganizationEmails(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	// No organisation on Free verifies a domain, so there are no verified
	// domain emails and nobody could receive mail under a restriction.
	f.ask("owen", `{ user(login: "alice") { organizationVerifiedDomainEmails(login: "acme")
		canReceiveOrganizationEmailsWhenNotificationsRestricted(login: "acme") } }`).
		want(t, `{"user":{"organizationVerifiedDomainEmails":[],"canReceiveOrganizationEmailsWhenNotificationsRestricted":false}}`)
	if r := f.ask("owen", `{ user(login: "alice") { organizationVerifiedDomainEmails(login: "nope") } }`); len(r.Errors) != 1 || r.Errors[0]["type"] != "NOT_FOUND" {
		t.Errorf("an unknown organisation: %s", r.Raw)
	}
}
