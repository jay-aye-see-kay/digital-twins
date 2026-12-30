package rest

import (
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// newKey is an Ed25519 public key made by ssh-keygen for these tests; its
// private half was thrown away. It is on no base-world account.
const newKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIHr4c8775h63S26ILKeS2LfRK4aD4U3n3fVnOPjOU0Xf erin@new"

// spareKey is another, never added: the domain refuses a key in use before
// one without a title, so the title's refusal needs a fresh key.
const spareKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIP9JaE0L35Ch4As+bO7JGsRIhVBIGQsulBRP5nJGBm37 erin@spare"

// TestProfileUpdate: PATCH /user appends what differs and answers the
// profile as GET /user shows it (card 080).
func TestProfileUpdate(t *testing.T) {
	f := newBase(t)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPatch, world.Alice, "/user", `{"name":"Alice A.","bio":"","hireable":false,"twitter_username":null,"company":"Acme","email":"alice@home.test"}`)
	}, twintest.Want{Actor: world.Alice, Payload: orgdomain.UserProfileChanged{
		Login: world.Alice, Name: new("Alice A."), Bio: new(""), Hireable: new(false), TwitterUsername: new(""), Email: new("alice@home.test"),
	}})
	wantStatus(t, r, http.StatusOK, "")
	body := r.object(t)
	if body["name"] != "Alice A." || body["bio"] != nil || body["hireable"] != false || body["twitter_username"] != nil || body["email"] != "alice@home.test" {
		t.Errorf("the profile as written: %s", r.Raw)
	}
	// GET /user's private-user but notification_email, which only the read
	// has (captured: org-writes profile-1 002 and 003).
	got := f.get(world.Alice, "/user")
	read := got.object(t)
	if _, ok := read["notification_email"]; !ok {
		t.Errorf("GET /user has no notification_email: %s", got.Raw)
	}
	delete(read, "notification_email")
	if !reflect.DeepEqual(read, body) || body["user_view_type"] != "private" {
		t.Errorf("GET /user after the write:\n%s\nPATCH answered:\n%s", got.Raw, r.Raw)
	}
	// The same again, or nothing, appends nothing.
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Alice, "/user", `{"name":"Alice A.","company":"Acme"}`) })
	wantStatus(t, r, http.StatusOK, "")
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Alice, "/user", "") })
	wantStatus(t, r, http.StatusOK, "")

	f.append(eventlog.By("frank", orgdomain.TokenIssued{Token: "frank-repo", Login: "frank", Scopes: []string{"repo"}}))
	for _, c := range []struct {
		name, login, body string
		status            int
		message           string
	}{
		{"anonymous", "", `{"name":"x"}`, http.StatusUnauthorized, "Requires authentication"},
		{"the App's bot", world.AppBot, `{"name":"x"}`, http.StatusForbidden, "Resource not accessible by integration"},
		{"a token without user", "token:frank-repo", `{"name":"x"}`, http.StatusNotFound, "Not Found"},
		{"an unverified address", "frank", `{"email":"frank@old.test"}`, http.StatusUnprocessableEntity, "Validation Failed"},
		{"someone else's address", "frank", `{"email":"alice@acme.test"}`, http.StatusUnprocessableEntity, "Validation Failed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPatch, c.login, "/user", c.body) })
			wantStatus(t, r, c.status, c.message)
		})
	}
}

// TestEmailVisibilityWrite: PATCH /user/email/visibility sets the primary
// address's and answers the addresses.
func TestEmailVisibilityWrite(t *testing.T) {
	f := newBase(t)
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Bob, "/user/email/visibility", `{"visibility":"public"}`) },
		twintest.Want{Actor: world.Bob, Payload: orgdomain.UserEmailVisibilitySet{Login: world.Bob, Visibility: orgdomain.EmailPublic}})
	wantStatus(t, r, http.StatusOK, "")
	// No noreply address is listed (captured: org-writes profile-1).
	if got := r.list(t); len(got) != 1 || got[0]["email"] != "bob@acme.test" || got[0]["visibility"] != "public" {
		t.Errorf("the addresses: %s", r.Raw)
	}
	if got := f.get(world.Bob, "/user/emails"); got.Raw != r.Raw {
		t.Errorf("GET /user/emails: %s", got.Raw)
	}
	if got := f.get(world.Bob, "/user/public_emails"); !strings.Contains(got.Raw, "bob@acme.test") {
		t.Errorf("a public primary is a public email: %s", got.Raw)
	}
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Bob, "/user/email/visibility", `{"visibility":"public"}`) })
	wantStatus(t, r, http.StatusOK, "")
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPatch, "dave", "/user/email/visibility", `{"visibility":"public"}`) })
	wantStatus(t, r, http.StatusUnprocessableEntity, "Validation Failed")
}

// TestKeyWrites: keys added and deleted, for authentication and signing,
// with the key scopes; a key in use, a malformed one and one without a
// title are refused (card 080).
func TestKeyWrites(t *testing.T) {
	f := newBase(t)
	f.append(eventlog.By("erin", orgdomain.TokenIssued{Token: "erin-keys", Login: "erin", Scopes: []string{"admin:public_key", "admin:ssh_signing_key"}}),
		eventlog.By("erin", orgdomain.TokenIssued{Token: "erin-write", Login: "erin", Scopes: []string{"write:public_key", "write:ssh_signing_key"}}))
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, "token:erin-write", "/user/keys", `{"title":"New laptop","key":"`+newKey+`"}`)
	},
		twintest.Want{Actor: "erin", Payload: orgdomain.SSHKeyAdded{Login: "erin", Use: orgdomain.SSHAuthentication, Title: "New laptop", Key: newKey}})
	wantStatus(t, r, http.StatusCreated, "")
	key := r.object(t)
	id := fmt.Sprint(key["id"])
	if key["key"] != strings.TrimSuffix(newKey, " erin@new") || key["title"] != "New laptop" || r.Header.Get("Location") != key["url"] {
		t.Errorf("the key: %s, Location %q", r.Raw, r.Header.Get("Location"))
	}
	if got := f.get("token:erin-keys", "/user/keys/"+id); got.Raw != r.Raw {
		t.Errorf("read back: %s", got.Raw)
	}
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, "token:erin-write", "/user/ssh_signing_keys", `{"title":"Signing","key":"`+newKey+`"}`)
	},
		twintest.Want{Actor: "erin", Payload: orgdomain.SSHKeyAdded{Login: "erin", Use: orgdomain.SSHSigning, Title: "Signing", Key: newKey}})
	wantStatus(t, r, http.StatusCreated, "")
	signing := fmt.Sprint(r.object(t)["id"])

	for _, c := range []struct {
		name, login, method, path, body string
		status                          int
		message                         string
	}{
		{"a token without the key scope", "erin", http.MethodPost, "/user/keys", `{"title":"t","key":"` + newKey + `"}`, http.StatusNotFound, "Not Found"},
		{"a key in use", "token:erin-write", http.MethodPost, "/user/keys", `{"title":"t","key":"` + newKey + `"}`, http.StatusUnprocessableEntity, "Validation Failed"},
		{"a key on another account", "token:erin-write", http.MethodPost, "/user/keys", `{"title":"t","key":"` + aliceLaptop + `"}`, http.StatusUnprocessableEntity, "Validation Failed"},
		{"not a key", "token:erin-write", http.MethodPost, "/user/keys", `{"title":"t","key":"hello"}`, http.StatusUnprocessableEntity, "Validation Failed"},
		{"a DSA key", "token:erin-write", http.MethodPost, "/user/ssh_signing_keys", `{"title":"t","key":"ssh-dss AAAAB3NzaC1kc3MAAACBAP"}`, http.StatusUnprocessableEntity, "Validation Failed"},
		{"no title", "token:erin-write", http.MethodPost, "/user/keys", `{"key":"` + spareKey + `"}`, http.StatusNotImplemented, ""},
		{"deleting needs the admin scope", "token:erin-write", http.MethodDelete, "/user/keys/" + id, "", http.StatusNotFound, "Not Found"},
		{"deleting another's key", "token:erin-keys", http.MethodDelete, "/user/keys/1", "", http.StatusNotFound, "Not Found"},
		{"a signing key isn't an authentication key", "token:erin-keys", http.MethodDelete, "/user/keys/" + signing, "", http.StatusNotFound, "Not Found"},
	} {
		t.Run(c.name, func(t *testing.T) {
			twintest.WantNothingAppended(t, f.tw, func() { r = f.send(c.method, c.login, c.path, c.body) })
			wantStatus(t, r, c.status, c.message)
		})
	}
	if errs := r.object(t)["errors"]; errs != nil {
		t.Errorf("a 404 has no errors: %v", errs)
	}
	r = f.send(http.MethodPost, "token:erin-write", "/user/keys", `{"title":"t","key":"hello"}`)
	if !strings.Contains(r.Raw, `"errors":[{"resource":"PublicKey","code":"custom","field":"key","message":"`+msgKeyInvalid+`"}]`) {
		t.Errorf("the invalid key's 422: %s", r.Raw)
	}

	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, "token:erin-keys", "/user/keys/"+id, "") },
		twintest.Want{Actor: "erin", Payload: orgdomain.SSHKeyRemoved{Login: "erin", ID: mustInt(t, id)}})
	wantStatus(t, r, http.StatusNoContent, "")
	wantStatus(t, f.get("token:erin-keys", "/user/keys/"+id), http.StatusNotFound, "Not Found")
	wantStatus(t, f.send(http.MethodDelete, "token:erin-keys", "/user/ssh_signing_keys/"+signing, ""), http.StatusNoContent, "")
	if got := f.get("", "/users/erin/ssh_signing_keys"); got.Raw != "[]" {
		t.Errorf("erin's signing keys: %s", got.Raw)
	}
}

// TestSocialAccountWrites: several added at once, in order, with their
// providers, and removed at once; the limit and a duplicate are refused,
// and adding only linked ones or removing only unlinked ones changes
// nothing but is answered (card 080; captured: org-writes profile-1 022 and
// 024).
func TestSocialAccountWrites(t *testing.T) {
	f := newBase(t)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, "erin", "/user/social_accounts", `{"account_urls":["https://x.com/erin","https://erin.example"]}`)
	}, twintest.Want{Actor: "erin", Payload: orgdomain.SocialAccountAdded{Login: "erin", URLs: []string{"https://x.com/erin", "https://erin.example"}}})
	wantStatus(t, r, http.StatusCreated, "")
	const want = `[{"provider":"twitter","url":"https://x.com/erin"},{"provider":"generic","url":"https://erin.example"}]`
	if r.Raw != want {
		t.Errorf("the accounts added: %s", r.Raw)
	}
	if got := f.get("erin", "/user/social_accounts"); got.Raw != want {
		t.Errorf("read back: %s", got.Raw)
	}
	for _, c := range []struct {
		name, method, body string
	}{
		{"one twice", http.MethodPost, `{"account_urls":["https://bsky.app/profile/erin","https://bsky.app/profile/erin"]}`},
		{"too many", http.MethodPost, `{"account_urls":["https://bsky.app/profile/erin","https://twitch.tv/erin","https://reddit.com/u/erin"]}`},
		{"not a web URL", http.MethodPost, `{"account_urls":["erin"]}`},
		{"none", http.MethodPost, `{"account_urls":[]}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			twintest.WantNothingAppended(t, f.tw, func() { r = f.send(c.method, "erin", "/user/social_accounts", c.body) })
			wantStatus(t, r, http.StatusUnprocessableEntity, "Validation Failed")
		})
	}
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, "erin", "/user/social_accounts", `{"account_urls":["https://X.com/erin"]}`)
	})
	wantStatus(t, r, http.StatusCreated, "")
	if r.Raw != `[{"provider":"twitter","url":"https://X.com/erin"}]` {
		t.Errorf("one linked already is answered as sent: %s", r.Raw)
	}
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.send(http.MethodDelete, "erin", "/user/social_accounts", `{"account_urls":["https://twitch.tv/erin"]}`)
	})
	wantStatus(t, r, http.StatusNoContent, "")
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodDelete, "erin", "/user/social_accounts", `{"account_urls":["https://X.com/erin","https://twitch.tv/erin"]}`)
	}, twintest.Want{Actor: "erin", Payload: orgdomain.SocialAccountRemoved{Login: "erin", URLs: []string{"https://X.com/erin"}}})
	wantStatus(t, r, http.StatusNoContent, "")
	if got := f.get("", "/users/erin/social_accounts"); got.Raw != `[{"provider":"generic","url":"https://erin.example"}]` {
		t.Errorf("after the removal: %s", got.Raw)
	}
}

func mustInt(t *testing.T, s string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return n
}
