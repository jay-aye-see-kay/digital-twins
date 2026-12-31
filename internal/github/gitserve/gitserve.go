// Package gitserve serves the twin's repositories to git over smart HTTP, at
// GitHub's paths (https://github.com/owner/repo.git), with real git: each
// request writes the repository's visible state into a bare repository
// (internal/gitrepo) and hands the request to `git http-backend`. See
// docs/git.md.
//
// What GitHub answers, observed 2026-11-30 against github.com with curl,
// anonymous and read-only:
//
//   - A public repository is served to anyone: v0 and v2 advertisements, the
//     ".git" suffix optional, owner and name case-insensitive.
//   - A repository that doesn't exist, asked anonymously: 401 with
//     WWW-Authenticate: Basic realm="git", charset="UTF-8", Cache-Control:
//     no-store, the service's content type, and the body "Repository not
//     found." (no newline). Git then asks for credentials.
//   - A token nobody issued, as Basic's password: 401 with WWW-Authenticate:
//     Basic realm="GitHub", text/plain, "Invalid username or token. Password
//     authentication is not supported for Git operations."
//   - info/refs without a service (dumb HTTP): 403 text/plain, "Please
//     upgrade your git client." and a line about dumb HTTP, CRLF-terminated.
//
// Believed: a private repository the caller can't see answers as one that
// doesn't exist (anonymously the 401 above; with a token, a 404 with the same
// body), as REST's 404 does; and Authorization schemes other than Basic are
// refused as a bad token.
package gitserve

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/cgi" //nolint:gosec // G504: httpoxy (CVE-2016-5386) is fixed since Go 1.6.3, which drops the Proxy header; the module needs a far later Go
	"net/url"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitrepo"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// Sentinel errors.
var (
	// ErrNoGit means the git binary isn't installed, so nothing can be served.
	ErrNoGit = errors.New("git is not installed")
	// ErrOldGit means the git binary is older than pushes need (2.31, for
	// GIT_CONFIG_COUNT); clones still work.
	ErrOldGit = errors.New("git is too old for pushes: they need 2.31 or later")
	// ErrServe means a git request failed in the twin.
	ErrServe = errors.New("serve git")
)

// Services, as git names them.
const (
	uploadPack  = "git-upload-pack"
	receivePack = "git-receive-pack"
	infoRefs    = "info/refs"
)

// Twin is what the handler needs of the twin: *twin.Twin.
type Twin interface {
	Exclusive(fn func() error) error
	twin.FaultMatcher
}

// Handler serves git requests. Create one with New.
type Handler struct {
	twin   Twin
	writer Writer
	authn  *auth.Authenticator
	pulls  *prdb.Reader
	dir    string
	git    string
	// maxBody caps a request body; the server's own cap applies first.
	maxBody int64
}

// New returns a handler that writes repositories under dir (one bare
// repository per repository ID) and serves them with the git binary on PATH.
// If git isn't installed every request answers 500 saying so.
func New(t Twin, w Writer, authn *auth.Authenticator, pulls *prdb.Reader, dir string) *Handler {
	return &Handler{twin: t, writer: w, authn: authn, pulls: pulls, dir: dir, git: gitPath(), maxBody: 32 << 20}
}

// gitPath is the git binary on PATH, or "" if there is none, looked up once
// per process. Every server makes a handler, and a test that builds a varying
// number of servers would otherwise look git up a varying number of times:
// go test keys its cache on the stats and environment reads a test makes, so
// the result of an unchanged package would never be reused (card 058).
var gitPath = sync.OnceValue(func() string { //nolint:gochecknoglobals // one lookup per process is the point
	git, err := exec.LookPath("git")
	if err != nil {
		return ""
	}
	return git
})

// Found describes the git binary clones and pushes will be served with, for
// the startup log: "git version 2.56.1 at /path/git", or why there is none
// or why it can't take pushes. A missing git
// only fails the requests that need it (ErrNoGit); the rest of the twin works.
func Found(ctx context.Context) string {
	path := gitPath()
	if path == "" {
		return "no git on PATH: clones will answer 500 (the rest of the twin works)"
	}
	out, err := exec.CommandContext(ctx, path, "--version").Output() //nolint:gosec // G204: the git binary found on PATH, asked its version
	if err != nil {
		return fmt.Sprintf("git at %s, but --version failed (%v): clones may fail", path, err)
	}
	found := strings.TrimSpace(string(out)) + " at " + path
	if !newEnough(string(out)) {
		found += ": pushes need 2.31 or later and will answer 500 (clones work)"
	}
	return found
}

// Request is a git request's parts, from its path.
type Request struct {
	// Repo is "owner/name" as the path spells it, without ".git".
	Repo string
	// Rest is what follows the repository: "info/refs", "git-upload-pack" or
	// "git-receive-pack".
	Rest string
}

// Match reports whether a path is one of git's smart HTTP endpoints for a
// repository: /owner/name[.git]/info/refs, /git-upload-pack or
// /git-receive-pack. Anything else is not git's, and the caller serves it as
// it would.
func Match(path string) (Request, bool) {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	var rest string
	switch {
	case len(parts) == 4 && parts[2] == "info" && parts[3] == "refs":
		rest = infoRefs
	case len(parts) == 3 && (parts[2] == uploadPack || parts[2] == receivePack):
		rest = parts[2]
	default:
		return Request{}, false
	}
	owner, name := parts[0], strings.TrimSuffix(parts[1], ".git")
	if owner == "" || name == "" {
		return Request{}, false
	}
	return Request{Repo: owner + "/" + name, Rest: rest}, true
}

// ServeHTTP serves one git request. The body is read before the twin is
// held, so a slow client can't hold it; the response is buffered and written
// after it is released.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	req, ok := Match(r.URL.Path)
	if !ok {
		http.NotFound(w, r)
		return
	}
	service := req.Rest
	if req.Rest == infoRefs {
		service = r.URL.Query().Get("service")
		if service == "" {
			writeText(w, http.StatusForbidden, "text/plain", "Please upgrade your git client.\r\n"+
				"GitHub.com no longer supports git over dumb-http: https://github.com/blog/809-git-dumb-http-transport-to-be-turned-off-in-90-days\r\n")
			return
		}
	}
	var body []byte
	if r.Body != nil {
		var err error
		if body, err = io.ReadAll(io.LimitReader(r.Body, h.maxBody)); err != nil {
			writeText(w, http.StatusBadRequest, "text/plain", "read request body: "+err.Error()+"\n")
			return
		}
	}
	out := newBuffer()
	err := h.twin.Exclusive(func() error {
		if h.fault(out, r, req) {
			return nil
		}
		return h.serve(out, r, req, service, body)
	})
	if err != nil && !errors.Is(err, origin.ErrAnswered) {
		writeText(w, http.StatusInternalServerError, "text/plain", origin.Failure(err)+"\n")
		return
	}
	out.writeTo(w)
}

// serve runs holding the twin.
func (h *Handler) serve(w *buffer, r *http.Request, req Request, service string, body []byte) error {
	c, err := h.viewer(r.Context(), r)
	ctx := auth.WithCredential(r.Context(), c) // the state reads as the token reaches
	v := c.Viewer
	if errors.Is(err, auth.ErrBadCredentials) {
		w.Header().Set("WWW-Authenticate", `Basic realm="GitHub"`)
		writeText(w, http.StatusUnauthorized, "text/plain; charset=UTF-8",
			"Invalid username or token. Password authentication is not supported for Git operations.")
		return nil
	}
	if errors.Is(err, auth.ErrSuspended) {
		writeText(w, http.StatusNotImplemented, "text/plain; charset=UTF-8", auth.SuspendedMessage())
		return nil
	}
	if err != nil {
		return err
	}
	snap, err := h.pulls.GitSnapshot(ctx, v, req.Repo)
	if errors.Is(err, orgdb.ErrNotFound) {
		notFound(w, v, service, req.Rest)
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrServe, err)
	}
	if !reaches(c, snap.Repo) {
		notFound(w, v, service, req.Rest)
		return nil
	}
	if service == receivePack && !mayPush(w, c, snap.Repo) {
		return nil
	}
	if h.git == "" {
		return ErrNoGit
	}
	name := strconv.FormatInt(snap.Repo.ID, 10) + ".git"
	repoDir := filepath.Join(h.dir, name)
	if err := gitrepo.Write(repoDir, toGitrepo(snap)); err != nil {
		return fmt.Errorf("%w: %s: %w", ErrServe, req.Repo, err)
	}
	if service != receivePack {
		return h.backend(w, r, name, req.Rest, body, nil)
	}
	if !gitPushes(ctx, h.git) {
		return ErrOldGit
	}
	if err := h.writeHook(); err != nil {
		return err
	}
	if req.Rest == infoRefs {
		return h.backend(w, r, name, req.Rest, body, h.receiveEnv("refuse"))
	}
	return h.push(ctx, w, r, c, snap, name, body)
}

// viewer is who the request's credentials name: git sends a token as Basic's
// password (any user name), and no Authorization header until a 401 asks.
func (h *Handler) viewer(ctx context.Context, r *http.Request) (auth.Credential, error) {
	header := r.Header.Get("Authorization")
	if header == "" {
		return auth.Credential{}, nil
	}
	scheme, cred, _ := strings.Cut(header, " ")
	if !strings.EqualFold(scheme, "basic") {
		return auth.Credential{}, auth.ErrBadCredentials // believed
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(cred))
	if err != nil {
		return auth.Credential{}, auth.ErrBadCredentials
	}
	_, token, _ := strings.Cut(string(raw), ":")
	c, err := h.authn.Credential(ctx, token)
	if err != nil {
		return auth.Credential{}, fmt.Errorf("git credentials: %w", err)
	}
	return c, nil
}

// contentsRead is what an installation token needs to clone (GitHub's
// docs: the contents permission).
var contentsRead = auth.Permissions{{"contents": "read"}} //nolint:gochecknoglobals // a constant set

// reaches reports whether the credential may clone a repository its viewer
// can see (card 081): an installation token needs contents=read for a
// private repository, which must be its installation's and one it was
// narrowed to (the state's read already hides any other, as the
// token's: auth.WithCredential); a public repository is anyone's to clone.
// Believed: not captured.
func reaches(c auth.Credential, repo orgdb.Repo) bool {
	g := c.Installation
	if g == nil || repo.Visibility == orgdomain.Public {
		return true
	}
	return contentsRead.Permits(g.Permissions) && g.Reaches(repo.Owner.Login, repo.ID)
}

// notFound answers a repository the viewer can't see as GitHub does one that
// doesn't exist: anonymously a 401 that makes git ask for credentials
// (observed), with credentials a 404 (believed).
func notFound(w *buffer, v auth.Viewer, service, rest string) {
	contentType := "text/plain; charset=UTF-8"
	if service == uploadPack || service == receivePack {
		kind := "result"
		if rest == infoRefs {
			kind = "advertisement"
		}
		contentType = "application/x-" + service + "-" + kind
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	status := http.StatusNotFound
	if v == "" {
		w.Header().Set("WWW-Authenticate", `Basic realm="git", charset="UTF-8"`)
		status = http.StatusUnauthorized
	}
	writeText(w, status, contentType, "Repository not found.")
}

// backend runs git http-backend on the repository in the directory of that
// name under h.dir. The request is rewritten
// to the repository's directory, and the body is the one read before the
// twin was held. Its cache headers are made GitHub's (observed: no-store,
// no-cache, nosniff, and no Expires). A 500 of git's is the twin's own, and an error.
func (h *Handler) backend(w *buffer, r *http.Request, name, rest string, body []byte, env []string) error {
	inner := r.Clone(r.Context())
	inner.URL = &url.URL{Path: "/" + name + "/" + rest, RawQuery: r.URL.RawQuery}
	inner.RequestURI = inner.URL.RequestURI()
	inner.Body = io.NopCloser(bytes.NewReader(body))
	inner.ContentLength = int64(len(body))
	inner.TransferEncoding = nil // the body is whole now, and cgi refuses a chunked one, as git sends a large push
	inner.Header.Del("Authorization")
	cg := &cgi.Handler{
		Path: h.git,
		Args: []string{"http-backend"},
		Dir:  h.dir,
		Env: []string{
			"GIT_PROJECT_ROOT=" + h.dir,
			"GIT_HTTP_EXPORT_ALL=1",
			"GIT_CONFIG_NOSYSTEM=1",
			"GIT_CONFIG_GLOBAL=/dev/null",
			"HOME=" + h.dir,
		},
		InheritEnv: []string{"PATH"},
		Stderr:     io.Discard,
	}
	cg.Env = append(cg.Env, env...)
	cg.ServeHTTP(w, inner)
	if w.status == 0 || w.status == http.StatusOK {
		w.Header().Del("Expires")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Pragma", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
	}
	if w.status >= http.StatusInternalServerError {
		return origin.ErrAnswered
	}
	return nil
}

// toGitrepo is the snapshot as refs: refs/heads/<branch>,
// refs/pull/<n>/head, refs/pull/<n>/merge (card 137) and every other ref
// made directly, with HEAD naming
// the default branch.
func toGitrepo(s prdb.GitSnapshot) gitrepo.Snapshot {
	out := gitrepo.Snapshot{Head: s.Repo.DefaultBranch, Commits: slices.Concat(s.Commits, s.TestMerges), Objects: s.Objects}
	for name, sha := range s.Branches {
		out.Refs = append(out.Refs, gitrepo.Ref{Name: "refs/heads/" + name, SHA: sha})
	}
	for n, sha := range s.PullHeads {
		out.Refs = append(out.Refs, gitrepo.Ref{Name: "refs/pull/" + strconv.Itoa(n) + "/head", SHA: sha})
	}
	for n, sha := range s.PullMerges {
		out.Refs = append(out.Refs, gitrepo.Ref{Name: "refs/pull/" + strconv.Itoa(n) + "/merge", SHA: sha})
	}
	for name, sha := range s.Refs {
		out.Refs = append(out.Refs, gitrepo.Ref{Name: name, SHA: sha})
	}
	return out // gitrepo sorts the refs
}

func writeText(w http.ResponseWriter, status int, contentType, text string) {
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(status)
	_, _ = io.WriteString(w, text)
}

// buffer holds a response until the twin is released.
type buffer struct {
	header http.Header
	status int
	body   bytes.Buffer
	// cutAt is how much of the body a fault rule lets through, or nil for all.
	cutAt *int64
}

func newBuffer() *buffer { return &buffer{header: http.Header{}} }

func (b *buffer) Header() http.Header { return b.header }

func (b *buffer) Write(p []byte) (int, error) {
	if b.status == 0 {
		b.status = http.StatusOK
	}
	n, err := b.body.Write(p)
	if err != nil {
		return n, fmt.Errorf("buffer: %w", err)
	}
	return n, nil
}

func (b *buffer) WriteHeader(status int) {
	if b.status == 0 {
		b.status = status
	}
}

// writeTo sends the response. If a fault rule cuts it off it sends the headers
// and that much of the body, and closes the connection.
func (b *buffer) writeTo(w http.ResponseWriter) {
	maps.Copy(w.Header(), b.header)
	status := b.status
	if status == 0 {
		status = http.StatusOK
	}
	body, cut := b.body.Bytes(), false
	if b.cutAt != nil && *b.cutAt < int64(len(body)) {
		body, cut = body[:*b.cutAt], true
	}
	w.WriteHeader(status)
	_, _ = w.Write(body)
	if cut {
		// What was written would otherwise be lost with the connection.
		_ = http.NewResponseController(w).Flush()
		panic(http.ErrAbortHandler) // net/http's way to close the connection
	}
}
