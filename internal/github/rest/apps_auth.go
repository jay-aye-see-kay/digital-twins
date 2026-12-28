package rest

import (
	"net/http"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/optable"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// App authentication over REST (card 081, docs/server.md "Apps"): which
// operations take an App's JWT, and what an installation token may call.

// Operations whose behaviour is the App's own. Which operations take only an
// App's JWT is the operations table's to say (optable's jwt: "You must use a
// JWT to access this endpoint", GitHub's docs; captured for the three
// installation lookups: org-users).
const (
	getBySlugOp   = "apps/get-by-slug"
	revokeTokenOp = "apps/revoke-installation-access-token" //nolint:gosec // G101: an operation ID, not a credential
)

// strayJWT reports whether a request's credential is a Bearer JWT.
func strayJWT(r *http.Request) bool {
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	return strings.EqualFold(scheme, "bearer") && auth.LooksLikeJWT(token)
}

// authenticate resolves an operation's caller: a JWT (or nothing) for the
// App's own operations, and a token (or nothing) for the rest, GET
// /apps/{slug} included. There GitHub doesn't look a JWT up as a token: the
// API meters it as an anonymous caller and answers "Bad credentials", with
// no version selected (captured: org-apps 006 and 044).
func (h *Handler) authenticate(w http.ResponseWriter, r *http.Request, op operation) (auth.Credential, bool) {
	if h.table[op.id].Permissions.JWT {
		return h.authn.AuthenticateApp(w, r)
	}
	if op.id == getBySlugOp && strayJWT(r) {
		// Metered as an anonymous caller, then refused by the handler
		// (captured: org-apps 006 and 044).
		return auth.Credential{}, true
	}
	return h.authn.Authenticate(w, r)
}

// setPermissionHeader adds X-Accepted-GitHub-Permissions to every answer to
// an installation token (believed: the test org saw it on installation
// tokens' answers, docs/test-org.md; never on a user's).
func (h *Handler) setPermissionHeader(hd http.Header, op string, c auth.Credential) {
	if c.Installation == nil {
		return
	}
	if row, ok := h.table[op]; ok && !row.Permissions.JWT {
		hd.Set("X-Accepted-Github-Permissions", row.Permissions.Header)
	}
}

// installationGate answers, before the operation runs, what an installation
// token may not do: an operation its permissions don't cover is GitHub's
// 403 "Resource not accessible by integration" (believed), but for what is read
// of a public repository without one: the pages that say so are documented (optable's
// Permissions.Public) and none is captured but that of repos/get, where a token read a
// public repository it wasn't given (org-apps 010). A private
// repository it doesn't reach (another account's than its installation's,
// or outside the repositories it was narrowed to: orgproj.Grant.Reaches) is
// a 404, as one it can't see, and a write to a public one the 403. A
// conversation write (conversationWrite), a merge (mergeWrite) or a release's write (releaseWrite) also needs the repository to be one
// a selected installation covers (orgproj.Reader.GrantCovers), and an App
// REST can serve: commandEvent refuses one it can't, once the operation's own
// checks have passed. It reports whether it answered.
//
// Lists across repositories need nothing here: the projection reads as the
// token (orgproj.AccessKey), so they list only what it reaches (security
// review H2 and H3).
func (h *Handler) installationGate(w http.ResponseWriter, r *http.Request, x *exchange, path string) bool {
	g := x.cred.Installation
	if g == nil {
		return false
	}
	if !x.needs.Permits(g.Permissions) && rulesetRead(x.op.id) {
		_ = x.notImplemented("GitHub's answer to reading a ruleset as an App without administration:read (R13)")
		x.problem.write(w, x)
		return true
	}
	owner, name, ok := repoOfPath(x.op.path, path)
	var repo orgproj.Repo
	var err error
	if ok {
		// Read as the token (r's context has it): a private repository it doesn't
		// reach is not found, which the operation answers as its own 404.
		repo, err = h.reader.Repo(r.Context(), x.viewer, owner+"/"+name)
		x.publicly = err == nil && !repo.Private() && h.table[x.op.id].Permissions.Public
	}
	if !x.needs.Permits(g.Permissions) && !x.publicly {
		writeJSON(w, http.StatusForbidden, errorBody{Message: "Resource not accessible by integration", DocumentationURL: x.op.docs, Status: "403"})
		return true
	}
	if !ok {
		return false
	}
	reaches := err == nil && g.Reaches(repo.Owner.Login, repo.ID)
	if reaches && (conversationWrite(x.op.id) || mergeWrite(x.op.id) || releaseWrite(x.op.id)) {
		if reaches, err = h.reader.GrantCovers(r.Context(), g, repo); err != nil {
			writeJSON(w, http.StatusInternalServerError, errorBody{Message: "twin error: " + err.Error(), Operation: x.op.id, Status: "500"})
			return true
		}
		app, err := h.reader.AppBySlug(r.Context(), g.App)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, errorBody{Message: "twin error: " + err.Error(), Operation: x.op.id, Status: "500"})
			return true
		}
		x.appUnrenderable = !renderable(app) // commandEvent refuses it
	}
	switch {
	case err != nil || reaches:
		return false
	case repo.Visibility != orgdomain.Public:
		writeJSON(w, http.StatusNotFound, errorBody{Message: msgNotFound, DocumentationURL: x.op.docs, Status: "404"})
		return true
	case r.Method != http.MethodGet && r.Method != http.MethodHead:
		// A public repository it may read but doesn't reach (believed).
		writeJSON(w, http.StatusForbidden, errorBody{Message: "Resource not accessible by integration", DocumentationURL: x.op.docs, Status: "403"})
		return true
	}
	return false
}

// contentsRead is what an installation token needs to read a repository's git data.
var contentsRead = auth.Permissions{{"contents": "read"}} //nolint:gochecknoglobals // a constant set

// The review writes' operations named more than once.
const (
	opPullsCreateReview        = "pulls/create-review"
	opPullsSubmitReview        = "pulls/submit-review"
	opPullsUpdateReview        = "pulls/update-review"
	opPullsDismissReview       = "pulls/dismiss-review"
	opPullsDeletePendingReview = "pulls/delete-pending-review"
	opPullsCreateReviewComment = "pulls/create-review-comment"
	opPullsCreateReviewReply   = "pulls/create-reply-for-review-comment"
	opPullsUpdateReviewComment = "pulls/update-review-comment"
	opPullsDeleteReviewComment = "pulls/delete-review-comment"
)

// conversationWrite says an operation writes a pull request's comments,
// reviews or review comments, or a reaction to one of them or to the pull
// request (docs/app-writers.md#operations), which an App
// may do only where it is installed. The writes Apps could already make keep
// their own answers there: a check's or status's from the domain, and a
// repository's settings as a reader's
// (tasks/backlog/app-administration-reach.md).
func conversationWrite(op string) bool {
	switch op {
	case opIssuesCreateComment, opIssuesUpdateComment, opIssuesDeleteComment,
		opPullsCreateReview, opPullsSubmitReview, opPullsUpdateReview, opPullsDismissReview, opPullsDeletePendingReview,
		opPullsCreateReviewComment, opPullsCreateReviewReply, opPullsUpdateReviewComment, opPullsDeleteReviewComment,
		opReactionsCreateForIssue, opReactionsCreateForIssueComment, opReactionsCreateForReviewCmt,
		opReactionsDeleteForIssue, opReactionsDeleteForIssueComment, opReactionsDeleteForReviewCmt:
		return true
	}
	return false
}

// mergeWrite says an operation merges a pull request or updates its branch
// (docs/app-writers.md#merges), which an App may do only where it is
// installed, as a conversationWrite.
func mergeWrite(op string) bool {
	switch op {
	case opPullsMerge, opPullsMergeAsync, opPullsUpdateBranch:
		return true
	}
	return false
}

// releaseWrite says an operation writes a repository's releases
// (docs/domain-releases.md), which an App may do only where it is installed,
// as a mergeWrite.
func releaseWrite(op string) bool {
	switch op {
	case opCreateRelease, opUpdateRelease, opDeleteRelease, opUploadReleaseAsset, opUpdateReleaseAsset, opDeleteReleaseAsset, opGenerateReleaseNotes:
		return true
	}
	return false
}

// repoOfPath is the owner and name in a request path whose template starts
// /repos/{owner}/{repo}.
func repoOfPath(template, path string) (string, string, bool) {
	if !strings.HasPrefix(template, "/repos/{owner}/{repo}") {
		return "", "", false
	}
	segs := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if len(segs) < 3 {
		return "", "", false
	}
	return unescapedPath(segs[1]), unescapedPath(segs[2]), true
}

// botWrite is how a write treats an App: its row's word for it (optable),
// or, as a write without a row, refused.
func botWrite(a optable.App) auth.BotWrite {
	switch a {
	case optable.AppAllowed:
		return auth.BotAllowed
	case optable.AppUnmodelled:
		return auth.BotUnmodelled
	case optable.AppOwn:
		return auth.AppOwn
	case optable.AppRefused:
	}
	return auth.BotRefused
}
