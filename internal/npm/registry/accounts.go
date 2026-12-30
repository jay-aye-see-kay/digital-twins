package registry

import (
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
)

// account is how an operation that is for somebody refuses the rest: a body, or "" for
// none.
type account struct {
	// nobody is the 401 of a request with no token.
	nobody string
	// stranger is that of one whose token nobody issued, or was revoked, or has expired.
	stranger string
	// hides is whether a stranger is told that there is no such package, a 404.
	hides bool
}

func (a account) refuse() answer {
	if a.hides {
		return with(http.Header{"Npm-Notice": {badToken}}, says(http.StatusNotFound, a.stranger))
	}
	return says(http.StatusUnauthorized, a.stranger)
}

// badToken is the npm-notice beside a publish's 404 (docs/npm.md, I1), which npm's client
// prints: the 404 says nothing of a token.
const badToken = "Access token expired or revoked. Please try logging in again." //nolint:gosec // G101: words, and no credential

// elsewhere refuses a good token that is used from an address it isn't for. npm's client
// says "Login is not allowed from your IP address" for the challenge.
func (a account) elsewhere() answer {
	body := a.stranger
	if a.hides {
		body = unauthorized
	}
	return with(http.Header{"Www-Authenticate": {"ipaddress"}}, says(http.StatusUnauthorized, body))
}

// The bodies of npm's refusals. Which are whose, and how sure each is: docs/npm.md, "Who may
// not ask".
const (
	noBody       = ""
	noBearer     = `{"error":"Missing \"Bearer\" header."}` //nolint:gosec // G101: words, and no credential
	unauthorized = `{"error":"Unauthorized"}`
	bothMembers  = `{"error":"Unauthorized","message":"Unauthorized"}`
	notOK        = `{"ok":false}`
	noTrust      = `{"message":"Bearer token authorization is required"}`
	badTrust     = `{"message":"Unauthorized"}`
	notFound     = `{"error":"Not found"}`
)

// accounts are the operations whose 401 is known. One that isn't here either answers
// nobody, or has a 401 that no source has the words of, and then nobody gets the twin's 501
// until a card serves it: a test holds which are which.
func accounts() map[string]account {
	out := map[string]account{
		"whoami":     {nobody: unauthorized, stranger: unauthorized},
		"listTokens": {nobody: noBody, stranger: noBody},
		"getProfile": {nobody: noBody, stranger: noBody},
		"getUser":    {nobody: notOK, stranger: notOK},
		"publish":    {nobody: noBearer, stranger: notFound, hides: true},
	}
	for body, ids := range map[account][]string{
		{nobody: noBearer, stranger: unauthorized}: {
			"setPackageAccess",
			"getOrgMembership", "changeOrgMembership", "deleteOrgMembership",
			"getScopeTeams", "putScopeTeam", "deleteTeam", "deleteTeamAsClient",
			"getTeamMembership", "createTeamMembership", "deleteTeamMembership",
			"getTeamMembershipAsClient", "createTeamMembershipAsClient", "deleteTeamMembershipAsClient",
			"getTeamPackageGrants", "createTeamPackageGrant", "deleteTeamPackageGrant",
		},
		{nobody: unauthorized, stranger: unauthorized}: {"createToken", "deleteToken", setDistTag, "deleteDistTag"},
		{nobody: bothMembers, stranger: bothMembers}: {
			"getPackageVersionStatus", "getStageItems", "stagePackageVersion", "getStagePackageVersion",
			"deleteStagePackageVersion", "approveStagePackageVersion", "getStagePackageTarball",
		},
		{nobody: noTrust, stranger: badTrust}: {"getTrustedPublishers", "configureTrustedPublisher", "deleteTrustedPublisher"},
	} {
		for _, id := range ids {
			out[id] = body
		}
	}
	return out
}

// standing is what became of the token that a request has.
type standing int

const (
	good      standing = iota
	none               // no token
	password           // a username and a password
	stranger           // nobody's, or no longer anybody's
	elsewhere          // not for the caller's address
)

// look finds whose token a request has, and what it is worth.
func (h *Handler) look(r *request) (orgdomain.Token, standing, error) {
	scheme, value, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	switch { // the scheme in any case, as HTTP has it (believed)
	case strings.EqualFold(scheme, "Basic"):
		return orgdomain.Token{}, password, nil
	case !strings.EqualFold(scheme, "Bearer") || value == "":
		return orgdomain.Token{}, none, nil
	}
	token, err := h.twin.Who().Token(r.Context(), value)
	switch {
	case errors.Is(err, orgdomain.ErrNotFound):
		return orgdomain.Token{}, stranger, nil
	case err != nil:
		return orgdomain.Token{}, stranger, fmt.Errorf("identify: %w", err)
	case token.Expired(h.twin.Clock().Now()):
		return orgdomain.Token{}, stranger, nil
	}
	from, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return orgdomain.Token{}, stranger, fmt.Errorf("the caller's address: %w", err)
	}
	if !token.From(from.Addr()) {
		return orgdomain.Token{}, elsewhere, nil
	}
	return token, good, nil
}

// identify finds whose token a request has, or refuses it.
func (h *Handler) identify(r *request, needed account) (answer, error) {
	token, is, err := h.look(r)
	if err != nil {
		return nil, err
	}
	switch is {
	case password:
		return notImplemented(r.Operation, "a username and password, or npm's _auth: use a token, as _authToken"), nil
	case none:
		return says(http.StatusUnauthorized, needed.nobody), nil
	case stranger:
		return needed.refuse(), nil
	case elsewhere:
		return needed.elsewhere(), nil
	case good:
	}
	r.token = token
	return nil, nil //nolint:nilnil // no refusal
}

// recognise finds whose token a request has where nobody is answered too: a token that
// isn't good is nobody's there (believed), and so is a password.
func (h *Handler) recognise(r *request) error {
	token, is, err := h.look(r)
	if is == good {
		r.token = token
	}
	return err
}
