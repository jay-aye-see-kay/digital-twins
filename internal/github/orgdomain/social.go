package orgdomain

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// SocialProvider is the site a social account is on, as REST's
// social-account names it: GraphQL's SocialAccountProvider in lower case.
type SocialProvider string

// The providers GitHub recognises (GraphQL's SocialAccountProvider). Every
// other site is generic.
const (
	SocialBluesky   SocialProvider = "bluesky"
	SocialFacebook  SocialProvider = "facebook"
	SocialGeneric   SocialProvider = "generic"
	SocialHometown  SocialProvider = "hometown"
	SocialInstagram SocialProvider = "instagram"
	SocialLinkedIn  SocialProvider = "linkedin"
	SocialMastodon  SocialProvider = "mastodon"
	SocialNPM       SocialProvider = "npm"
	SocialReddit    SocialProvider = "reddit"
	SocialThreads   SocialProvider = "threads"
	SocialTwitch    SocialProvider = "twitch"
	SocialTwitter   SocialProvider = "twitter"
	SocialYouTube   SocialProvider = "youtube"
)

// MaxSocialAccounts is how many social accounts a profile holds (GitHub's
// docs, "Adding links to your social accounts": up to four). Believed.
const MaxSocialAccounts = 4

// socialHosts are the sites GitHub recognises by host, without "www." or
// "m." (believed from GitHub's docs, which list the providers but not the
// rule: no capture adds a social account).
var socialHosts = map[string]SocialProvider{ //nolint:gochecknoglobals // a constant table
	"bsky.app":      SocialBluesky,
	"facebook.com":  SocialFacebook,
	"instagram.com": SocialInstagram,
	"linkedin.com":  SocialLinkedIn,
	"npmjs.com":     SocialNPM,
	"reddit.com":    SocialReddit,
	"threads.net":   SocialThreads,
	"threads.com":   SocialThreads,
	"twitch.tv":     SocialTwitch,
	"twitter.com":   SocialTwitter,
	"x.com":         SocialTwitter,
	"youtube.com":   SocialYouTube,
	"youtu.be":      SocialYouTube,
}

// parseSocialURL checks a social account's URL: absolute, http or https,
// with a host.
func parseSocialURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return nil, fmt.Errorf("%w: %q is not an http or https URL", write.ErrInvalid, raw)
	}
	return u, nil
}

// SocialHost is the URL's host as the providers are matched on it: lower
// case, without "www." or "m.". It is "" for a URL that doesn't parse.
func SocialHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	h := strings.ToLower(u.Hostname())
	for _, p := range []string{"www.", "m."} {
		h = strings.TrimPrefix(h, p)
	}
	return h
}

// SocialProviderOf is the provider of a social account's URL, derived as
// GitHub is believed to derive it: by the host for the sites that have one
// (socialHosts), Mastodon for a profile path "/@name" on any other host
// (Mastodon has no one host), and generic otherwise. Hometown, a Mastodon
// fork, can't be told from Mastodon by its URL, so the twin never derives
// it. Believed from GitHub's docs: no capture has a social account.
func SocialProviderOf(raw string) SocialProvider {
	if p, ok := socialHosts[SocialHost(raw)]; ok {
		return p
	}
	if u, err := url.Parse(raw); err == nil {
		name, ok := strings.CutPrefix(strings.TrimSuffix(u.Path, "/"), "/@")
		if ok && name != "" && !strings.Contains(name, "/") {
			return SocialMastodon
		}
	}
	return SocialGeneric
}
