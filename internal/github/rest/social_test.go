package rest

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// The base world's follows, keys and social accounts (internal/world,
// tellSocial): bob, erin and frank follow alice; alice follows bob and owen;
// dana follows acme; tom followed alice and stopped; mia follows frank.

func TestFollowLists(t *testing.T) { // GET /users/{u}/followers, /following and /user/...
	f := readBase(t)
	for _, v := range []string{anon, erin, appBot} {
		if got := logins(t, f.get(v, "/users/alice/followers"), "login"); !slices.Equal(got, []string{"bob", "erin", "frank"}) {
			t.Errorf("%q: alice's followers, in the order they followed: %v", v, got)
		}
		if got := logins(t, f.get(v, "/users/alice/following"), "login"); !slices.Equal(got, []string{"bob", "owen"}) {
			t.Errorf("%q: whom alice follows: %v", v, got)
		}
	}
	if got := logins(t, f.get(anon, "/users/acme/followers"), "login"); !slices.Equal(got, []string{"dana"}) {
		t.Errorf("an organisation's followers: %v", got)
	}
	if got := logins(t, f.get(anon, "/users/dana/following"), "login"); len(got) != 0 {
		t.Errorf("an organisation followed isn't a user followed: %v", got)
	}
	if r := f.get(anon, "/users/nobody/followers"); r.Status != 404 {
		t.Errorf("an unknown user: %d", r.Status)
	}
	if got := logins(t, f.get(alice, "/user/followers"), "login"); !slices.Equal(got, []string{"bob", "erin", "frank"}) {
		t.Errorf("the viewer's followers: %v", got)
	}
	if got := logins(t, f.get(alice, "/user/following"), "login"); !slices.Equal(got, []string{"bob", "owen"}) {
		t.Errorf("whom the viewer follows: %v", got)
	}
	page := f.get(anon, "/users/alice/followers?per_page=1&page=2")
	if got := logins(t, page, "login"); !slices.Equal(got, []string{"erin"}) || !strings.Contains(page.Header.Get("Link"), `rel="last"`) {
		t.Errorf("page 2: %v %s", got, page.Header.Get("Link"))
	}
	for _, p := range []string{"/user/followers", "/user/following", "/user/following/alice", "/user/social_accounts", "/user/keys"} {
		if r := f.get(anon, p); r.Status != 401 {
			t.Errorf("anonymous %s: %d", p, r.Status)
		}
		if r := f.get(appBot, p); r.Status != 403 {
			t.Errorf("the App's bot %s: %d", p, r.Status)
		}
	}
	// The counts on the profile.
	a := f.get(anon, "/users/alice").object(t)
	if a["followers"] != 3.0 || a["following"] != 2.0 {
		t.Errorf("alice's counts: %v %v", a["followers"], a["following"])
	}
	if o := f.get(anon, "/orgs/acme").object(t); o["followers"] != 1.0 || o["following"] != 0.0 {
		t.Errorf("acme's counts: %v %v", o["followers"], o["following"])
	}
	if d := f.get(anon, "/users/dana").object(t); d["following"] != 0.0 {
		t.Errorf("dana follows only an organisation: %v", d["following"])
	}
}

func TestFollowChecks(t *testing.T) { // GET /user/following/{u} and /users/{u}/following/{t}
	f := readBase(t)
	statuses(t, f, "/users/bob/following/alice", map[string]int{anon: 204, erin: 204, appBot: 204})
	statuses(t, f, "/users/tom/following/alice", map[string]int{anon: 404})
	statuses(t, f, "/users/alice/following/erin", map[string]int{anon: 404})
	statuses(t, f, "/users/nobody/following/alice", map[string]int{anon: 404})
	statuses(t, f, "/user/following/bob", map[string]int{alice: 204, erin: 404})
	statuses(t, f, "/user/following/acme", map[string]int{dana: 204, alice: 404})
	statuses(t, f, "/user/following/nobody", map[string]int{alice: 404})
	// The 404s name the operation (captured: org-users 175 and 369).
	r := f.get(anon, "/users/alice/following/erin")
	if msg, docs, _ := errorOf(t, r); msg != "Not Found" || docs != "https://docs.github.com/rest/users/followers#check-if-a-user-follows-another-user" {
		t.Errorf("the check's 404: %q %q", msg, docs)
	}
	r = f.get(erin, "/user/following/bob")
	if msg, docs, _ := errorOf(t, r); msg != "Not Found" || docs != "https://docs.github.com/rest/users/followers#check-if-a-person-is-followed-by-the-authenticated-user" {
		t.Errorf("the viewer check's 404: %q %q", msg, docs)
	}
	if got := r.Header.Get("X-Accepted-Oauth-Scopes"); got != "" || r.Header.Values("X-Accepted-Oauth-Scopes") == nil {
		t.Errorf("accepted scopes on the 404: %q", got)
	}
}

const aliceLaptop = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAWuPHGIA9JKBsTH+5IGN/bioNxQJiQVFBhVYFizsGqL"

func TestKeys(t *testing.T) { // the key reads, public and the viewer's
	f := newBase(t)
	// Anyone sees a user's authentication keys: ID, key, created_at and a null
	// last_used, without the title.
	pub := f.get(anon, "/users/alice/keys").list(t)
	if len(pub) != 1 || pub[0]["key"] != aliceLaptop || len(pub[0]) != 4 || pub[0]["last_used"] != nil || pub[0]["created_at"] == nil {
		t.Fatalf("alice's public keys: %v", pub)
	}
	id := jsonNumber(pub[0]["id"])
	if got := f.get(anon, "/users/frank/keys").list(t); len(got) != 1 || !strings.HasPrefix(fmt.Sprint(got[0]["key"]), "ecdsa-sha2-nistp256 ") {
		t.Errorf("frank's one key left: %v", got)
	}
	sign := f.get(anon, "/users/alice/ssh_signing_keys").list(t)
	if len(sign) != 1 || sign[0]["title"] != "Signing" || sign[0]["created_at"] == nil {
		t.Errorf("alice's signing keys: %v", sign)
	}
	if got := f.get(anon, "/users/acme/keys").list(t); len(got) != 0 {
		t.Errorf("an organisation has no keys: %v", got)
	}

	// The viewer's own need the scope: a 404 naming them without it
	// (captured: every persona).
	for _, c := range []struct{ path, accepted string }{
		{"/user/keys", "admin:public_key, read:public_key, write:public_key"},
		{"/user/keys/" + id, "admin:public_key, read:public_key, write:public_key"},
		{"/user/ssh_signing_keys", "admin:ssh_signing_key, read:ssh_signing_key, write:ssh_signing_key"},
		{"/user/ssh_signing_keys/" + jsonNumber(sign[0]["id"]), ""},
	} {
		r := f.get(alice, c.path)
		if _, docs, _ := errorOf(t, r); r.Status != 404 || !strings.HasPrefix(docs, "https://docs.github.com/rest/users/") {
			t.Errorf("%s without the scope: %d %q", c.path, r.Status, docs)
		}
		if got := r.Header.Get("X-Accepted-Oauth-Scopes"); got != c.accepted {
			t.Errorf("%s accepted scopes: %q", c.path, got)
		}
	}
	f.append(eventlog.By("alice", orgdomain.TokenIssued{Token: "keys", Login: "alice", Scopes: []string{"read:public_key", "write:ssh_signing_key"}}))
	own := f.get("token:keys", "/user/keys")
	keys := own.list(t)
	want := map[string]any{
		"key": aliceLaptop, "id": pub[0]["id"], "url": "http://twin.test/user/keys/" + id, "title": "Laptop",
		"created_at": keys[0]["created_at"], "verified": true, "read_only": false, "last_used": nil,
	}
	if own.Status != 200 || len(keys) != 1 || !reflect.DeepEqual(keys[0], want) {
		t.Errorf("alice's own keys: %d %v", own.Status, keys)
	}
	if got := f.get("token:keys", "/user/keys/"+id).object(t); !reflect.DeepEqual(got, want) {
		t.Errorf("alice's key by ID: %v", got)
	}
	bobKey := jsonNumber(f.get(anon, "/users/bob/keys").list(t)[0]["id"])
	for _, p := range []string{"/user/keys/" + bobKey, "/user/keys/1", "/user/keys/" + jsonNumber(sign[0]["id"])} {
		if r := f.get("token:keys", p); r.Status != 404 {
			t.Errorf("%s: another's key, no key, a signing key: %d", p, r.Status)
		}
	}
	if got := f.get("token:keys", "/user/ssh_signing_keys").list(t); !reflect.DeepEqual(got, sign) {
		t.Errorf("alice's own signing keys are the public ones: %v", got)
	}
	if got := f.get("token:keys", "/user/ssh_signing_keys/"+jsonNumber(sign[0]["id"])).object(t); !reflect.DeepEqual(got, sign[0]) {
		t.Errorf("alice's signing key by ID: %v", got)
	}
}

func TestSocialAccounts(t *testing.T) { // GET /users/{u}/social_accounts and /user/social_accounts
	f := newBase(t)
	want := []map[string]any{
		{"provider": "twitter", "url": "https://x.com/alice_author"},
		{"provider": "linkedin", "url": "https://www.linkedin.com/in/alice-author"},
		{"provider": "mastodon", "url": "https://hachyderm.io/@alice"},
	}
	for _, v := range []string{anon, erin} {
		if got := f.get(v, "/users/alice/social_accounts").list(t); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: alice's social accounts: %v", v, got)
		}
	}
	// No scope needed (captured: every persona's token).
	if got := f.get(alice, "/user/social_accounts").list(t); !reflect.DeepEqual(got, want) {
		t.Errorf("the viewer's: %v", got)
	}
	if got := f.get(anon, "/users/frank/social_accounts").list(t); len(got) != 1 || got[0]["provider"] != "bluesky" {
		t.Errorf("frank's, after taking one down: %v", got)
	}
	if got := f.get(anon, "/users/bob/social_accounts").list(t); len(got) != 1 || got[0]["provider"] != "generic" {
		t.Errorf("bob's blog: %v", got)
	}
	if r := f.get(anon, "/users/nobody/social_accounts"); r.Status != 404 {
		t.Errorf("an unknown user: %d", r.Status)
	}
}
