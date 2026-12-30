package rest

import (
	"context"
	_ "embed"
	"fmt"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/urls"
)

// MetaRoot is GET /, the API root: the same object of URL templates for
// every caller (anonymous, a user's token, an App's bot), rooted at the
// twin's origin like every other API URL. gh reads X-OAuth-Scopes off it for
// `gh auth status`; other consumers call it as a cheap auth check. The body
// and the headers are believed, from GitHub's description and its example
// (card 040): no capture of GET / exists yet (scripts/capture/root.sh).
func (s *service) MetaRoot(ctx context.Context) (*oas.Root, error) {
	x := exchangeFrom(ctx)
	var out oas.Root
	if err := decodeInto(x.root(), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// metaJSON is GET /meta's body: GitHub-wide constants (its SSH keys and
// fingerprints, the address ranges of each service, its domains), pinned from
// captures/20261203T131638Z-org-users/183-admin-GET-meta.json, which every
// viewer and both versions answered byte for byte the same, anonymous
// included. It is sent as recorded, in GitHub's key order (no dependabot,
// which the description has, and no SHA256_DSA fingerprint), so it goes past
// the generated encoder. The capture library redacts every IPv4 address
// (docs/raw-captures.md), so each of GitHub's IPv4 ranges is the
// documentation address 192.0.2.0 (RFC 5737, the description's own example)
// with the range's prefix length: a capture with /meta exempt from that
// redaction would pin the real ranges. The IPv6 ranges are GitHub's.
//
//go:embed meta.json
var metaJSON string

// MetaGet is GET /meta.
func (s *service) MetaGet(ctx context.Context) (oas.MetaGetRes, error) {
	x := exchangeFrom(ctx)
	x.text = &textBody{contentType: jsonContentType, body: metaJSON}
	return nil, errTextBody
}

// jsonContentType is the API's JSON Content-Type, for a body written past
// the generated encoder.
const jsonContentType = "application/json; charset=utf-8"

// MetaGetAllVersions is GET /versions: the versions GitHub supports at the
// simulated now, newest first (captured: org-users, ["2026-03-10",
// "2022-11-28"] for every viewer). The clock is asked as selectVersion asks
// it, so the read trace holds until a version is released or retired.
func (s *service) MetaGetAllVersions(context.Context) (oas.MetaGetAllVersionsRes, error) {
	var out oas.MetaGetAllVersionsOKApplicationJSON
	for _, v := range supportedBefore(s.clock.Before) {
		t, err := time.Parse(time.DateOnly, string(v))
		if err != nil {
			return nil, fmt.Errorf("%w: version %s: %w", ErrRepresentation, v, err)
		}
		out = append(out, t)
	}
	return &out, nil
}

// MetaGetZen is GET /zen: one of GitHub's design philosophies, picked at
// random by GitHub and here by the twin's seeded source (twin.Draws), as
// text/plain with no trailing newline and GitHub's spelling of the
// Content-Type (captured: org-users).
func (s *service) MetaGetZen(ctx context.Context) (oas.MetaGetZenOK, error) {
	x := exchangeFrom(ctx)
	words, err := s.zen()
	if err != nil {
		return oas.MetaGetZenOK{}, err
	}
	x.text = &textBody{contentType: "text/plain;charset=utf-8", body: words}
	return oas.MetaGetZenOK{}, errTextBody
}

// MetaGetOctocat is GET /octocat: the Octocat saying s, or a random zen
// phrase without it (captured: org-users, without s; that s sets the words
// is believed, from GitHub's description).
func (s *service) MetaGetOctocat(ctx context.Context, params oas.MetaGetOctocatParams) (oas.MetaGetOctocatOK, error) {
	x := exchangeFrom(ctx)
	words, ok := params.S.Get()
	if !ok {
		var err error
		if words, err = s.zen(); err != nil {
			return oas.MetaGetOctocatOK{}, err
		}
	}
	x.text = &textBody{contentType: "application/octocat-stream", body: octocat(words)}
	return oas.MetaGetOctocatOK{}, errTextBody
}

// zenPhrases is GitHub's zen phrases: every one recorded across the
// captures' GET /zen and GET /octocat answers, and nothing else. GitHub has
// more; a capture that meets a new one adds it here.
func zenPhrases() []string {
	return []string{
		"Accessible for all.",
		"Anything added dilutes everything else.",
		"Avoid administrative distraction.",
		"Half measures are as bad as nothing at all.",
		"It's not fully shipped until it's fast.",
		"Keep it logically awesome.",
		"Mind your words, they are important.",
		"Non-blocking is better than blocking.",
		"Practicality beats purity.",
		"Responsive is better than fast.",
		"Speak like a human.",
	}
}

func (s *service) zen() (string, error) {
	phrases := zenPhrases()
	n, err := s.random.IntN(len(phrases))
	return phrases[n], err //nolint:wrapcheck // it says what it is
}

// octocatArt is the Octocat as GET /octocat draws it, below its speech
// bubble's tail (captured: org-users). It is a file so that no linter
// "fixes" its repeated words.
//
//go:embed octocat.txt
var octocatArt string

// octocat draws the Octocat with words in its speech bubble, which grows to
// fit them on one line (captured: every recorded phrase; longer or
// multi-line words are believed to draw the same way).
func octocat(words string) string {
	n := len([]rune(words))
	var b strings.Builder
	b.WriteString("\n")
	b.WriteString("               MMM.           .MMM\n")
	b.WriteString("               MMMMMMMMMMMMMMMMMMM\n")
	b.WriteString("               MMMMMMMMMMMMMMMMMMM      " + strings.Repeat("_", n+2) + "\n")
	b.WriteString("              MMMMMMMMMMMMMMMMMMMMM    |" + strings.Repeat(" ", n+2) + "|\n")
	b.WriteString("             MMMMMMMMMMMMMMMMMMMMMMM   | " + words + " |\n")
	b.WriteString("            MMMMMMMMMMMMMMMMMMMMMMMM   |_   " + strings.Repeat("_", max(0, n-2)) + "|\n")
	b.WriteString(octocatArt)
	return b.String()
}

// RateLimitGet is GET /rate_limit: the caller's budgets (rateLimitBody),
// which the request itself doesn't spend.
func (s *service) RateLimitGet(ctx context.Context) (oas.RateLimitGetRes, error) {
	x := exchangeFrom(ctx)
	body, err := rateLimitBody(x.meter, x.version)
	if err != nil {
		return nil, err
	}
	x.text = &textBody{contentType: jsonContentType, body: body}
	return nil, errTextBody
}

// rootTable is the API root's fields in GitHub's order, from the
// description's example: the field, its suffix of the API origin, and a flag:
// "web" for a suffix of GitHub's web origin instead, "2022" for a field only
// 2022-11-28 has (2026-03-10 removes authorizations_url and hub_url).
const rootTable = `
current_user_url                     /user
current_user_authorizations_html_url settings/connections/applications{/client_id} web
authorizations_url                   /authorizations 2022
code_search_url                      /search/code?q={query}{&page,per_page,sort,order}
commit_search_url                    /search/commits?q={query}{&page,per_page,sort,order}
emails_url                           /user/emails
emojis_url                           /emojis
events_url                           /events
feeds_url                            /feeds
followers_url                        /user/followers
following_url                        /user/following{/target}
gists_url                            /gists{/gist_id}
hub_url                              /hub 2022
issue_search_url                     /search/issues?q={query}{&page,per_page,sort,order}
issues_url                           /issues
keys_url                             /user/keys
label_search_url                     /search/labels?q={query}&repository_id={repository_id}{&page,per_page}
notifications_url                    /notifications
organization_url                     /orgs/{org}
organization_repositories_url        /orgs/{org}/repos{?type,page,per_page,sort}
organization_teams_url               /orgs/{org}/teams
public_gists_url                     /gists/public
rate_limit_url                       /rate_limit
repository_url                       /repos/{owner}/{repo}
repository_search_url                /search/repositories?q={query}{&page,per_page,sort,order}
current_user_repositories_url        /user/repos{?type,page,per_page,sort}
starred_url                          /user/starred{/owner}{/repo}
starred_gists_url                    /gists/starred
topic_search_url                     /search/topics?q={query}{&page,per_page}
user_url                             /users/{user}
user_organizations_url               /user/orgs
user_repositories_url                /users/{user}/repos{?type,page,per_page,sort}
user_search_url                      /search/users?q={query}{&page,per_page,sort,order}
`

// root is the API root's body for the exchange's origin and version.
func (x *exchange) root() *obj {
	o := newObj()
	for line := range strings.Lines(rootTable) {
		cols := strings.Fields(line)
		if len(cols) < 2 {
			continue
		}
		base, flag := x.api, ""
		if len(cols) > 2 {
			flag = cols[2]
		}
		if flag == "web" {
			base = urls.Web
		}
		o.setIf(flag != "2022" || x.version == Version20221128, cols[0], base+cols[1])
	}
	return o
}
