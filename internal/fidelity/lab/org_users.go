package lab

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// firstOrg is one of GitHub's first organisations as GET /organizations
// lists it: its login and its description, null (nil) or a string, the
// empty one included, as recorded.
type firstOrg struct {
	login       string
	description *string
}

// firstOrgs are the organisations of GitHub's first page of GET
// /organizations, in ID order, as captures/20261203T131638Z-org-users
// recorded them (step 132): the records the list pages through, no more
// (card 065). Their IDs on GitHub run from 81 to 3428; the twin's come from
// the sequence, smaller than the lab's own, which is all the recording's
// placeholders ask.
func firstOrgs() []firstOrg {
	none := func() *string { return nil }
	s := func(v string) *string { return &v }
	return []firstOrg{
		{"engineyard", s("")},
		{"ministrycentered", s("")},
		{"collectiveidea", s("We build software to solve real problems.")},
		{"ogc", s("")},
		{"sevenwire", s("")},
		{"entryway", s("")},
		{"merb", none()},
		{"moneyspyder", none()},
		{"sproutit", none()},
		{"wrenchlabs", none()},
		{"ipvideomarketinfo", s("")},
		{"revelation", s("")},
		{"railslove", s("We're an agile team building new products for the web. And oh boy, we're kind of good at it. Want to work with us?")},
		{"railsdog", s("Leading Spree Commerce Integration Partner")},
		{"netguru", s("Building software for world changers")},
		{"animikii", s("")},
		{"cdr", s("New home @coder ")},
		{"sauspiel", s("")},
		{"wherecloud", s("")},
		{"lincolnloop", s("Makers of high performance web applications.")},
		{"notch8-old", s("")},
		{"edgecase", s("")},
		{"galaxycats", s("")},
		{"standout", s("")},
		{"trabian", s("")},
		{"wesabe", none()},
		{"aktagon", s("")},
		{"UntoThisLast", none()},
		{"gumgum", s("")},
		{"caring", s("")},
	}
}

// firstUsers are the users of GitHub's first page of GET /users?per_page=3,
// in ID order (org-users 134): mojombo, defunkt and pjhyett, GitHub's users
// 1 to 3. Only mojombo's profile is read (GET /user/1, step 137), so only
// his is told.
func firstUsers() []string { return []string{"mojombo", "defunkt", "pjhyett"} }

// mojombo's created_at and updated_at, as GET /user/1 gives them.
func mojomboTimes() (created, updated time.Time) {
	return time.Date(2007, time.October, 20, 5, 24, 19, 0, time.UTC),
		time.Date(2026, time.November, 18, 17, 19, 17, 0, time.UTC)
}

// strangers signed up right after ghtwin-alpha: GitHub's next two IDs, which
// GET /users?since= lists after alpha (org-users 135). Their sign-up times
// aren't recorded; any moment before bravo's keeps GitHub's order.
func strangers() []string { return []string{"kijido", "chassidysteerbat"} }

// orgUsers is captures/20261203T131638Z-org-users: reads only, but GET
// /users, GET /user/{account_id} and GET /organizations read all of GitHub,
// so the lab tells the accounts they page through (card 067) as public,
// fixed records, and no more: GitHub's first three users, mojombo's profile
// as GET /user/1 showed it (told in the setup: mojomboProfile), and the two
// strangers between the personas. It tells none of their histories, so
// mojombo's 66 public repositories, 62 gists and 25155 followers are
// declared, not told. GitHub's first organisations are told as the
// harness's, with no members, in 2008 (their created_at isn't in the
// recording; GitHub's organisations began in 2010, but only their order
// matters here, after its first users and before the lab's own
// organisation).
func orgUsers() []act {
	created, _ := mojomboTimes()
	first := firstUsers()
	return []act{
		{created, func(w *story.World) {
			w.Do(first[0], orgdomain.UserCreated{Login: first[0], Name: "Tom Preston-Werner", Email: "tom@mojombo.com"})
			for _, u := range first[1:] {
				w.Do(u, orgdomain.UserCreated{Login: u})
			}
		}},
		{time.Date(2008, time.January, 1, 0, 0, 0, 0, time.UTC), func(w *story.World) {
			for _, o := range firstOrgs() {
				w.Do(orgdomain.HarnessActor, orgdomain.OrgCreated{Login: o.login, Description: o.description})
			}
		}},
		// Alpha signed up at 12:05:57 (the setup); this chapter comes after
		// the setup, so within the second these follow.
		{on(28, 12, 5, 57), func(w *story.World) {
			for _, u := range strangers() {
				w.Do(u, orgdomain.UserCreated{Login: u})
			}
		}},
	}
}

// mojomboProfile is mojombo's profile as GET /user/1 showed it, set at his
// updated_at. It is told in the setup, not orgUsers' chapter: since card 080
// the twin makes user_profile_changed itself (PATCH /user), so an org-users
// act of it alone would be left out of that replay (lab.Plan.Without), and
// no recorded write makes it: GitHub's own history, like the setup.
func mojomboProfile() []act {
	s := func(v string) *string { return &v }
	_, updated := mojomboTimes()
	return []act{{updated, func(w *story.World) {
		w.Do(firstUsers()[0], orgdomain.UserProfileChanged{
			Login: firstUsers()[0], Company: s("@chatterbugapp, @redwoodjs, @preston-werner-ventures "),
			Blog: s("http://tom.preston-werner.com"), Location: s("San Francisco"), TwitterUsername: s("mojombo"),
		})
	}}}
}
