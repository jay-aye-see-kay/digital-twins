package rest

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

func TestUsersGetByID(t *testing.T) { // GET /user/{account_id}
	f := readBase(t)
	alice := f.get(anon, "/users/alice").object(t)
	id := jsonNumber(alice["id"])
	// The account by ID is GET /users/{username}'s, to anyone (captured:
	// org-users 136, 137 and 586).
	for _, v := range []string{anon, erin, owen, appBot} {
		r := f.get(v, "/user/"+id)
		if got := r.object(t); r.Status != 200 || !reflect.DeepEqual(got, alice) {
			t.Errorf("%q: %d %v", v, r.Status, got)
		}
		if r.Header.Get("Last-Modified") == "" {
			t.Errorf("%q: no Last-Modified", v)
		}
	}
	acme := f.get(anon, "/users/acme").object(t)
	if got := f.get(anon, "/user/"+jsonNumber(acme["id"])).object(t); !reflect.DeepEqual(got, acme) {
		t.Errorf("an organisation by ID: %v", got)
	}
	r := f.get(anon, "/user/99999")
	if msg, docs, _ := errorOf(t, r); r.Status != 404 || msg != "Not Found" || docs != "https://docs.github.com/rest" {
		t.Errorf("an ID nobody has: %d %q %q", r.Status, msg, docs)
	}
}

func TestUsersList(t *testing.T) { // GET /users
	f := readBase(t)
	// Every account, users and organisations, in ID order, to anyone
	// (captured: org-users 134 and 601; the docs say it includes
	// organisations).
	all := logins(t, f.get(anon, "/users?per_page=100"), "login")
	if len(all) != 11 || all[0] != "frank" || !slices.Contains(all, "acme") || slices.Contains(all, "acme-reader[bot]") {
		t.Errorf("every account: %v", all)
	}
	for _, v := range []string{erin, owen, appBot} {
		if got := logins(t, f.get(v, "/users?per_page=100"), "login"); !slices.Equal(got, all) {
			t.Errorf("%q: %v", v, got)
		}
	}
	// It pages by since alone (captured: org-users 134 and 135): next is
	// since the page's last ID, in place or appended, and first a URI
	// template, on every page.
	first := f.get(anon, "/users?per_page=2")
	page := first.list(t)
	id := jsonNumber(page[1]["id"])
	want := `<http://twin.test/users?per_page=2&since=` + id + `>; rel="next", <http://twin.test/users{?since}>; rel="first"`
	if got := first.Header.Get("Link"); got != want {
		t.Errorf("Link:\n got %s\nwant %s", got, want)
	}
	next := f.get(anon, "/users?since="+id+"&per_page=2")
	if got := logins(t, next, "login"); !slices.Equal(got, all[2:4]) {
		t.Errorf("since %s: %v, want %v", id, got, all[2:4])
	}
	if got := next.Header.Get("Link"); !strings.HasPrefix(got, `<http://twin.test/users?since=`+jsonNumber(next.list(t)[1]["id"])+`&per_page=2>; rel="next"`) {
		t.Errorf("since is replaced in place: %s", got)
	}
	lastID := jsonNumber(f.get(anon, "/users?per_page=100").list(t)[len(all)-2]["id"])
	if got := f.get(anon, "/users?since="+lastID).Header.Get("Link"); got != `<http://twin.test/users{?since}>; rel="first"` {
		t.Errorf("the last page has only first: %s", got)
	}
	// The items are simple users.
	if _, ok := page[0]["name"]; ok || page[0]["type"] != "User" {
		t.Errorf("a simple user: %v", page[0])
	}
	if r := f.get(anon, "/users?since=frank"); r.Status != 501 {
		t.Errorf("since that isn't an ID: %d", r.Status)
	}
}

func contexts(t *testing.T, r reply) []string {
	t.Helper()
	if r.Status != 200 {
		t.Fatalf("hovercard: %d %s", r.Status, r.Raw)
	}
	cs := subs(t, r.object(t), "contexts")
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		m, _ := c.(map[string]any)
		octicon, _ := m["octicon"].(string)
		message, _ := m["message"].(string)
		out = append(out, octicon+": "+message)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func TestHovercard(t *testing.T) { // GET /users/{username}/hovercard
	f := newBase(t)
	member := "organization: Member of @acme"
	// A concealed membership shows to the user and fellow members, not to a
	// non-member (captured: org-users, bob's is concealed); a public one to
	// anyone signed in.
	for v, want := range map[string][]string{"bob": {member}, owen: {member}, erin: nil, dave: nil} {
		if got := contexts(t, f.get(v, "/users/bob/hovercard")); !slices.Equal(got, want) {
			t.Errorf("bob's, as %q: %v, want %v", v, got, want)
		}
	}
	if got := contexts(t, f.get(erin, "/users/alice/hovercard")); !slices.Equal(got, []string{member}) {
		t.Errorf("alice's public membership: %v", got)
	}
	// A new account joined this month (captured: 5 days after signing up).
	f.append(eventlog.By("zed", orgdomain.UserCreated{Login: "zed"}))
	if got := contexts(t, f.get(erin, "/users/zed/hovercard")); !slices.Equal(got, []string{"rocket: Joined GitHub this month"}) {
		t.Errorf("a new account: %v", got)
	}
	// Anonymous is refused; an unknown user is a 404.
	if r := f.get(anon, "/users/bob/hovercard"); r.Status != 401 {
		t.Errorf("anonymous: %d", r.Status)
	}
	if r := f.get(erin, "/users/nobody/hovercard"); r.Status != 404 {
		t.Errorf("unknown: %d", r.Status)
	}

	// Subjects: an organisation names that organisation; a repository adds
	// its owner's context.
	acme := jsonNumber(f.get(owen, "/orgs/acme").object(t)["id"])
	if got := contexts(t, f.get(owen, "/users/bob/hovercard?subject_type=organization&subject_id="+acme)); !slices.Equal(got, []string{member}) {
		t.Errorf("subject acme: %v", got)
	}
	notes := jsonNumber(f.get("frank", "/repos/frank/dotfiles").object(t)["id"])
	if got := contexts(t, f.get(erin, "/users/frank/hovercard?subject_type=repository&subject_id="+notes)); !slices.Equal(got, []string{"repo: Owns this repository"}) {
		t.Errorf("subject frank/dotfiles: %v", got)
	}
	if got := contexts(t, f.get(erin, "/users/erin/hovercard?subject_type=repository&subject_id="+notes)); got != nil {
		t.Errorf("someone else's repository: %v", got)
	}
	// The subject organisation is found however many others the user is in.
	f.append(eventlog.By("owen", orgdomain.OrgCreated{Login: "beta"}),
		eventlog.By("owen", orgdomain.OrgCreated{Login: "gamma"}))
	gamma := jsonNumber(f.get(owen, "/orgs/gamma").object(t)["id"])
	if got := contexts(t, f.get(owen, "/users/owen/hovercard?subject_type=organization&subject_id="+gamma)); !slices.Equal(got, []string{"organization: Member of @gamma"}) {
		t.Errorf("subject gamma, owen's third organisation: %v", got)
	}
	if got := contexts(t, f.get(owen, "/users/bob/hovercard?subject_type=organization&subject_id="+gamma)); got != nil {
		t.Errorf("subject gamma, which bob isn't in: %v", got)
	}
	for _, q := range []string{
		"subject_type=issue&subject_id=1", "subject_type=organization", "subject_id=" + acme,
		"subject_type=organization&subject_id=99999", "subject_type=repository&subject_id=x",
	} {
		if r := f.get(owen, "/users/bob/hovercard?"+q); r.Status != 501 {
			t.Errorf("%s: %d", q, r.Status)
		}
	}
	if r := f.get(owen, "/users/acme/hovercard"); r.Status != 501 {
		t.Errorf("an organisation's hovercard: %d", r.Status)
	}
}

func TestEmails(t *testing.T) { // GET /user/emails and /user/public_emails
	f := newBase(t)
	r := f.get(alice, "/user/emails")
	got := r.list(t)
	want := []map[string]any{
		{"email": "alice@acme.test", "primary": true, "verified": true, "visibility": "public"},
		{"email": "alice@home.test", "primary": false, "verified": true, "visibility": nil},
	} // no noreply address (captured: org-writes profile-1 008 and 009)
	if r.Status != 200 || !reflect.DeepEqual(got, want) {
		t.Errorf("alice's emails: %d %v", r.Status, got)
	}
	if got := r.Header.Get("X-Accepted-Oauth-Scopes"); got != "user, user:email" {
		t.Errorf("accepted scopes: %q", got)
	}
	page := f.get(alice, "/user/emails?per_page=1&page=2")
	if l := page.list(t); len(l) != 1 || l[0]["email"] != "alice@home.test" || !strings.Contains(page.Header.Get("Link"), `rel="prev"`) {
		t.Errorf("page 2: %v %s", l, page.Header.Get("Link"))
	}
	if l := f.get(alice, "/user/public_emails").list(t); len(l) != 1 || l[0]["email"] != "alice@acme.test" {
		t.Errorf("alice's public emails: %v", l)
	}
	// Bob's primary is private; dana has no address the twin tells.
	if l := f.get("bob", "/user/public_emails").list(t); len(l) != 0 {
		t.Errorf("bob's public emails: %v", l)
	}
	if l := f.get(dana, "/user/emails").list(t); len(l) != 0 {
		t.Errorf("dana's emails: %v", l)
	}
	// Without user or user:email, a 404 (captured: every persona); the
	// public list needs no scope (captured).
	f.append(eventlog.By("alice", orgdomain.TokenIssued{Token: "narrow", Login: "alice", Scopes: []string{"repo"}}))
	nf := f.get("token:narrow", "/user/emails")
	if msg, docs, _ := errorOf(t, nf); nf.Status != 404 || msg != "Not Found" ||
		docs != "https://docs.github.com/rest/users/emails#list-email-addresses-for-the-authenticated-user" {
		t.Errorf("no scope: %d %q %q", nf.Status, msg, docs)
	}
	if got := nf.Header.Get("X-Accepted-Oauth-Scopes"); got != "user, user:email" {
		t.Errorf("accepted scopes on the 404: %q", got)
	}
	if r := f.get("token:narrow", "/user/public_emails"); r.Status != 200 || len(r.list(t)) != 1 {
		t.Errorf("public emails with no scope: %d %s", r.Status, r.Raw)
	}
	for _, p := range []string{"/user/emails", "/user/public_emails"} {
		if r := f.get(anon, p); r.Status != 401 {
			t.Errorf("anonymous %s: %d", p, r.Status)
		}
		if r := f.get(appBot, p); r.Status != 403 {
			t.Errorf("the App's bot %s: %d", p, r.Status)
		}
	}
}
