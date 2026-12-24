// Package lab recreates the GitHub test org, ghtwin-lab, as a story: the same
// logins, repositories, pull request numbers and contents, with every cause
// the captures in captures/ made, at the moment GitHub says it happened. The
// fidelity replay (internal/fidelity) loads it and reads it the way the
// captures read real GitHub, so the twin's answers can be compared with
// GitHub's (docs/fidelity.md).
//
// The test org is one world, and the capture scripts ran in parallel against
// it on 2026-11-29 (reads during pr-bumps, review-decision and bump-timing
// overlapping), so this is one story with a chapter per capture rather than a
// story per capture: each chapter is a list of timed acts, and Tell merges
// them in time order. Within one second, acts keep the order they're listed
// in, which is the order of GitHub's IDs where the capture shows them.
//
// Times come from GitHub's answers: created_at, submitted_at and the like for
// what has one, the response's Date for what hasn't. The setup on 2026-11-28
// wasn't captured: its times come from the repositories' created_at and
// docs/test-org.md, and the account creation times are estimated from the
// accounts' IDs.
package lab

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// The test org's accounts and repositories (docs/test-org.md).
const (
	Org            = "ghtwin-lab"
	Admin          = "ghtwin-admin"   // owns the org
	Alpha          = "ghtwin-alpha"   // member, write; usually the author
	Bravo          = "ghtwin-bravo"   // member, write; usually the reviewer
	Charlie        = "ghtwin-charlie" // invited, never accepted (flagged)
	SandboxA       = Org + "/sandbox-a"
	SandboxB       = Org + "/sandbox-b"
	PrivateSandbox = Org + "/private-sandbox"
	PrivateCollab  = Org + "/private-collab"
)

// ErrTell means the lab story failed to tell.
var ErrTell = errors.New("lab story")

// Token is the bearer token the lab issues to a test-org account: obviously
// fake, accepted by the twin and nothing else.
func Token(login string) string { return "fake-token-" + login }

// GHClientID is the GitHub CLI's OAuth app, which minted the personas'
// tokens (`gh auth login`): GitHub names it in X-OAuth-Client-Id.
const GHClientID = "178c6fc778ccc68e1d6a"

// gh asks for gist and repo by default, so every persona's token has both.
const (
	scopeGist = "gist"
	scopeRepo = "repo"
)

// Scopes are the scopes of a persona's token, as X-OAuth-Scopes shows them
// (captured): gh's defaults, and for admin the ones docs/test-org.md asked for.
func Scopes(login string) []string {
	if login == Admin {
		return []string{"admin:org", "delete_repo", scopeGist, scopeRepo}
	}
	return []string{scopeGist, "read:org", scopeRepo}
}

// InvalidToken is what the capture library sends as the "invalid" persona: a
// well-formed token GitHub doesn't know, and neither does the twin.
const InvalidToken = "ghp_000000000000000000000000000000000000"

// refreshed is when alpha and bravo refreshed their gh logins with the
// scopes card 049's writes need (gh auth refresh, 2026-12-09, before
// restore-org.sh's first call at 02:03Z; the minute isn't recorded). Each
// got a new token, which gh keeps from then on; the old one stays valid on
// GitHub, but no later capture sends it.
func refreshed() time.Time { return time.Date(2026, time.December, 9, 2, 0, 0, 0, time.UTC) }

// RefreshedScopes are the scopes of alpha's and bravo's tokens from
// refreshed() on, as X-OAuth-Scopes shows them (captured: org-lifecycle).
func RefreshedScopes(login string) []string {
	if login == Alpha {
		return []string{"admin:public_key", "admin:ssh_signing_key", scopeGist, scopeRepo, "user", "write:org"}
	}
	return []string{scopeGist, "read:org", scopeRepo, "user"}
}

// RefreshedToken is a persona's token from refreshed() on.
func RefreshedToken(login string) string { return Token(login) + "-refreshed" }

// Personas maps the capture library's personas to the tokens the twin knows.
// "anon" is missing: it sends no Authorization header.
func Personas() map[string]string {
	return map[string]string{
		"admin": Token(Admin), "alpha": Token(Alpha), "bravo": Token(Bravo), "charlie": Token(Charlie),
		"invalid": InvalidToken, "reader-app": ReaderAppToken,
	}
}

// PersonasAt is Personas for a capture that began at the given moment:
// from refreshed() on, alpha and bravo send their refreshed tokens.
func PersonasAt(at time.Time) map[string]string {
	m := Personas()
	if !at.Before(refreshed()) {
		m["alpha"], m["bravo"] = RefreshedToken(Alpha), RefreshedToken(Bravo)
	}
	return m
}

// act is one cause at one moment.
type act struct {
	at time.Time
	do func(w *story.World)
}

// tagged is an act with the chapter it belongs to: the capture ("pr-bumps",
// as the scenario is named), or Setup for what no capture recorded.
type tagged struct {
	act
	chapter string
}

// Claimed says whether this event type from this source is replaced by replay.
// A blank source means the act has not been attributed to an operation.
type Claimed func(eventlog.Type, string) bool

// Tell tells the lab's history from its setup to the last capture.
func Tell() (*story.World, error) {
	w, _, err := tell(sorted())
	return w, err
}

// Setup is the chapter of what no capture recorded: the accounts, the
// organisation and its repositories on 2026-11-28.
const Setup = "setup"

// chapters is every chapter's name (its scenario's) and acts, in order.
func chapters() []struct {
	name string
	acts []act
} {
	return []struct {
		name string
		acts []act
	}{
		{Setup, slices.Concat(setup(), mojomboProfile(), restored(), graphqlShapeEarlier())}, {"pr-bumps", prBumps()}, {"review-decision", reviewDecision()}, {"bump-timing", bumpTiming()},
		{"ties", ties()}, {"edges", edges()}, {diffsChapter, diffs()}, {"diff-lines", diffLines()},
		// 2026-12-02, one file each (card 029). validation and pr-orders only
		// read, so they have no chapter.
		{"merge-gate", mergeGate()},
		{"push-lag", pushLag()},
		{"new-repos", newRepos()},
		{"merge-ok", mergeOK()},
		{"review-extras", reviewExtras()},
		{"org-reads", orgReads()},
		{"forks", forks()},
		{"graphql-shape", graphqlShape()},
		{"issues-graphql", issuesGraphQL()},
		{"issues-rest", issuesREST()},
		{"git-rest", gitREST()},
		{"org-users", orgUsers()},
		{"org-lifecycle", orgLifecycle()},
		{"org-writes", orgWritesPartial()},
		{"org-writes-members-2", orgWritesMembers2()},
		{"org-writes-create", orgWritesCreate()},
		{"org-writes-repo-1", orgWritesRepo1()},
		{"org-writes-repo-2", orgWritesRepo2()},
		{"org-writes-teams-1", orgWritesTeams1()},
		{"org-writes-blocks-1", orgWritesBlocks1()},
		{"org-writes-blocks-2", orgWritesBlocks2()},
		{"org-writes-profile-1", orgWritesProfile1()},
		{"org-writes-profile-2", orgWritesProfile2()},
		{"org-writes-teams-2", orgWritesTeams2()},
		{"org-writes-graphql", orgWritesGraphQL()},
		{"org-writes-delete", orgWritesDelete()},
		{"search", search()},
	}
}

// Chapters are the names of the chapters, in order.
func Chapters() []string {
	all := chapters()
	out := make([]string, 0, len(all))
	for _, c := range all {
		out = append(out, c.name)
	}
	return out
}

// sorted is every act, in the order the lab tells them: by time, and within
// one second as the chapters list them.
func sorted() []tagged {
	var acts []tagged
	for _, c := range chapters() {
		for _, a := range c.acts {
			acts = append(acts, tagged{a, c.name})
		}
	}
	slices.SortStableFunc(acts, func(a, b tagged) int { return a.at.Compare(b.at) })
	return acts
}

// A Plan is the whole lab told once: its seed, and which of the seed's events
// each act caused, so the seed can be had without some acts.
type Plan struct {
	seed  []byte
	lines [][]byte // the seed's events, one per line
	acts  []planAct
}

type planAct struct {
	chapter string
	source  string // recorded operation, for types requiring source-aware ownership
	first   int    // index of the act's first event in lines
	types   []eventlog.Type
}

// NewPlan tells the whole lab.
func NewPlan() (*Plan, error) { return plan(sorted()) }

func plan(all []tagged) (*Plan, error) {
	p := &Plan{}
	w, acts, err := tell(all)
	if err != nil {
		return nil, err
	}
	p.acts = acts
	if p.seed, err = w.JSONL(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrTell, err)
	}
	p.lines = bytes.Split(bytes.TrimSuffix(p.seed, []byte("\n")), []byte("\n"))
	return p, nil
}

// Seed is the lab's seed.
func (p *Plan) Seed() []byte { return p.seed }

// Without is the seed for replaying one capture's writes: without each act of
// the chapter whose events are all claimed for their source, because the twin
// makes those itself when the replay sends the recorded write. An act that
// tells even one unclaimed event stays whole, so a write that causes several
// events moves over only when every one is claimed. Other chapters' acts all
// stay: their writes aren't sent in this replay.
//
// The events left keep the IDs they refer to: events refer to what they create
// by sequence number (a comment's database ID), and the twin gives a live
// write the number the full telling gave its act, provided the replay appends
// it in the same place in the order (internal/fidelity feeds the lines and the
// writes as one stream in time order). A write that lands elsewhere, or
// isn't made, shifts the numbers of what follows, and the events that refer
// to them are refused when the replay feeds them. That is loud, and the fix
// is the act's time, which should be the step's (the response's Date). The
// lines have no "seq", as a seed may not. changed says whether anything was
// left out; if not, the seed is the whole lab's and can be loaded as it is,
// with the later events scheduled.
func (p *Plan) Without(chapter string, claimed Claimed) (seed []byte, changed bool) {
	drop := make([]bool, len(p.lines))
	dropped := false
	for _, a := range p.acts {
		if a.chapter != chapter || claimed == nil || len(a.types) == 0 {
			continue
		}
		all := true
		for _, t := range a.types {
			all = all && claimed(t, a.source)
		}
		if !all {
			continue
		}
		for i := range a.types {
			drop[a.first+i] = true
		}
		dropped = true
	}
	if !dropped {
		return p.seed, false
	}
	var out bytes.Buffer
	for i, line := range p.lines {
		if drop[i] {
			continue
		}
		out.Write(withoutSeq(line))
		out.WriteByte('\n')
	}
	return out.Bytes(), true
}

// withoutSeq is a seed line without its "seq" (the line is the story's own
// output, so it parses).
func withoutSeq(line []byte) []byte {
	var m map[string]json.RawMessage
	if json.Unmarshal(line, &m) != nil {
		return line
	}
	delete(m, "seq")
	kept, err := json.Marshal(m)
	if err != nil {
		return line
	}
	return kept
}

// tell tells the acts in order, and returns for each what it caused (the held
// back creation is settled first, so it belongs to the act that made it).
func tell(acts []tagged) (*story.World, []planAct, error) {
	// Every event of an act happens at the act's moment.
	w := story.New(acts[0].at, story.WithStep(0))
	// GitHub's delays, as captured (docs/domain-pull-requests.md).
	w.Delays(consistdomain.Settings{
		UpdatedAtDelay: bumpDelay, MergeableDelay: int(mergeableAfter / time.Second), MergeablePushDelay: mergeableAfterPush,
		PushVisibilityDelay: pushVisibleAfter,
		// GitHub's shared cache of anonymous reads (cache-control max-age=60).
		AnonymousCache: anonymousCache,
	})
	var out []planAct
	seen := 0
	reviewActs := map[string]bool{}
	for _, a := range acts {
		w.At(a.at)
		a.do(w)
		evs, err := w.Events()
		if err != nil {
			return nil, nil, fmt.Errorf("%w: %w", ErrTell, err)
		}
		types := make([]eventlog.Type, 0, len(evs)-seen)
		for _, ev := range evs[seen:] {
			types = append(types, ev.Type())
		}
		source := reviewSource(a.chapter, a.at)
		if slices.Contains(types, prdomain.TypeReviewSubmitted) {
			key := a.chapter + "/" + a.at.Format(time.RFC3339Nano)
			if source == "" || reviewActs[key] {
				return nil, nil, fmt.Errorf("%w: missing or ambiguous review submission source at %s", ErrTell, key)
			}
			reviewActs[key] = true
		}
		out = append(out, planAct{chapter: a.chapter, source: source, first: seen, types: types})
		seen = len(evs)
	}
	if err := w.Err(); err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrTell, err)
	}
	return w, out, nil
}

// JSONL is the lab's seed.
func JSONL() ([]byte, error) {
	p, err := NewPlan()
	if err != nil {
		return nil, err
	}
	return p.Seed(), nil
}

// The profile text GitHub shows (the scopes capture).
const (
	personaBio     = "Test account for ghtwin-lab. Automation only, not a person."
	orgDescription = "Test org for jay-aye-see-kay/digital-twins. Test data only, automation only."
)

// on is a moment on a day of the lab, UTC, to the second.
func on(day, hour, minute, second int) time.Time {
	return time.Date(2026, time.November, day, hour, minute, second, 0, time.UTC)
}

// at29 is a moment on 2026-11-29, the day of the captures.
func at29(hour, minute, second int) time.Time { return on(29, hour, minute, second) }

// setup is the test org as docs/test-org.md describes it, on 2026-11-28.
// Repository times are their created_at; GitHub's auto_init commit, and
// updated_at and pushed_at, land 1 to 3 s later (the twin: 2 s). Each gets
// GitHub's default labels, "bug" among them, which pr-bumps uses. Account times are GitHub's created_at and
// updated_at (the scopes capture): each persona's bio, and the org's
// description and repository visibility setting, were set by hand a few
// minutes after it was created.
func setup() []act {
	yes := true
	return []act{
		{on(28, 11, 25, 11), user(Admin)},
		{on(28, 11, 28, 25), bio(Admin)},
		{on(28, 11, 31, 45), createOrg},
		{on(28, 11, 44, 42), repo("sandbox-a", "", orgdomain.Public)},
		{on(28, 11, 45, 10), repo("sandbox-b", "", orgdomain.Public)},
		{on(28, 11, 45, 29), repo("private-sandbox", "", orgdomain.Private)},
		{on(28, 11, 50, 19), registerReader},
		{on(28, 11, 55, 1), installReader},
		{on(28, 12, 5, 57), user(Alpha)},
		// Her primary address, verified at signup, private as
		// org-writes.sh read it before its profile pieces (2026-12-13):
		// what PATCH /user/email/visibility answered (profile-1 008, 009).
		{on(28, 12, 5, 57), func(w *story.World) {
			w.Do(Alpha, orgdomain.UserEmailSet{Login: Alpha, Email: alphaEmail, Primary: true, Verified: true, Visibility: orgdomain.EmailPrivate})
		}},
		{on(28, 12, 8, 31), bio(Alpha)},
		{on(28, 12, 26, 9), func(w *story.World) {
			w.Do(Admin, orgdomain.OrgProfileChanged{Org: Org, Description: new(orgDescription)})
			w.Do(Admin, orgdomain.OrgSettingChanged{Org: Org, MembersCanChangeRepoVisibility: &yes})
		}},
		{on(28, 12, 25, 48), changeReader},
		{on(28, 12, 27, 16), widenReader},
		{on(28, 12, 44, 19), repo("private-collab", "Test data only. Outside collaborator cases.", orgdomain.Private)},
		{on(28, 12, 45, 59), user(Bravo)},
		{on(28, 12, 48, 0), invite(Alpha)},
		{on(28, 12, 48, 29), bio(Bravo)},
		{on(28, 12, 49, 3), invite(Bravo)},
		{on(28, 12, 52, 7), user(Charlie)},
		// GitHub flagged charlie at or soon after signing up: the first
		// sign of it, his hidden profile, was seen on 2026-11-28
		// (docs/test-org.md); the moment isn't known.
		{on(28, 12, 52, 7), func(w *story.World) { w.Do(orgdomain.HarnessActor, orgdomain.UserFlagged{Login: Charlie}) }},
		{on(28, 12, 52, 38), bio(Charlie)},
		{on(28, 13, 0, 0), invite(Charlie)},
		{on(28, 13, 10, 0), func(w *story.World) {
			w.Do(Alpha, orgdomain.InvitationAccepted{Org: Org, Invitee: Alpha})
			w.Do(Bravo, orgdomain.InvitationAccepted{Org: Org, Invitee: Bravo})
		}},
		{on(28, 13, 20, 0), func(w *story.World) {
			for _, r := range []string{SandboxA, SandboxB, PrivateSandbox} {
				for _, u := range []string{Alpha, Bravo} {
					w.Do(Admin, orgdomain.CollaboratorAdded{Repo: r, User: u, Permission: orgdomain.Write})
				}
			}
		}},
		{on(28, 13, 30, 0), func(w *story.World) {
			for _, u := range []string{Admin, Alpha, Bravo, Charlie} {
				w.Do(u, orgdomain.TokenIssued{Token: Token(u), Login: u, Scopes: Scopes(u), OAuthClientID: GHClientID})
			}
		}},
	}
}

// restored is what happened to the org between the captures of 2026-12-03
// and card 049's of 2026-12-09, as docs/test-org.md's leftovers record it.
// On 2026-12-03 a stopped org-writes.sh run cancelled charlie's invitation
// (about 14:15Z: the first of that day's invitation-type changes; the
// moment isn't recorded, and nothing captured before 2026-12-09 reads the
// invitation). It also made alpha an owner until restore-org.sh made her a
// member again on 2026-12-09; that isn't told (its moments aren't recorded),
// so the lab's alpha is a member throughout, as every capture but those of
// 2026-12-03 after 14:15Z saw her. On 2026-12-09 alpha and bravo refreshed
// their tokens (refreshed), and restore-org.sh invited charlie again: the
// invitation's created_at, 13:05:21+11:00 (org-lifecycle 002).
func restored() []act {
	return []act{
		{time.Date(2026, time.December, 3, 14, 15, 0, 0, time.UTC), func(w *story.World) {
			w.Do(Admin, orgdomain.OrgInvitationCancelled{Org: Org, Invitee: Charlie})
		}},
		{refreshed(), func(w *story.World) {
			for _, u := range []string{Alpha, Bravo} {
				w.Do(u, orgdomain.TokenIssued{Token: RefreshedToken(u), Login: u, Scopes: RefreshedScopes(u), OAuthClientID: GHClientID})
			}
		}},
		// The capture library minted the App's installation token off the
		// record for org-apps (scripts/capture/lib.sh), at its start: an
		// hour's life, all the installation's repositories and permissions.
		{readerTokenAt(), func(w *story.World) {
			exp := readerTokenAt().Add(time.Hour)
			w.Do(orgdomain.HarnessActor, orgdomain.TokenIssued{Token: ReaderAppToken, Login: ReaderApp + orgdomain.BotSuffix, ExpiresAt: &exp})
		}},
		{time.Date(2026, time.December, 9, 2, 5, 21, 0, time.UTC), invite(Charlie)},
		// The second stopped org-writes.sh run of 2026-12-09 (03:15Z) was
		// refused before it changed anything, but its EXIT trap restored
		// the org's description and location all the same: the org's
		// updated_at, 03:15:07Z, as org-writes 007 read it next day.
		{time.Date(2026, time.December, 9, 3, 15, 7, 0, time.UTC), func(w *story.World) {
			w.Do(Admin, orgdomain.OrgProfileChanged{Org: Org, Description: new(orgDescription), Location: new("")})
		}},
	}
}

// readerTokenAt is when org-apps began (its capture's name).
func readerTokenAt() time.Time { return time.Date(2026, time.December, 9, 2, 3, 28, 0, time.UTC) }

// ReaderAppToken is the reader-app persona's installation token.
const ReaderAppToken = "ghs_lab_reader_app" //nolint:gosec // G101: the lab's own made-up token, known only to the twin

// JWTs are the personas that send a JWT the replay makes at each step's
// time (fidelity.World.JWTs).
func JWTs() map[string]func(time.Time) (string, error) {
	return map[string]func(time.Time) (string, error){"reader-app-jwt": ReaderJWT}
}

// Minted are the personas that send the installation token the twin last
// made in the replay: the capture's reader-app-made sent the one GitHub
// made at the step before (fidelity.World.Minted).
func Minted() map[string]bool { return map[string]bool{"reader-app-made": true} }

// billingEmail is the address admin gave GitHub as the organisation's
// billing email when creating it, as an owner's GET /orgs/{org} shows it
// (captured: org-reads, org-users).
const billingEmail = "user+ghtwin-admin@jackrose.co.nz"

// alphaEmail is alpha's primary address (captured: org-writes profile-1).
const alphaEmail = "user+ghtwin-alpha@jackrose.co.nz"

// createOrg is the organisation as admin created and configured it.
func createOrg(w *story.World) {
	read, no, yes := orgdomain.Read, false, true
	w.Do(Admin, orgdomain.OrgCreated{Login: Org})
	w.Do(Admin, orgdomain.OrgSettingChanged{
		Org: Org, DefaultRepositoryPermission: &read, TwoFactorRequired: &yes, MembersCanCreateRepositories: &no,
		BillingEmail: new(billingEmail),
	})
	// GitHub Free, as a member's GET /orgs/{org} shows it.
	w.Do(orgdomain.HarnessActor, orgdomain.OrgPlanSet{Org: Org, Name: "free", Space: 976562499, PrivateRepos: 10000, Seats: 0})
}

func repo(name, description string, visibility orgdomain.Visibility) func(w *story.World) {
	return func(w *story.World) {
		// GitHub Free has no wikis for private repositories: the projection
		// derives has_wiki false from the organisation's plan (card 072).
		w.Do(Admin, orgdomain.RepoCreated{Owner: Org, Name: name, Visibility: visibility, AutoInit: true, Description: description})
	}
}

// melbourne is where the lab's personas were made and are used from: the
// zone GitHub dates an object they make without naming a date in (captured:
// git-rest 131, +1100 in December).
var melbourne = func() *time.Location { //nolint:gochecknoglobals // a constant zone, loaded once
	loc, err := time.LoadLocation("Australia/Melbourne")
	if err != nil {
		panic(err)
	}
	return loc
}()

// user is a persona signing up and turning on two-factor authentication
// with an authenticator app at once (docs/test-org-setup.md: TOTP at signup).
func user(login string) func(w *story.World) {
	return func(w *story.World) {
		w.Do(login, orgdomain.UserCreated{Login: login, TimeZone: melbourne.String()})
		w.Do(login, orgdomain.UserTwoFactorSet{Login: login, Method: orgdomain.TwoFactorSecure})
	}
}

// bio is a persona setting its bio, by hand after signing up.
func bio(login string) func(w *story.World) {
	return func(w *story.World) { w.Do(login, orgdomain.UserProfileChanged{Login: login, Bio: new(personaBio)}) }
}

func invite(login string) func(w *story.World) {
	return func(w *story.World) {
		w.Do(Admin, orgdomain.MemberInvited{Org: Org, Invitee: login, Role: orgdomain.RoleMember})
	}
}
