package rest

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// aliased resolves GitHub's by-ID listing URLs back to the named routes the
// twin serves. GitHub's Link headers name an organisation, a repository or a
// user by ID (`/organizations/{id}/members`, `/repositories/{id}/collaborators`,
// `/user/{id}/repos`), so a consumer that follows rel="next" verbatim, as
// octokit does, sends exactly those. The twin writes the same URLs (page.go),
// so it must answer them: `/organizations/12/members` is `/orgs/acme/members`.
//
// The alias only applies when the named route is one the twin serves, and
// the lookup is the viewer's: an ID the viewer can't see leaves the path as
// it was, which no route has, so it is the usual 404. It returns the
// escaped path to route, and done is true if it has already answered (a bad
// credential).
func (h *Handler) aliased(w http.ResponseWriter, r *http.Request) (path string, done bool) {
	if p, ok := refsListAlias(r.Method, r.URL.EscapedPath()); ok {
		return p, false
	}
	kind, rest, ok := aliasParts(r.URL.EscapedPath())
	if !ok {
		return r.URL.EscapedPath(), false
	}
	cred, ok := h.authn.Authenticate(w, r)
	if !ok {
		return "", true
	}
	viewer := cred.Viewer
	id, err := strconv.ParseInt(rest.id, 10, 64)
	if err != nil {
		return r.URL.EscapedPath(), false
	}
	var named string
	switch kind {
	case "organizations":
		o, err := h.reader.OrgByID(r.Context(), viewer, id)
		if err == nil {
			named = "/orgs/" + url.PathEscape(o.Login) + rest.tail
			if named, err = h.teamAlias(r, viewer, o, rest.tail, named); err != nil {
				h.internalError(w, err)
				return "", true
			}
		} else if !errors.Is(err, orgproj.ErrNotFound) {
			h.internalError(w, err)
			return "", true
		}
	case "repositories":
		repo, err := h.reader.RepoByID(r.Context(), viewer, id)
		if err == nil {
			named = "/repos/" + url.PathEscape(repo.Owner.Login) + "/" + url.PathEscape(repo.Name) + rest.tail
		} else if !errors.Is(err, orgproj.ErrNotFound) {
			h.internalError(w, err)
			return "", true
		}
	case aliasUser:
		a, err := h.reader.AccountByID(r.Context(), id, orgproj.KindUser)
		if err == nil {
			named = "/users/" + url.PathEscape(a.Login) + rest.tail
		} else if !errors.Is(err, orgproj.ErrNotFound) {
			h.internalError(w, err)
			return "", true
		}
	}
	if named == "" {
		return r.URL.EscapedPath(), false
	}
	if op, found := h.routes.match(r.Method, named); !found || !op.generated {
		return r.URL.EscapedPath(), false
	}
	return named, false
}

// teamAlias resolves a team's by-ID listing URL (card 070):
// `/organizations/{id}/team/{team id}/members` is
// `/orgs/{org}/teams/{slug}/members`, as a team's url and its Link headers
// name it (captured: a team's url). A team the viewer can't see leaves the
// path as it was.
func (h *Handler) teamAlias(r *http.Request, viewer orgproj.Viewer, o orgproj.Org, tail, named string) (string, error) {
	after, ok := strings.CutPrefix(tail, "/team/")
	if !ok {
		return named, nil
	}
	idPart, more, _ := strings.Cut(after, "/")
	id, perr := strconv.ParseInt(idPart, 10, 64)
	if perr != nil {
		return "", nil //nolint:nilerr // not a team's ID: no alias, so the usual 404
	}
	t, err := h.reader.TeamByID(r.Context(), viewer, id)
	switch {
	case errors.Is(err, orgproj.ErrNotFound):
		return "", nil
	case err != nil:
		return "", fmt.Errorf("team %d: %w", id, err)
	case t.Org.ID != o.ID:
		return "", nil
	}
	if more != "" {
		more = "/" + more
	}
	return "/orgs/" + url.PathEscape(o.Login) + "/teams/" + url.PathEscape(t.Slug) + more, nil
}

type aliasRest struct{ id, tail string }

// aliasUser is the first segment of a user's by-ID lists.
const aliasUser = "user"

// aliasParts splits `/organizations/{id}/x`, `/repositories/{id}/x` and
// `/user/{id}/repos`, `/user/{id}/starred`, `/user/{id}/subscriptions`,
// `/user/{id}/events` and `/user/{id}/packages`, with what is under it.
// pathRepos is the path segment of a repository's routes and a user's list
// of repositories.
const pathRepos = "repos"

func aliasParts(path string) (kind string, rest aliasRest, ok bool) {
	segs := strings.SplitN(strings.TrimPrefix(path, "/"), "/", 3)
	if len(segs) < 3 || segs[1] == "" || strings.Trim(segs[1], "0123456789") != "" {
		return "", aliasRest{}, false
	}
	switch segs[0] {
	case "organizations", "repositories":
	case aliasUser:
		switch segs[2] {
		case pathRepos, "starred", "subscriptions", "events", "events/public": // the user's lists (card 069's and 265's too)
		default:
			if segs[2] != "packages" && !strings.HasPrefix(segs[2], "packages/") { // and versions
				return "", aliasRest{}, false
			}
		}
	default:
		return "", aliasRest{}, false
	}
	return segs[0], aliasRest{id: segs[1], tail: "/" + segs[2]}, true
}

func unescapedPath(escaped string) string {
	p, err := url.PathUnescape(escaped)
	if err != nil {
		return escaped
	}
	return p
}

// internalError is the twin's answer to a failed read while resolving a path.
func (h *Handler) internalError(w http.ResponseWriter, err error) {
	writeJSON(w, http.StatusInternalServerError, errorBody{Message: "twin error: " + err.Error(), Status: "500"})
}
