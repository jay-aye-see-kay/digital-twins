package rest

import (
	_ "embed"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
)

// App authentication over REST (card 081, docs/server.md "Apps"): which
// operations take an App's JWT, and what an installation token may call.

// Operations whose behaviour is the App's own.
const (
	appOp                   = "apps/get-authenticated"
	listInstallationsOp     = "apps/list-installations"
	getInstallationOp       = "apps/get-installation"
	accessTokenOp           = "apps/create-installation-access-token" //nolint:gosec // G101: an operation ID, not a credential
	orgInstallationOp       = "apps/get-org-installation"
	repoInstallationOp      = "apps/get-repo-installation"
	userInstallationOp      = "apps/get-user-installation"
	getBySlugOp             = "apps/get-by-slug"
	revokeTokenOp           = "apps/revoke-installation-access-token" //nolint:gosec // G101: an operation ID, not a credential
	listInstallationReposOp = "apps/list-repos-accessible-to-installation"
)

// jwtOp reports whether an operation takes only an App's JWT ("You must use
// a JWT to access this endpoint", GitHub's docs; captured for the three
// installation lookups: org-users).
func jwtOp(id string) bool {
	switch id {
	case appOp, listInstallationsOp, getInstallationOp, accessTokenOp, orgInstallationOp, repoInstallationOp, userInstallationOp:
		return true
	}
	return false
}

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
	if jwtOp(op.id) {
		return h.authn.AuthenticateApp(w, r)
	}
	if op.id == getBySlugOp && strayJWT(r) {
		// Metered as an anonymous caller, then refused by the handler
		// (captured: org-apps 006 and 044).
		return auth.Credential{}, true
	}
	return h.authn.Authenticate(w, r)
}

// ErrAcceptedPermissions means accepted_permissions.txt is malformed, or
// doesn't match operations.txt.
var ErrAcceptedPermissions = errors.New("bad accepted_permissions.txt")

//go:embed accepted_permissions.txt
var acceptedPermissionsTxt string

// permissionless is the accepted value of an operation that needs no
// permission.
const permissionless = "allows_permissionless_access=true"

// permissionSets is an operation's accepted permissions: the header's value,
// and the sets any one of which lets a token call it (none: permissionless).
type permissionSets struct {
	header string
	sets   auth.Permissions
}

// parseAcceptedPermissions reads accepted_permissions.txt, and fails unless
// it has exactly one line for each implemented operation that a token may
// call (every one but the JWT's).
func parseAcceptedPermissions(table, implementedTxt string) (map[string]permissionSets, error) {
	out := map[string]permissionSets{}
	for line := range strings.Lines(table) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		op, value, ok := strings.Cut(line, "|")
		op, value = strings.TrimSpace(op), strings.TrimSpace(value)
		if !ok || op == "" || value == "" {
			return nil, fmt.Errorf("%w: %q", ErrAcceptedPermissions, line)
		}
		if _, dup := out[op]; dup {
			return nil, fmt.Errorf("%w: %s listed twice", ErrAcceptedPermissions, op)
		}
		ps := permissionSets{header: value}
		if value != permissionless {
			for set := range strings.SplitSeq(value, ";") {
				m := map[string]string{}
				for p := range strings.SplitSeq(strings.TrimSpace(set), ",") {
					name, level, ok := strings.Cut(strings.TrimSpace(p), "=")
					if !ok || orgdomain.LevelRank(level) == 0 {
						return nil, fmt.Errorf("%w: %s: %q", ErrAcceptedPermissions, op, p)
					}
					m[name] = level
				}
				ps.sets = append(ps.sets, m)
			}
		}
		out[op] = ps
	}
	var want, got []string
	for line := range strings.Lines(implementedTxt) {
		if op := strings.TrimSpace(line); op != "" && !strings.HasPrefix(op, "#") && !jwtOp(op) {
			want = append(want, op)
		}
	}
	for op := range out {
		got = append(got, op)
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		return nil, fmt.Errorf("%w: it lists %v, operations.txt implements %v", ErrAcceptedPermissions, got, want)
	}
	return out, nil
}

// setPermissionHeader adds X-Accepted-GitHub-Permissions to every answer to
// an installation token (believed: the test org saw it on installation
// tokens' answers, docs/test-org.md; never on a user's).
func (h *Handler) setPermissionHeader(hd http.Header, op string, c auth.Credential) {
	if c.Installation == nil {
		return
	}
	if ps, ok := h.permissions[op]; ok {
		hd.Set("X-Accepted-Github-Permissions", ps.header)
	}
}

// installationGate answers, before the operation runs, what an installation
// token may not do: an operation its permissions don't cover is GitHub's
// 403 "Resource not accessible by integration" (believed); a private
// repository it doesn't reach (another account's than its installation's,
// or outside the repositories it was narrowed to: orgproj.Grant.Reaches) is
// a 404, as one it can't see, and a write to a public one the 403. A
// conversation write (conversationWrite) also needs the repository to be one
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
	if ps, ok := h.permissions[x.op.id]; ok && !ps.sets.Permits(g.Permissions) {
		writeJSON(w, http.StatusForbidden, errorBody{Message: "Resource not accessible by integration", DocumentationURL: x.op.docs, Status: "403"})
		return true
	}
	owner, name, ok := repoOfPath(x.op.path, path)
	if !ok {
		return false
	}
	// Read as the token (r's context has it): a private repository it doesn't
	// reach is not found, which the operation answers as its own 404.
	repo, err := h.reader.Repo(r.Context(), x.viewer, owner+"/"+name)
	reaches := err == nil && g.Reaches(repo.Owner.Login, repo.ID)
	if reaches && conversationWrite(x.op.id) {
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
// reviews or review comments (docs/app-writers.md#operations), which an App
// may do only where it is installed. The writes Apps could already make keep
// their own answers there: a check's or status's from the domain, and a
// repository's settings as a reader's
// (tasks/backlog/app-administration-reach.md).
func conversationWrite(op string) bool {
	switch op {
	case opIssuesCreateComment, opIssuesUpdateComment, opIssuesDeleteComment,
		opPullsCreateReview, opPullsSubmitReview, opPullsUpdateReview, opPullsDismissReview, opPullsDeletePendingReview,
		opPullsCreateReviewComment, opPullsCreateReviewReply, opPullsUpdateReviewComment, opPullsDeleteReviewComment:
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

// botWrites is how each write treats an App (auth.BotWrite; a write not
// listed refuses an App, the zero value). Believed, from GitHub's docs on
// which endpoints installation tokens may call; no capture has an
// installation token writing.
//
//   - A repository's own writes (its settings, deleting it, its
//     collaborators and invitations) are the bot's to make with
//     administration=write: the domain checks its role (orgdomain.BotLevel,
//     admin with administration=write) as for anyone.
//   - An organisation's (its settings, its blocks, a new repository in it,
//     its invitations and members: card 076; its teams: card 077; its
//     issue types: card 090)
//     need rules for a bot the domain doesn't have: an owner's check, the
//     creator's grant. Not implemented, with the permission.
//   - A user's own (/user/... and an invitee's answer) refuse any
//     installation token.
//   - An issue's (card 091): an App's isn't modelled, and an issue a bot
//     opened isn't served (issueObj). Not implemented, with the permission. When they are allowed: update, lock
//     and unlock accept pull_requests=write, and already answer a plain
//     issue's write with that alone 403 (plainIssueWriteHidden, review
//     fixes for 091).
//   - A pull request's conversation comments (card 154): the bot posts, edits
//     and deletes its own. commentForWrite and IssuesCreateComment refuse the
//     rest by name (docs/app-writers.md#marker-comments).
//   - A pull request's reviews (card 155): the bot writes its own, and gives a
//     verdict or dismisses only where reviewwrite.AppVerdict and AppDismissal
//     let it (docs/app-writers.md#reviews).
//   - Review comments (card 157): the bot starts threads, replies in anyone's,
//     and edits and deletes its own (reviewwrite.AppWrite;
//     docs/app-writers.md#inline-comments-and-threads).
var botWrites = parseBotWrites(botWritesTxt) //nolint:gochecknoglobals // a constant table, parsed once

// botWritesTxt is botWrites' table: each line an operation and how it
// treats an App.
const botWritesTxt = `
repos/update                                    allowed
repos/replace-all-topics                        allowed
repos/delete                                    allowed
repos/add-collaborator                          allowed
repos/remove-collaborator                       allowed
repos/update-invitation                         allowed
repos/delete-invitation                         allowed
repos/create-commit-status                      allowed
checks/create                                   allowed
checks/update                                   allowed
checks/create-suite                             allowed
checks/rerequest-suite                          allowed
checks/rerequest-run                            allowed
checks/set-suites-preferences                   allowed
repos/create-in-org                             unmodelled
repos/create-fork                               unmodelled
repos/create-using-template                     unmodelled
orgs/update                                     unmodelled
orgs/block-user                                 unmodelled
orgs/unblock-user                               unmodelled
orgs/create-invitation                          unmodelled
orgs/cancel-invitation                          unmodelled
orgs/set-membership-for-user                    unmodelled
orgs/remove-membership-for-user                 unmodelled
orgs/remove-member                              unmodelled
orgs/remove-outside-collaborator                unmodelled
orgs/convert-member-to-outside-collaborator     unmodelled
teams/create                                    unmodelled
teams/update-in-org                             unmodelled
teams/delete-in-org                             unmodelled
teams/add-or-update-membership-for-user-in-org  unmodelled
teams/remove-membership-for-user-in-org         unmodelled
teams/add-or-update-repo-permissions-in-org     unmodelled
teams/remove-repo-in-org                        unmodelled
orgs/create-issue-type                          unmodelled
orgs/update-issue-type                          unmodelled
orgs/delete-issue-type                          unmodelled
issues/create                                   unmodelled
issues/update                                   unmodelled
issues/lock                                     unmodelled
issues/unlock                                   unmodelled
pulls/update                                    unmodelled
pulls/create                                    unmodelled
pulls/request-reviewers                         unmodelled
pulls/remove-requested-reviewers                unmodelled
pulls/create-review                             allowed
pulls/submit-review                             allowed
pulls/dismiss-review                            allowed
pulls/delete-pending-review                     allowed
pulls/create-review-comment                     allowed
pulls/create-reply-for-review-comment           allowed
pulls/update-review-comment                     allowed
pulls/delete-review-comment                     allowed
pulls/update-review                             allowed
pulls/rerequest-reviewers                       unmodelled
pulls/merge                                     unmodelled
pulls/update-branch                             unmodelled
pulls/merge-async                               unmodelled
issues/create-comment                           allowed
issues/update-comment                           allowed
issues/delete-comment                           allowed
issues/pin-comment                              unmodelled
issues/unpin-comment                            unmodelled
issues/create-label                             unmodelled
git/create-ref                                  unmodelled
git/update-ref                                  unmodelled
git/delete-ref                                  unmodelled
git/create-blob                                 unmodelled
git/create-tree                                 unmodelled
git/create-commit                               unmodelled
git/create-tag                                  unmodelled
repos/rename-branch                             unmodelled
repos/merge                                     unmodelled
repos/create-or-update-file-contents            unmodelled
repos/delete-file                               unmodelled
issues/update-label                             unmodelled
issues/delete-label                             unmodelled
issues/add-labels                               unmodelled
issues/set-labels                               unmodelled
issues/remove-label                             unmodelled
issues/remove-all-labels                        unmodelled
issues/create-milestone                         unmodelled
issues/update-milestone                         unmodelled
issues/delete-milestone                         unmodelled
issues/add-assignees                            unmodelled
issues/remove-assignees                         unmodelled
reactions/create-for-issue                      unmodelled
reactions/create-for-issue-comment              unmodelled
reactions/delete-for-issue                      unmodelled
reactions/delete-for-issue-comment              unmodelled
reactions/create-for-pull-request-review-comment unmodelled
reactions/delete-for-pull-request-comment       unmodelled
issues/add-sub-issue                            unmodelled
issues/remove-sub-issue                         unmodelled
issues/reprioritize-sub-issue                   unmodelled
issues/add-blocked-by-dependency                unmodelled
issues/remove-dependency-blocked-by             unmodelled
repos/create-for-authenticated-user             refused
repos/accept-invitation-for-authenticated-user  refused
repos/decline-invitation-for-authenticated-user refused
users/block                                     refused
users/unblock                                   refused
users/update-authenticated                      refused
users/set-primary-email-visibility-for-authenticated-user refused
users/create-public-ssh-key-for-authenticated-user refused
users/delete-public-ssh-key-for-authenticated-user refused
users/create-ssh-signing-key-for-authenticated-user refused
users/delete-ssh-signing-key-for-authenticated-user refused
users/add-social-account-for-authenticated-user refused
users/delete-social-account-for-authenticated-user refused
orgs/update-membership-for-authenticated-user   refused
orgs/set-public-membership-for-authenticated-user refused
orgs/remove-public-membership-for-authenticated-user refused
activity/star-repo-for-authenticated-user       refused
activity/unstar-repo-for-authenticated-user     refused
activity/set-repo-subscription                  refused
activity/delete-repo-subscription               refused
users/follow                                    refused
users/unfollow                                  refused
apps/create-installation-access-token           own
apps/revoke-installation-access-token           own
`

// parseBotWrites reads botWritesTxt. A line it can't read is a programming
// error, caught by every test that builds the package.
func parseBotWrites(txt string) map[string]auth.BotWrite {
	kinds := map[string]auth.BotWrite{
		"allowed": auth.BotAllowed, "unmodelled": auth.BotUnmodelled, "refused": auth.BotRefused, "own": auth.AppOwn,
	}
	out := map[string]auth.BotWrite{}
	for line := range strings.Lines(txt) {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		w, ok := kinds[f[len(f)-1]]
		if len(f) != 2 || !ok {
			panic("botWritesTxt: " + line)
		}
		out[f[0]] = w
	}
	return out
}
