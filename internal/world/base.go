package world

import (
	"crypto/rsa"
	_ "embed" // the committed seed
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/appkey"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// The cast and the places of the base world. docs/base-world.md describes each.
const (
	Org = "acme"

	Owner         = "owen"  // owner of acme
	Alice         = "alice" // member, public membership, write on the repos she works in
	Bob           = "bob"   // member, private membership, write on the repos he works in
	Dana          = "dana"  // member with only the organisation's base permission
	Mia           = "mia"   // member with maintain on acme/api, and triage on acme/billing through a team
	Tom           = "tom"   // member with triage on acme/ops
	Carol         = "carol" // invited to acme, not yet accepted
	Dave          = "dave"  // outside collaborator on acme/billing
	Erin          = "erin"  // not in acme at all
	Frank         = "frank" // a user account that owns its own repositories
	App           = "acme-reader"
	AppBot        = App + orgdomain.BotSuffix
	CIApp         = "acme-ci"
	CIAppBot      = CIApp + orgdomain.BotSuffix
	CIWorkflow    = ".github/workflows/ci.yml" // acme/api's GitHub Actions workflow, named CI
	TestReport    = "test-report"              // the artifact that the build of each of its runs leaves: junit.xml
	RepoAPI       = "acme/api"                 // public
	RepoOps       = "acme/ops"                 // private
	RepoBilling   = "acme/billing"             // private, with an outside collaborator
	RepoDotfiles  = "frank/dotfiles"           // public
	RepoNotes     = "frank/notes"              // private, alice has write
	TeamEng       = "engineering"              // acme's closed team: alice maintains, bob is in it
	TeamPlatform  = "platform"                 // engineering's child: mia
	TeamSecurity  = "security"                 // acme's secret team: mia
	tokenPrefix   = "fake-token-"
	installSuffix = "-installation"
)

// read and write are App permission levels.
const (
	read  = "read"
	write = "write"
)

// metadata is the App permission every installation has.
const metadata = "metadata"

// More App permissions' names.
const (
	checksGrant   = "checks"
	contentsGrant = "contents"
	pullsGrant    = "pull_requests"
)

// Token is the bearer token the base world issues to a user. All tokens are
// obviously fake fixtures: they are accepted by the twin and by nothing else.
func Token(login string) string { return tokenPrefix + login }

// AppKey is the App's private key, made from its slug (internal/appkey): a
// consumer signs the App's JWTs with it (`go run ./cmd/app-key acme-reader`
// prints it as a PEM).
func AppKey() *rsa.PrivateKey { return appkey.For(App) }

// CIAppKey is the CI App's deterministic fixture key, derived from its slug.
func CIAppKey() *rsa.PrivateKey { return appkey.For(CIApp) }

// Installation tokens the base world issues to its Apps' bots.
const (
	AppToken   = tokenPrefix + App + installSuffix
	CIAppToken = tokenPrefix + CIApp + installSuffix
)

// A Viewer is one kind of caller of the twin and the token that acts as it.
type Viewer struct {
	// Kind says what sort of viewer this is, as docs/domain.md names them.
	Kind string
	// Login is who the token acts as: a user or the App's bot. Empty for
	// anonymous.
	Login string
	// Token is the bearer token, or empty for anonymous.
	Token string
}

// Scopes are the OAuth scopes of a base-world user's token: gh's defaults
// (gist, read:org, repo) and user, so every field's visibility can be read,
// and admin:org for the owner, as on the test org. Tokens that lack a scope
// are told by the stories that test them (docs/base-world.md).
func Scopes(login string) []string {
	if login == Owner {
		return []string{"admin:org", "delete_repo", "gist", "repo", "user"}
	}
	return []string{"gist", "read:org", "repo", "user"}
}

// Viewers are the base world's viewer kinds, in a fixed order, each with its
// token. This is the shared test matrix; the CI App is a separate workflow
// fixture. Anonymous is last and has no token.
func Viewers() []Viewer {
	return []Viewer{
		{"owner", Owner, Token(Owner)},
		{"member with a public membership", Alice, Token(Alice)},
		{"member", Bob, Token(Bob)},
		{"member with base permission only", Dana, Token(Dana)},
		{"member with maintain", Mia, Token(Mia)},
		{"member with triage", Tom, Token(Tom)},
		{"pending invitee", Carol, Token(Carol)},
		{"outside collaborator", Dave, Token(Dave)},
		{"non-member", Erin, Token(Erin)},
		{"user account owner", Frank, Token(Frank)},
		{"app installation", AppBot, AppToken},
		{"anonymous", "", ""},
	}
}

// date is a moment of the base world: always 2025, and the story's events are
// in the order things happen. The pull request stories (pulls.go) come after
// the last of them (the tokens, on 2025-04-15).
func date(month time.Month, day, hour, minute int) time.Time {
	return time.Date(2025, month, day, hour, minute, 0, 0, time.UTC)
}

// Base tells the base world. It is deterministic: the same story every time.
func Base() *story.World {
	w := story.New(date(time.January, 20, 10, 0))

	// Accounts, and frank's own repositories.
	frank := w.User(Frank).Name("Frank Fork")
	frank.Repo("dotfiles").AutoInit().Describe("Frank's dotfiles")

	w.At(date(time.February, 3, 10, 0)).User(Owner).Name("Owen Owner")
	w.At(date(time.February, 10, 10, 0)).User(Alice).Name("Alice Author")
	w.At(date(time.February, 11, 9, 30))
	frank.Repo("notes").Private().AutoInit().Describe("Frank's private notes").
		Collaborator(Alice, orgdomain.Write) // a direct grant on a user's repository

	w.At(date(time.February, 17, 10, 0)).User(Bob).Name("Bob Reviewer")
	w.At(date(time.March, 3, 10, 0)).User(Dana).Name("Dana Member")
	w.At(date(time.March, 10, 10, 0)).User(Carol).Name("Carol Invitee")
	w.At(date(time.March, 17, 10, 0)).User(Dave).Name("Dave Collaborator")
	w.At(date(time.March, 24, 10, 0)).User(Erin).Name("Erin Stranger")
	w.At(date(time.March, 31, 10, 0)).User(Mia).Name("Mia Maintainer")
	w.At(date(time.March, 31, 11, 0)).User(Tom).Name("Tom Triager")

	// The organisation, shaped like the test org: members get the base read
	// permission, and write is given per repository as a direct grant;
	// members can't create repositories; two-factor authentication is required;
	// the owner gave a billing email.
	no, yes, billing := false, true, "billing@acme.test"
	acme := w.At(date(time.April, 7, 9, 0)).Org(Org, Owner).Name("Acme").Describe("The base world's organisation")
	acme.Plan("free", 976562499, 10000, 0) // believed: GitHub's Free plan, see docs/test-org.md
	acme.Configure(orgdomain.OrgSettingChanged{MembersCanCreateRepositories: &no, TwoFactorRequired: &yes, BillingEmail: &billing})

	w.At(date(time.April, 7, 10, 0))
	acme.Member(Alice).Public()
	acme.Member(Bob)
	acme.Member(Dana)
	acme.Member(Mia)
	acme.Member(Tom)
	acme.Invite(Carol) // never accepted: the pending invitee

	// Repositories, with permissions given in different ways: base read for
	// every member, direct write, maintain and triage grants, and a direct
	// grant to someone who isn't a member.
	w.At(date(time.April, 8, 9, 0))
	acme.Repo("api").AutoInit().Describe("The public API").
		Collaborator(Alice, orgdomain.Write).
		Collaborator(Bob, orgdomain.Write).
		Collaborator(Mia, orgdomain.Maintain)
	acme.Repo("ops").Private().AutoInit().Describe("Private operations notes").
		Collaborator(Alice, orgdomain.Write).
		Collaborator(Bob, orgdomain.Write).
		Collaborator(Tom, orgdomain.Triage)
	acme.Repo("billing").Private().AutoInit().Describe("Private, with an outside collaborator").
		Collaborator(Dave, orgdomain.Write)

	w.At(date(time.April, 14, 9, 0))
	reader := tellReader(acme)

	w.At(date(time.April, 15, 9, 0))
	issueTokens(w, reader)
	tellPulls(w)
	tellAccounts(w, acme)
	tellCIApp(acme)
	tellActions(w)
	tellReaderNarrowed(w)
	return w
}

// readerPerms are the reader App's permissions, with pull_requests at a level.
func readerPerms(pulls string) map[string]string {
	return map[string]string{contentsGrant: read, "issues": read, "members": read, metadata: read, pullsGrant: pulls}
}

// tellReader installs the reader App on all of acme's repositories. It may
// write pull requests while the story has it review acme/api#3;
// tellReaderNarrowed makes it the read-only App every test meets.
func tellReader(acme *story.Org) *story.App {
	return acme.App(App, "Acme Reader").Describe("Reads everything in acme").
		Homepage("https://acme.test/reader").Key(appkey.PublicPEM(AppKey())).Asks(readerPerms(write)).
		Install(readerPerms(write))
}

// tellReaderNarrowed has owen take the reader App's pull_requests down to
// read, in its settings and its installation (card 152): it reviewed
// acme/api#3 when it could, and only reads from now on. Appended so the IDs
// before stay put.
func tellReaderNarrowed(w *story.World) {
	perms := readerPerms(read)
	w.Do(Owner, orgdomain.AppPermissionsChanged{App: App, Permissions: perms})
	w.Do(Owner, orgdomain.AppInstallationChanged{App: App, Org: Org, Selection: orgdomain.SelectionAll, Permissions: perms})
}

// tellActions has GitHub Actions run acme/api's CI workflow (card 146) on
// the head of acme/api#11, the open pull request, twice, as a workflow on
// both push and pull_request runs: once for alice's push of rework-routes
// and once for the pull request, each with a build and a lint job that
// pass, and a test report that the build leaves. The twin queues the jobs, and the story plays their runner. main and
// acme/api#3 are left with no checks, or the ones card 139 told. Appended so the
// IDs before stay put.
func tellActions(w *story.World) {
	api := w.Repo(RepoAPI)
	ci := api.Workflow(CIWorkflow, "CI").By(Alice).Plans("build", "lint")
	head := api.RefSHA("rework-routes")
	// The twin queues them by itself once a run is a follow-up again
	// (tasks/ready/396-github-thin-path.md), and this goes.
	queued := func(event string) *story.WorkflowRunRef {
		w.Step(0)
		run := ci.Run(head, event)
		for i, name := range []string{"build", "lint"} {
			if i == 1 {
				w.Step(story.DefaultStep)
			}
			w.Do(orgdomain.ActionsBot, prdomain.CheckRunCreated{Repo: RepoAPI, HeadSHA: head, Name: name, Status: prdomain.CheckQueued, CheckSuite: run.SuiteID(), Job: i + 1})
		}
		return run
	}
	for _, run := range []*story.WorkflowRunRef{queued("push"), queued("pull_request")} {
		run.Job("build").Steps("Set up job", "Run actions/checkout@v4", "Run go test ./...", "Complete job").
			Logs(setUpLog, checkoutLog, testLog, completeLog).
			Artifacts(prdomain.JobArtifact{Name: TestReport, Files: map[string]string{"junit.xml": testReport}}).
			Starts().Succeeds()
		run.Job("lint").Steps("Set up job", "Run golangci-lint", "Complete job").
			Logs(setUpLog, lintLog, completeLog).Succeeds()
	}
}

// tellAccounts tells what came after the pulls, in the order the cards added
// it, each after the last so the IDs before stay put: two-factor states,
// profiles, teams (card 070), follows, keys and social accounts (card 068),
// stars and watches (card 069), topics (card 074), the invitation
// lifetime (card 076), and commit statuses (card 139).
func tellAccounts(w *story.World, acme *story.Org) {
	tellTwoFactor(w)
	tellProfiles(w)
	tellTeams(acme)
	tellSocial(w)
	tellStars(w)
	tellTopics(w)
	tellInvitationLifetime(w)
	tellStatuses(w)
}

// tellStatuses has CI report on the head of acme/api#3 (card 139): ci/build
// went pending and then passed, so its first status is superseded, and
// ci/lint failed, so the commit's combined state is failure. Bob's script
// posts them with his token: who posts a status isn't modelled, only that
// they may. Appended so the IDs before stay put.
func tellStatuses(w *story.World) {
	api := w.Repo(RepoAPI).By(Bob)
	head := api.RefSHA("rework-config")
	api.Status(head, "ci/build").Description("Build started").TargetURL("https://ci.acme.test/builds/41").Pending()
	api.Status(head, "ci/lint").Description("2 problems").TargetURL("https://ci.acme.test/lint/41").Failure()
	api.Status(head, "ci/build").Description("Build passed").TargetURL("https://ci.acme.test/builds/41").Success()
}

// tellCIApp appends the installation after the existing seed events so their
// IDs stay put. CI workflows use its token to report on acme's commits.
func tellCIApp(acme *story.Org) {
	perms := map[string]string{checksGrant: write, "statuses": write, metadata: read}
	acme.App(CIApp, "Acme CI").Describe("Reports CI results in acme").
		Homepage("https://acme.test/ci").Key(appkey.PublicPEM(CIAppKey())).Asks(perms).
		Install(perms).Token(CIAppToken)
}

// tellInvitationLifetime has the harness keep invitations from expiring
// (card 076). Carol's invitation is from April 2025, and GitHub's expire
// after seven days, so at the clocks the tests and the lab run at she would
// have failed; the base world wants her pending. A test that wants expiry
// sets a lifetime through /_twin/limits. Told last so the IDs before stay
// put.
func tellInvitationLifetime(w *story.World) {
	never := 0
	w.Do(orgdomain.HarnessActor, orgdomain.InvitationLimitsSet{Lifetime: &never})
}

// tellTopics gives frank's repositories topics (card 074), so the APIs have
// values to agree on: two on public frank/dotfiles and one on private
// frank/notes, which alice (a writer) sees but may not change. The
// organisation's repositories have none, so their updated-at orders, which
// the connection tests pin, stay as they were. Told last, like the profiles,
// so the IDs of everything before stay put.
func tellTopics(w *story.World) {
	w.Do(Frank, orgdomain.RepoTopicsReplaced{Repo: RepoDotfiles, Names: []string{"dotfiles", "shell"}})
	w.Do(Frank, orgdomain.RepoTopicsReplaced{Repo: RepoNotes, Names: []string{"notes"}})
}

// tellProfiles gives some users the rest of a profile and email addresses
// (card 067), so the APIs have values to agree on: alice fills in every
// field and shows her primary address, bob a few and keeps his private, and
// frank has a website and an unverified second address. Everyone else keeps
// the empty profile they signed up with. Told last, like the two-factor
// settings, so the IDs of everything before stay put.
func tellProfiles(w *story.World) {
	yes, no := true, false
	s := func(v string) *string { return &v }
	w.Do(Alice, orgdomain.UserProfileChanged{
		Login: Alice, Email: s("alice@acme.test"), Bio: s("Writes the API."), Company: s("Acme"),
		Location: s("Wellington"), Blog: s("https://alice.example"), TwitterUsername: s("alice_author"),
		Hireable: &yes, Pronouns: s("she/her"),
	})
	w.Do(Alice, orgdomain.UserEmailSet{Login: Alice, Email: "alice@acme.test", Primary: true, Verified: true, Visibility: orgdomain.EmailPublic})
	w.Do(Alice, orgdomain.UserEmailSet{Login: Alice, Email: "alice@home.test", Verified: true})
	w.Do(Bob, orgdomain.UserProfileChanged{Login: Bob, Bio: s("Reviews everything."), Company: s("Acme"), Location: s("Auckland"), Hireable: &no})
	w.Do(Bob, orgdomain.UserEmailSet{Login: Bob, Email: "bob@acme.test", Primary: true, Verified: true, Visibility: orgdomain.EmailPrivate})
	w.Do(Frank, orgdomain.UserProfileChanged{Login: Frank, Blog: s("https://frank.example"), TwitterUsername: s("frankfork")})
	w.Do(Frank, orgdomain.UserEmailSet{Login: Frank, Email: "frank@fork.test", Primary: true, Verified: true, Visibility: orgdomain.EmailPrivate})
	w.Do(Frank, orgdomain.UserEmailSet{Login: Frank, Email: "frank@old.test"})
}

// tellTeams makes acme's teams (card 070), told after everything but the stars (the
// profiles included) so the IDs before stay put. Owen creates each, so he
// maintains each.
//
//   - engineering (closed): alice maintains it and bob is in it; it has
//     write on acme/api, which they have anyway.
//   - platform (closed, engineering's child): mia, who inherits engineering's
//     write on acme/api (below her own maintain) and gains platform's triage
//     on acme/billing, her one permission through a team.
//   - security (secret, notifications off): mia maintains it, and it has
//     read on acme/ops, the base permission. Only owen and mia see it.
//
// Dana, the base-permission member, and tom, the triager, are in none, so
// every other persona's permissions are what they were before teams.
func tellTeams(acme *story.Org) {
	eng := acme.Team("Engineering").Closed().Describe("Everyone who ships code")
	eng.Maintainer(Alice).Member(Bob).Repo(RepoAPI, orgdomain.Write)
	acme.Team("Platform").Parent(eng).Describe("The platform under engineering").
		Member(Mia).Repo(RepoBilling, orgdomain.Triage)
	acme.Team("Security").NotificationsOff().
		Maintainer(Mia).Repo(RepoOps, orgdomain.Read)
}

// tellStars has people star and watch acme's and frank's repositories, told
// last so the IDs of everything before stay put (card 069). Erin, who
// belongs to nothing, stars both public repositories; alice stars the
// private acme/ops too, which only acme's members see in her list; dana
// stars acme/api and takes it back. Alice and dave watch, and bob ignores
// acme/api, which is no watch. Nobody is subscribed automatically
// (captured: the lab's personas watched nothing, docs/domain.md). A star
// touches its repository's updated_at, so acme's are starred last-first in
// the order they were last updated before: api, ops, billing.
func tellStars(w *story.World) {
	w.Wait(time.Hour)
	star := func(login, repo string) { w.Do(login, orgdomain.RepoStarred{Repo: repo}) }
	for _, login := range []string{Alice, Bob, Erin, Frank, Dana} {
		star(login, Org+"/api")
	}
	w.Do(Dana, orgdomain.RepoUnstarred{Repo: Org + "/api"})
	star(Alice, Org+"/ops")
	star(Dave, Org+"/billing")
	star(Erin, Frank+"/dotfiles")
	star(Alice, Frank+"/dotfiles")
	for _, s := range []struct {
		login, repo string
		state       orgdomain.Subscription
	}{
		{Alice, Org + "/api", orgdomain.Subscribed}, {Alice, Org + "/ops", orgdomain.Subscribed},
		{Bob, Org + "/api", orgdomain.Ignored}, {Dave, Org + "/billing", orgdomain.Subscribed},
		{Frank, Frank + "/dotfiles", orgdomain.Subscribed},
	} {
		w.Do(s.login, orgdomain.RepoSubscriptionSet{Repo: s.repo, State: s.state})
	}
}

// tellTwoFactor sets everyone's two-factor authentication. Acme requires it,
// so its owner, members, invitee and outside collaborator have it on: bob
// by SMS, the method filter=2fa_insecure finds (believed), the rest with an
// authenticator app. Frank and erin, outside acme, never turned it on. It
// is told last so the IDs of everything before stay put; GitHub would have
// had them turn it on before joining.
func tellTwoFactor(w *story.World) {
	for _, login := range []string{Owner, Alice, Bob, Dana, Carol, Dave, Mia, Tom} {
		method := orgdomain.TwoFactorSecure
		if login == Bob {
			method = orgdomain.TwoFactorSMS
		}
		w.Do(login, orgdomain.UserTwoFactorSet{Login: login, Method: method})
	}
}

// issueTokens issues a token to every viewer that can have one. Users issue
// their own; the harness issues the App's.
func issueTokens(w *story.World, app *story.App) {
	for _, v := range Viewers() {
		switch {
		case v.Token == "":
		case v.Login == AppBot:
			app.Token(v.Token)
		default:
			w.Do(v.Login, orgdomain.TokenIssued{Token: v.Token, Login: v.Login, Scopes: Scopes(v.Login)})
		}
	}
}

//go:embed base.jsonl
var baseJSONL []byte

// BaseJSONL is the committed seed of the base world. A test checks it is what
// Base tells.
func BaseJSONL() []byte { return slices.Clone(baseJSONL) }

// What the steps of the CI workflow's jobs wrote, made up after a runner's own
// (docs/actions.md#logs).
const (
	setUpLog = `Current runner version: '2.331.0'
##[group]Runner Image
Image: ubuntu-24.04
##[endgroup]
`
	checkoutLog = `##[group]Run actions/checkout@v4
with:
  repository: acme/api
##[endgroup]
Syncing repository: acme/api
`
	testLog = `##[group]Run go test ./...
go test ./...
shell: /usr/bin/bash -e {0}
##[endgroup]
ok  	acme/api	0.412s
`
	lintLog = `##[group]Run golangci-lint run
golangci-lint run
shell: /usr/bin/bash -e {0}
##[endgroup]
0 issues.
`
	completeLog = "Cleaning up orphan processes\n"
	testReport  = `<?xml version="1.0" encoding="UTF-8"?>
<testsuites tests="3" failures="0" errors="0" time="0.412">
	<testsuite tests="3" failures="0" time="0.412" name="acme/api" timestamp="2025-06-03T10:21:12Z">
		<testcase classname="acme/api" name="TestRoutes" time="0.301"></testcase>
		<testcase classname="acme/api" name="TestConfig" time="0.090"></testcase>
		<testcase classname="acme/api" name="TestHealth" time="0.021"></testcase>
	</testsuite>
</testsuites>
`
)
