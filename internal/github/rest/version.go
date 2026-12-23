package rest

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Version is a REST API version, chosen per request with the
// X-GitHub-Api-Version header. See "REST API versions" in docs/domain.md.
type Version string

const (
	Version20221128 Version = "2022-11-28"
	Version20260310 Version = "2026-03-10"

	// DefaultVersion answers requests without the header (GitHub's docs, and
	// observed 2026-11-29).
	DefaultVersion = Version20221128

	versionHeader         = "X-Github-Api-Version"
	versionSelectedHeader = "X-Github-Api-Version-Selected"

	// supportYears is how long a version stays supported after its successor
	// is released: "at least 24 months" in GitHub's docs (believed).
	supportYears = 2
)

var (
	ErrUnsupportedVersion = errors.New("unsupported REST API version")
	ErrRetiredVersion     = errors.New("retired REST API version")
)

type release struct {
	version  Version
	released time.Time
}

// releases lists the versions oldest first.
func releases() []release {
	return []release{
		{Version20221128, time.Date(2022, 11, 28, 0, 0, 0, 0, time.UTC)},
		{Version20260310, time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)},
	}
}

// selectVersion picks the version for a request at the simulated time:
// before(t) says whether now is before t. It asks only that, not for now
// itself, so a request's read trace (card 060) holds for as long as the
// answers do. A version exists from its release date and is retired
// supportYears after its successor's, so moving the clock forward retires
// versions as GitHub will. Unknown and not-yet-released versions wrap
// ErrUnsupportedVersion; retired ones (including the default, when the
// header is absent) wrap ErrRetiredVersion.
func selectVersion(header string, before func(time.Time) bool) (Version, error) {
	want := Version(requestedVersion(header))
	rs := releases()
	for i, r := range rs {
		if r.version != want {
			continue
		}
		if i+1 < len(rs) && !before(rs[i+1].released.AddDate(supportYears, 0, 0)) {
			return "", fmt.Errorf("%w: %s", ErrRetiredVersion, want)
		}
		if header != "" && before(r.released) {
			break // not released yet, so GitHub doesn't know it
		}
		return want, nil
	}
	return "", fmt.Errorf("%w: %s", ErrUnsupportedVersion, want)
}

// supportedVersions lists the versions GitHub supports at now, most recent
// first.
func supportedVersions(now time.Time) []Version { return supportedBefore(now.Before) }

// supportedBefore is supportedVersions asked as selectVersion asks: before(t)
// says whether now is before t, so a read trace records the questions, not
// the moment.
func supportedBefore(before func(time.Time) bool) []Version {
	rs := releases()
	var out []Version
	for i, r := range slices.Backward(rs) {
		if before(r.released) {
			continue
		}
		if i+1 < len(rs) && !before(rs[i+1].released.AddDate(supportYears, 0, 0)) {
			continue
		}
		out = append(out, r.version)
	}
	return out
}

// requestedVersion is the version a request asks for: the header, or the
// default without one.
func requestedVersion(header string) string {
	if v := strings.TrimSpace(header); v != "" {
		return v
	}
	return string(DefaultVersion)
}

// versionErrorText is the "errors" string of GitHub's 400 (observed) and,
// by analogy, the 410 (believed). It lists the supported versions like
// `"2026-03-10" (most recent) and "2022-11-28"`.
func versionErrorText(requested string, now time.Time, retired bool) string {
	reason := "is not a supported version"
	if retired {
		reason = "is no longer supported"
	}
	list := make([]string, 0, len(supportedVersions(now)))
	for i, v := range supportedVersions(now) {
		s := fmt.Sprintf("%q", v)
		if i == 0 {
			s += " (most recent)"
		}
		list = append(list, s)
	}
	var supported string
	switch len(list) {
	case 0:
		supported = "none"
	case 1:
		supported = list[0]
	default:
		supported = strings.Join(list[:len(list)-1], ", ") + " and " + list[len(list)-1]
	}
	return fmt.Sprintf("The version you specified in the \"X-GitHub-API-Version\" request header, %q, %s. The following versions are currently supported: %s.",
		requested, reason, supported)
}

// deprecatedOps are the operations whose answers under a superseded version
// say so: Deprecation (the successor's release), Sunset (when the version is
// retired, supportYears later) and a Link to GitHub's page on versions. Not
// every operation does, and no rule from the descriptions picks them (the
// create bodies are the same in both versions): captured on 2022-11-28's
// POST /orgs/{org}/repos (new-repos, git-rest, issues-graphql), on every
// status, and absent from every read and from every DELETE but removing an
// organisation member, which sends them on its 204 and 404 (captured:
// org-lifecycle 045 and 046; docs/raw-captures.md).
// POST /user/repos is believed to be create-in-org's twin. Accepting a
// repository invitation sends them too (captured: org-reads 066, whose 2026-03-10
// description adds a 451); declining, whose description didn't change, is
// believed not to. Creating a team sends them (captured: graphql-shape 002);
// its delete doesn't (070), and the rest of the team writes are believed not
// to, as no other capture of them exists. Creating and updating an issue
// send them (captured: issues-rest, 2022-11-28's 201, 200, 403, 404 and
// 422); locking and unlocking don't (card 091). Updating the organisation
// and setting a member's role send them on every status but the 401; the
// other organisation, repository, team and profile writes of org-writes
// don't (captured: org-writes, 2026-12-10 and 13).
func deprecatedOps() map[string]bool {
	return map[string]bool{
		opCreateInOrg: true, opCreateForUser: true, opAcceptRepoInvitation: true, opTeamsCreate: true,
		opIssuesCreate: true, opIssuesUpdate: true, opOrgsRemoveMember: true,
		opOrgsUpdate: true, opOrgsSetMembership: true,
	}
}

// The operations deprecatedOps names.
const (
	opCreateInOrg          = "repos/create-in-org"
	opCreateForUser        = "repos/create-for-authenticated-user"
	opAcceptRepoInvitation = "repos/accept-invitation-for-authenticated-user"
	opTeamsCreate          = "teams/create"
	opOrgsRemoveMember     = "orgs/remove-member"
	opOrgsUpdate           = "orgs/update"
	opOrgsSetMembership    = "orgs/set-membership-for-user"
)

// Operations the body rules and the headers name.
const (
	opReposUpdate            = "repos/update"
	opReposGetRuleset        = "repos/get-repo-ruleset"
	opReposListRulesets      = "repos/get-repo-rulesets"
	opUsersUpdateSelf        = "users/update-authenticated"
	opUpdateOwnMembership    = "orgs/update-membership-for-authenticated-user"
	opSetEmailVisibility     = "users/set-primary-email-visibility-for-authenticated-user"
	opCreateInvitation       = "orgs/create-invitation"
	opDeleteRepoSubscription = "activity/delete-repo-subscription"
	opUpdateRepoInvitation   = "repos/update-invitation"
	// codeUnprocessable is a 422 error's code for a value GitHub refuses.
	codeUnprocessable = "unprocessable"
)

// setVersionHeaders says which version answered and, for a deprecated
// operation, that a later version supersedes it.
func setVersionHeaders(h http.Header, op string, v Version) {
	h.Set(versionSelectedHeader, string(v))
	if deprecatedOps()[op] {
		setDeprecation(h, v)
	}
}

// setDeprecation adds the deprecation headers to an answer under v, if a
// later version supersedes it.
func setDeprecation(h http.Header, v Version) {
	rs := releases()
	for i, r := range rs[:len(rs)-1] {
		if r.version != v {
			continue
		}
		next := rs[i+1].released
		h.Set("Deprecation", next.Format(httpDate))
		h.Set("Sunset", next.AddDate(supportYears, 0, 0).Format(httpDate))
		h.Set("Link", `<https://docs.github.com/en/rest/about-the-rest-api/api-versions>; rel="deprecation"; type="text/html"`)
	}
}

// httpDate is an HTTP date, as Deprecation and Sunset carry it.
const httpDate = "Mon, 02 Jan 2006 15:04:05 GMT"
