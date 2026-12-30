package rest

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ratelimit"
)

// jwtPattern is a signed JWT, which a public-key credential is sent as.
var jwtPattern = regexp.MustCompile(`^eyJ[\w-]+\.eyJ[\w-]+\.[\w-]+$`)

// authenticate finds the request's token: "the word Bearer, followed by a space,
// followed by the access token". Any other header, none, and a token that nobody
// made, was revoked or has expired are a 401.
func (h *Handler) authenticate(x *exchange, r *http.Request) error {
	scheme, value, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Bearer") { // in any case, as HTTP has it (believed)
		return x.fail(http.StatusUnauthorized, msgUnauthorized)
	}
	token, err := h.Read.Who.Token(r.Context(), value)
	switch {
	case errors.Is(err, orgdomain.ErrNotFound) && jwtPattern.MatchString(value):
		return x.notImplemented("a public-key credential")
	case errors.Is(err, orgdomain.ErrNotFound):
		return x.fail(http.StatusUnauthorized, msgUnauthorized)
	case err != nil:
		return fmt.Errorf("authenticate: %w", err)
	case token.ExpiresAt != nil && !h.Clock.Now().Before(*token.ExpiresAt):
		return x.fail(http.StatusUnauthorized, msgUnauthorized)
	}
	x.token = token
	return nil
}

// limited is a 429's body.
type limited struct {
	Message string `json:"message"`
	Scope   string `json:"scope"`
	Limit   int    `json:"limit"`
	Current int    `json:"current"`
	Reset   int    `json:"reset"`
}

// deepBuilds is how many builds a page of the organisation's list can end at without
// being a deep one, which "page × per_page is greater than 1,000" is.
const deepBuilds = 1000

const msgLimited = "You have exceeded your API rate limit."

// within counts the request against both limits, and a deep page of builds against a
// third, says how they stand in the
// answer's headers, and refuses it if it is over one. If it is over both, the
// organisation's is named (believed). One that doesn't count is never refused, and
// says how the limits stand (believed).
func (h *Handler) within(x *exchange) error {
	o := x.token.Organization
	rest, user, err := h.Limits.Request(h.Clock.Now(), o.ID, x.token.User.ID, o.RESTLimit, o.RESTUserLimit, !x.op.uncounted)
	if err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	over := limitHeaders(x.header, "RateLimit-User-", "rest_user", user)
	if whole := limitHeaders(x.header, "RateLimit-", "rest", rest); whole != nil {
		over = whole
	}
	if p := x.page(); x.op.id == "builds/list-builds-for-organization" && p.number > deepBuilds/p.size {
		deep, err := h.Limits.Deep(h.Clock.Now(), o.ID)
		if err != nil {
			return err //nolint:wrapcheck // as above
		}
		if beyond := limitHeaders(x.header, "RateLimit-DeepBuildsList-", "rest_deep_builds_list", deep); over == nil {
			over = beyond
		}
	}
	if over == nil || x.op.uncounted {
		return nil
	}
	x.problem = problem{http.StatusTooManyRequests, *over}
	return ErrProblem
}

// limitHeaders says how a limit stands, and gives the 429's body if the request is
// over it.
func limitHeaders(h http.Header, prefix, scope string, l ratelimit.Limit) *limited {
	h.Set(prefix+"Scope", scope)
	h.Set(prefix+"Remaining", strconv.Itoa(l.Remaining()))
	h.Set(prefix+"Limit", strconv.Itoa(l.Limit))
	h.Set(prefix+"Reset", strconv.Itoa(l.Reset))
	if l.Remaining() == 0 { // "only present while the relevant limit is exhausted"
		h.Set(prefix+"Warning", msgLimited)
	}
	if !l.Exceeded() {
		return nil
	}
	return &limited{
		Message: fmt.Sprintf("%s Please wait %d seconds before making more requests.", msgLimited, l.Reset),
		Scope:   scope, Limit: l.Limit, Current: l.Current, Reset: l.Reset,
	}
}
