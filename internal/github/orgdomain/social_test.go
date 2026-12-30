package orgdomain_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// testKey and otherKey are Ed25519 public keys made by ssh-keygen for these
// tests, with their comments; their private halves were thrown away.
const (
	testKey     = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIHr4c8775h63S26ILKeS2LfRK4aD4U3n3fVnOPjOU0Xf x"
	testKeySHA  = "SHA256:dB2rxQSMejacW5qkgef93vkYwr9r9oQe8GneHeRv/KI" // ssh-keygen -lf -E sha256
	otherKey    = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAWuPHGIA9JKBsTH+5IGN/bioNxQJiQVFBhVYFizsGqL alice@laptop"
	testRSA     = "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABAQCs8BLAdxU5UohUya88zejHqtALKpYNJB1LbJj2rtFAI2aXXOQKWAWTLHt66vtt/CMxn96T8nBCe9D0s4ghoQG1gA9ycDqiNKMPWo0e4C/96bXhNPAWrjmtXzRHiFN6UtDXN+eiLoIR6S82qP99cQ1GI9wpySYhVU3dMw/TqzjlWbtmp80cMAkZMya7zK8jWBhDiwDq2eQKE5CXG34xG0glqJ84x2HlUlbYWlHB9hwNj9WnL7+X4m8xp9mevrxr2n+xE5rQWzHw2lfys+/w/kQyJ9jpnhc/G5tHEa0SzVBkwAvWpO7DLZu+hXQSdpenq0W2mYbGPnz1GZ3vg3TfVNW5 bob@desk"
	testRSASHA  = "SHA256:9cu0GTgjqbukt49vdnnCcUBfcY2YeEpfbXNgVFPpouE"
	notAnEd     = "ssh-ed25519 AAAAB3NzaC1yc2EAAAADAQABAAABAQCs8BLAdxU5UohUya88zejHqtALKpYNJB1LbJj2rtFAI2aXXOQKWAWTLHt66vtt/CMxn96T8nBCe9D0s4ghoQG1gA9ycDqiNKMPWo0e4C/96bXhNPAWrjmtXzRHiFN6UtDXN+eiLoIR6S82qP99cQ1GI9wpySYhVU3dMw/TqzjlWbtmp80cMAkZMya7zK8jWBhDiwDq2eQKE5CXG34xG0glqJ84x2HlUlbYWlHB9hwNj9WnL7+X4m8xp9mevrxr2n+xE5rQWzHw2lfys+/w/kQyJ9jpnhc/G5tHEa0SzVBkwAvWpO7DLZu+hXQSdpenq0W2mYbGPnz1GZ3vg3TfVNW5"
	dsaKeyStart = "ssh-dss AAAAB3NzaC1kc3MAAACBAP"
)

func TestSSHKeysParseAndFingerprintAsSSHKeygen(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ text, want, sha string }{
		{testKey, testKey[:len(testKey)-2], testKeySHA},
		{testRSA, testRSA[:len(testRSA)-len(" bob@desk")], testRSASHA},
		{"  " + testKey[:len(testKey)-2] + "  ", testKey[:len(testKey)-2], testKeySHA},
	} {
		k, err := orgdomain.ParseSSHKey(tt.text)
		if err != nil {
			t.Fatalf("%q: %v", tt.text, err)
		}
		if string(k) != tt.want || k.Fingerprint() != tt.sha {
			t.Errorf("%q: %q %q, want %q %q", tt.text, k, k.Fingerprint(), tt.want, tt.sha)
		}
	}
	for _, bad := range []string{"", "ssh-ed25519", notAnEd, dsaKeyStart + " c", "ssh-ed25519 !!!!", "ssh-ed25519 AAAA"} {
		if _, err := orgdomain.ParseSSHKey(bad); !errors.Is(err, write.ErrInvalid) {
			t.Errorf("%q: %v, want ErrInvalid", bad, err)
		}
	}
}

func TestSocialProviders(t *testing.T) {
	t.Parallel()
	for url, want := range map[string]orgdomain.SocialProvider{
		"https://twitter.com/octocat":            orgdomain.SocialTwitter,
		"https://x.com/octocat":                  orgdomain.SocialTwitter,
		"https://www.linkedin.com/in/octocat/":   orgdomain.SocialLinkedIn,
		"https://m.facebook.com/octocat":         orgdomain.SocialFacebook,
		"https://www.youtube.com/@octocat":       orgdomain.SocialYouTube,
		"https://bsky.app/profile/octocat.bsky":  orgdomain.SocialBluesky,
		"https://www.npmjs.com/~octocat":         orgdomain.SocialNPM,
		"https://mastodon.social/@octocat":       orgdomain.SocialMastodon,
		"https://hachyderm.io/@octocat/":         orgdomain.SocialMastodon,
		"https://example.com/@octocat/posts":     orgdomain.SocialGeneric,
		"https://octocat.example":                orgdomain.SocialGeneric,
		"https://www.reddit.com/user/octocat":    orgdomain.SocialReddit,
		"https://www.twitch.tv/octocat":          orgdomain.SocialTwitch,
		"https://www.instagram.com/octocat":      orgdomain.SocialInstagram,
		"https://www.threads.net/@octocat":       orgdomain.SocialThreads,
		"http://notreally.twitter.com.example/x": orgdomain.SocialGeneric,
	} {
		if got := orgdomain.SocialProviderOf(url); got != want {
			t.Errorf("%s: %s, want %s", url, got, want)
		}
	}
}

func socialRejections() []rejection {
	return []rejection{
		{"only you follow", "alice", orgdomain.UserFollowed{Login: "bob", Target: "carol"}, write.ErrNotAllowed},
		{"follow someone who exists", "bob", orgdomain.UserFollowed{Login: "bob", Target: "nobody"}, write.ErrReference},
		{"don't follow yourself", "bob", orgdomain.UserFollowed{Login: "bob", Target: "BOB"}, write.ErrInvalid},
		{"a bot isn't followed", "bob", orgdomain.UserFollowed{Login: "bob", Target: "builder[bot]"}, write.ErrReference},
		{"an org doesn't follow", "alice", orgdomain.UserFollowed{Login: "acme", Target: "bob"}, write.ErrReference},
		{"unfollow whom you follow", "bob", orgdomain.UserUnfollowed{Login: "bob", Target: "carol"}, write.ErrReference},
		{"only you add your keys", "alice", orgdomain.SSHKeyAdded{Login: "bob", Use: orgdomain.SSHAuthentication, Title: "t", Key: testKey}, write.ErrNotAllowed},
		{"a key has a use", "bob", orgdomain.SSHKeyAdded{Login: "bob", Use: "deploy", Title: "t", Key: testKey}, write.ErrInvalid},
		{"a key has a title", "bob", orgdomain.SSHKeyAdded{Login: "bob", Use: orgdomain.SSHAuthentication, Key: testKey}, write.ErrInvalid},
		{"a signing key has no read_only", "bob", orgdomain.SSHKeyAdded{Login: "bob", Use: orgdomain.SSHSigning, Title: "t", Key: testKey, ReadOnly: true}, write.ErrInvalid},
		{"a key is a key", "bob", orgdomain.SSHKeyAdded{Login: "bob", Use: orgdomain.SSHAuthentication, Title: "t", Key: notAnEd}, write.ErrInvalid},
		{"remove a key you have", "bob", orgdomain.SSHKeyRemoved{Login: "bob", ID: 1}, write.ErrReference},
		{"only you link your accounts", "alice", orgdomain.SocialAccountAdded{Login: "bob", URLs: []string{"https://x.com/bob"}}, write.ErrNotAllowed},
		{"a social account is a web URL", "bob", orgdomain.SocialAccountAdded{Login: "bob", URLs: []string{"x.com/bob"}}, write.ErrInvalid},
		{"a social account is http or https", "bob", orgdomain.SocialAccountAdded{Login: "bob", URLs: []string{"ftp://x.com/bob"}}, write.ErrInvalid},
		{"remove an account you link", "bob", orgdomain.SocialAccountRemoved{Login: "bob", URLs: []string{"https://x.com/bob"}}, write.ErrReference},
	}
}

func TestRejectedSocialEvents(t *testing.T) {
	t.Parallel()
	for _, r := range socialRejections() {
		w := base(t)
		if err := w.try(r.actor, r.p); !errors.Is(err, r.want) {
			t.Errorf("%s: got %v, want %v", r.name, err, r.want)
		}
	}
}

func TestSocialRules(t *testing.T) {
	t.Parallel()
	w := base(t)
	w.do("bob", orgdomain.UserFollowed{Login: "bob", Target: "acme"})
	if err := w.try("bob", orgdomain.UserFollowed{Login: "bob", Target: "ACME"}); !errors.Is(err, write.ErrExists) {
		t.Errorf("following twice: %v", err)
	}
	add := w.do("bob", orgdomain.SSHKeyAdded{Login: "bob", Use: orgdomain.SSHAuthentication, Title: "laptop", Key: testKey})
	if err := w.try("carol", orgdomain.SSHKeyAdded{Login: "carol", Use: orgdomain.SSHAuthentication, Title: "mine", Key: testKey}); !errors.Is(err, write.ErrExists) {
		t.Errorf("a key in use on another account: %v", err)
	}
	// The same key may sign as well as authenticate.
	w.do("bob", orgdomain.SSHKeyAdded{Login: "bob", Use: orgdomain.SSHSigning, Title: "signing", Key: testKey})
	if err := w.try("carol", orgdomain.SSHKeyRemoved{Login: "carol", ID: add.Seq}); !errors.Is(err, write.ErrReference) {
		t.Errorf("removing another's key: %v", err)
	}
	w.do("bob", orgdomain.SSHKeyRemoved{Login: "bob", ID: add.Seq})
	w.do("carol", orgdomain.SSHKeyAdded{Login: "carol", Use: orgdomain.SSHAuthentication, Title: "mine", Key: otherKey + " " + "different comment"})
	w.do("bob", orgdomain.SSHKeyAdded{Login: "bob", Use: orgdomain.SSHAuthentication, Title: "laptop again", Key: testKey})

	for _, u := range []string{"https://x.com/bob", "https://github.blog", "https://mastodon.social/@bob", "https://bsky.app/profile/bob"} {
		w.do("bob", orgdomain.SocialAccountAdded{Login: "bob", URLs: []string{u}})
	}
	if err := w.try("bob", orgdomain.SocialAccountAdded{Login: "bob", URLs: []string{"https://X.com/bob"}}); !errors.Is(err, write.ErrExists) {
		t.Errorf("the same account twice: %v", err)
	}
	if err := w.try("bob", orgdomain.SocialAccountAdded{Login: "bob", URLs: []string{"https://reddit.com/u/bob"}}); !errors.Is(err, write.ErrInvalid) {
		t.Errorf("a fifth account: %v", err)
	}
	w.do("bob", orgdomain.SocialAccountRemoved{Login: "bob", URLs: []string{"https://github.blog"}})
	w.do("bob", orgdomain.SocialAccountAdded{Login: "bob", URLs: []string{"https://reddit.com/u/bob"}})
}

// TestBlockEndsFollows: a block ends the blocked user's follow of the
// blocker and refuses it again, while the blocker's follow of them stays
// (card 078's blocks, believed from GitHub's docs).
func TestBlockEndsFollows(t *testing.T) {
	t.Parallel()
	w := base(t)
	refused := refuser(t, w)
	w.do("bob", orgdomain.UserFollowed{Login: "bob", Target: "dave"})
	w.do("dave", orgdomain.UserFollowed{Login: "dave", Target: "bob"})
	w.do("dave", orgdomain.UserFollowed{Login: "dave", Target: "acme"})
	w.do("bob", orgdomain.UserBlocked{Blocker: "bob", User: "dave"})
	if err := w.try("dave", orgdomain.UserUnfollowed{Login: "dave", Target: "bob"}); !errors.Is(err, write.ErrReference) {
		t.Errorf("dave still follows bob after bob blocked him: %v", err)
	}
	refused("dave", orgdomain.UserFollowed{Login: "dave", Target: "bob"}, orgdomain.ErrBlocked, "following a user who blocked you")
	w.do("bob", orgdomain.UserUnfollowed{Login: "bob", Target: "dave"}) // the blocker's own follow stays
	w.do("alice", orgdomain.UserBlocked{Blocker: "acme", User: "dave"})
	refused("dave", orgdomain.UserFollowed{Login: "dave", Target: "acme"}, orgdomain.ErrBlocked, "following an organisation that blocked you")
	w.do("bob", orgdomain.UserUnblocked{Blocker: "bob", User: "dave"})
	w.do("dave", orgdomain.UserFollowed{Login: "dave", Target: "bob"})
}
