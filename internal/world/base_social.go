package world

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// The base world's SSH public keys, made by ssh-keygen for the twin; their
// private halves were thrown away. Each line is as a user pastes it, with
// its comment, which GitHub drops.
const (
	aliceLaptopKey  = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAWuPHGIA9JKBsTH+5IGN/bioNxQJiQVFBhVYFizsGqL alice@laptop"
	aliceSigningKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAINMOAZfuGFsdEMk89oaQSvU5bBxETJvJZkj6qK3CStI0 alice-signing"
	bobDeskKey      = "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABAQCs8BLAdxU5UohUya88zejHqtALKpYNJB1LbJj2rtFAI2aXXOQKWAWTLHt66vtt/CMxn96T8nBCe9D0s4ghoQG1gA9ycDqiNKMPWo0e4C/96bXhNPAWrjmtXzRHiFN6UtDXN+eiLoIR6S82qP99cQ1GI9wpySYhVU3dMw/TqzjlWbtmp80cMAkZMya7zK8jWBhDiwDq2eQKE5CXG34xG0glqJ84x2HlUlbYWlHB9hwNj9WnL7+X4m8xp9mevrxr2n+xE5rQWzHw2lfys+/w/kQyJ9jpnhc/G5tHEa0SzVBkwAvWpO7DLZu+hXQSdpenq0W2mYbGPnz1GZ3vg3TfVNW5 bob@desk"
	frankForkKey    = "ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTYAAAAIbmlzdHAyNTYAAABBBFTca5QVlSBK5Lv6kUvrlEG4oRDrCCtbPmNBiuUi6+0m3Hl/yhKh2f+/jAfRGicjHh0yLxSeoVvjaws0xotwin0= frank@fork"
	frankOldKey     = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIHr4c8775h63S26ILKeS2LfRK4aD4U3n3fVnOPjOU0Xf frank@old"
)

// tellSocial gives the base world follows, SSH keys and social accounts
// (card 068), so the APIs have lists to agree on: alice is followed by bob,
// erin and frank and follows bob and owen; dana follows acme; tom followed
// alice and stopped. Alice has a laptop key and signs with another, bob has
// an RSA key, and frank one key after deleting an old one. Alice links
// three social accounts (X, LinkedIn, Mastodon), bob his blog, and frank
// Bluesky after taking down Twitter. Told last, after the profiles and the
// teams, so the IDs of everything before stay put.
func tellSocial(w *story.World) {
	alice, bob, frank := w.Existing(Alice), w.Existing(Bob), w.Existing(Frank)
	bob.Follow(Alice)
	w.Existing(Erin).Follow(Alice)
	frank.Follow(Alice)
	alice.Follow(Bob).Follow(Owner)
	w.Existing(Dana).Follow(Org)
	w.Existing(Tom).Follow(Alice).Unfollow(Alice)
	w.Existing(Mia).Follow(Frank)

	alice.SSHKey(orgdomain.SSHAuthentication, "Laptop", aliceLaptopKey)
	alice.SSHKey(orgdomain.SSHSigning, "Signing", aliceSigningKey)
	bob.SSHKey(orgdomain.SSHAuthentication, "Desk", bobDeskKey)
	old := frank.SSHKey(orgdomain.SSHAuthentication, "Old laptop", frankOldKey)
	frank.SSHKey(orgdomain.SSHAuthentication, "Fork", frankForkKey)
	frank.RemoveSSHKey(old)

	alice.SocialAccount("https://x.com/alice_author").
		SocialAccount("https://www.linkedin.com/in/alice-author").
		SocialAccount("https://hachyderm.io/@alice")
	bob.SocialAccount("https://bob.example/blog")
	frank.SocialAccount("https://twitter.com/frankfork").
		SocialAccount("https://bsky.app/profile/frank.bsky.social").
		RemoveSocialAccount("https://twitter.com/frankfork")
}
