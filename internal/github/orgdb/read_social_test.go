package orgdb_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// testKey is an Ed25519 public key made by ssh-keygen for these tests; its
// private half was thrown away.
const testKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIHr4c8775h63S26ILKeS2LfRK4aD4U3n3fVnOPjOU0Xf x"

func accountLogins(p statedb.Paged[orgdb.Account]) []string {
	out := make([]string, 0, len(p.Items))
	for _, a := range p.Items {
		out = append(out, a.Login)
	}
	return out
}

func TestFollows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	rd := orgdb.NewReader(w.state)
	all := statedb.PageArgs{Size: 100}
	w.do("carol", orgdomain.UserFollowed{Login: "carol", Target: "bob"})
	w.do("alice", orgdomain.UserFollowed{Login: "alice", Target: "bob"})
	w.do("bob", orgdomain.UserFollowed{Login: "bob", Target: "acme"})
	w.do("bob", orgdomain.UserFollowed{Login: "bob", Target: "dave"})
	w.do("dave", orgdomain.UserFollowed{Login: "dave", Target: "bob"})
	w.do("dave", orgdomain.UserUnfollowed{Login: "dave", Target: "bob"})

	if got, err := rd.Followers(ctx, "BOB", all); err != nil || !slices.Equal(accountLogins(got), []string{"carol", "alice"}) || got.Total != 2 {
		t.Errorf("bob's followers, in the order they followed: %v, %v", accountLogins(got), err)
	}
	if got, err := rd.Following(ctx, "bob", all); err != nil || !slices.Equal(accountLogins(got), []string{"dave"}) {
		t.Errorf("bob follows dave; the organisation he follows isn't in the list: %v, %v", accountLogins(got), err)
	}
	if got, err := rd.Followers(ctx, "acme", all); err != nil || !slices.Equal(accountLogins(got), []string{"bob"}) {
		t.Errorf("an organisation's followers: %v, %v", accountLogins(got), err)
	}
	if got, err := rd.Following(ctx, "acme", all); err != nil || len(got.Items) != 0 {
		t.Errorf("an organisation follows no one: %v, %v", accountLogins(got), err)
	}
	if _, err := rd.Followers(ctx, "nobody", all); !errors.Is(err, orgdb.ErrNotFound) {
		t.Errorf("an unknown account: %v", err)
	}
	for _, c := range []struct {
		follower, target string
		want             bool
	}{{"alice", "bob", true}, {"bob", "alice", false}, {"bob", "ACME", true}, {"dave", "bob", false}, {"nobody", "bob", false}} {
		if got, err := rd.Follows(ctx, c.follower, c.target); err != nil || got != c.want {
			t.Errorf("%s follows %s: %v, %v", c.follower, c.target, got, err)
		}
	}
	bob, _ := rd.User(ctx, "bob")
	if followers, following, err := rd.FollowCounts(ctx, bob.ID); err != nil || followers != 2 || following != 1 {
		t.Errorf("bob's counts: %d %d %v; want 2 and 1 (the organisation he follows isn't counted)", followers, following, err)
	}

	page, err := rd.Followers(ctx, "bob", statedb.PageArgs{Size: 1})
	if err != nil || !slices.Equal(accountLogins(page), []string{"carol"}) || !page.HasNext {
		t.Fatalf("first page: %v %+v, %v", accountLogins(page), page.PageInfo, err)
	}
	next, err := rd.Followers(ctx, "bob", statedb.PageArgs{Size: 1, After: page.EndCursor})
	if err != nil || !slices.Equal(accountLogins(next), []string{"alice"}) || next.HasNext {
		t.Errorf("second page: %v %+v, %v", accountLogins(next), next.PageInfo, err)
	}
}

func TestSSHKeysAndSocialAccounts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	rd := orgdb.NewReader(w.state)
	all := statedb.PageArgs{Size: 100}
	before, _ := rd.User(ctx, "bob")
	auth := w.do("bob", orgdomain.SSHKeyAdded{Login: "bob", Use: orgdomain.SSHAuthentication, Title: "laptop", Key: testKey, ReadOnly: true})
	sign := w.do("bob", orgdomain.SSHKeyAdded{Login: "bob", Use: orgdomain.SSHSigning, Title: "signing", Key: testKey})

	keys, err := rd.SSHKeys(ctx, "bob", orgdomain.SSHAuthentication, all)
	if err != nil || len(keys.Items) != 1 {
		t.Fatalf("bob's authentication keys: %+v, %v", keys, err)
	}
	k := keys.Items[0]
	if k.ID != auth.Seq || k.Title != "laptop" || !k.ReadOnly || k.Owner.Login != "bob" || !k.CreatedAt.Equal(auth.At) ||
		string(k.Key) != testKey[:len(testKey)-2] {
		t.Errorf("the key, without its comment: %+v", k)
	}
	if got, err := rd.SSHKeyByID(ctx, sign.Seq, orgdomain.SSHSigning); err != nil || got.Title != "signing" {
		t.Errorf("the signing key by ID: %+v, %v", got, err)
	}
	if _, err := rd.SSHKeyByID(ctx, sign.Seq, orgdomain.SSHAuthentication); !errors.Is(err, orgdb.ErrNotFound) {
		t.Errorf("a signing key isn't an authentication key: %v", err)
	}
	w.do("bob", orgdomain.SSHKeyRemoved{Login: "bob", ID: auth.Seq})
	if got, _ := rd.SSHKeys(ctx, "bob", orgdomain.SSHAuthentication, all); len(got.Items) != 0 {
		t.Errorf("a removed key is gone: %+v", got)
	}

	w.do("bob", orgdomain.SocialAccountAdded{Login: "bob", URLs: []string{"https://x.com/bob"}})
	w.do("bob", orgdomain.SocialAccountAdded{Login: "bob", URLs: []string{"https://bob.example"}})
	got, err := rd.SocialAccounts(ctx, "bob", all)
	want := []orgdb.SocialAccount{{URL: "https://x.com/bob", Provider: orgdomain.SocialTwitter}, {URL: "https://bob.example", Provider: orgdomain.SocialGeneric}}
	if err != nil || !slices.Equal(got.Items, want) {
		t.Errorf("social accounts in the order added, with providers: %+v, %v", got.Items, err)
	}
	if after, _ := rd.User(ctx, "bob"); !after.UpdatedAt.After(before.UpdatedAt) {
		t.Errorf("a social account bumps the user (believed): %v then %v", before.UpdatedAt, after.UpdatedAt)
	}
}

// TestBlockEndsFollowInProjection: a block ends the blocked user's follow
// of the blocker, and leaves the blocker's of them (orgdomain.UserBlocked).
func TestBlockEndsFollowInProjection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	rd := orgdb.NewReader(w.state)
	w.do("dave", orgdomain.UserFollowed{Login: "dave", Target: "bob"})
	w.do("bob", orgdomain.UserFollowed{Login: "bob", Target: "dave"})
	w.do("bob", orgdomain.UserBlocked{Blocker: "bob", User: "dave"})
	for _, c := range []struct {
		follower, target string
		want             bool
	}{{"dave", "bob", false}, {"bob", "dave", true}} {
		if got, err := rd.Follows(ctx, c.follower, c.target); err != nil || got != c.want {
			t.Errorf("%s follows %s after bob blocked dave: %v, %v", c.follower, c.target, got, err)
		}
	}
}
