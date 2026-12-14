package gitserve

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Pushes (card 114, docs/git.md#pushes). A push is a command handler like
// any API write, with git doing everything git does: receive-pack reads the
// pack, checks it and answers the client in its own protocol. The twin runs
// it twice on the request's body, under the twin's lock:
//
//  1. Recording: the pre-receive hook saves the ref updates and a copy of
//     the quarantined objects, then declines, so nothing moves. The answer
//     is thrown away.
//  2. Answering: the twin turns the updates into events (one per ref, the
//     objects verbatim) and appends them, all or nothing. Receive-pack runs
//     again with a hook that accepts, or that prints the twin's refusal and
//     declines, and that answer is the client's.
//
// So refs move in the bare repository only for events the log took, and the
// next request writes the repository from the projection anyway. A push
// that receive-pack refuses before its hook (a bad pack, a stale old value)
// is answered from the first run.

// Appender is the twin's append function as a write handler has it:
// twin.Writer.
type Appender interface {
	AppendAll(c orgproj.Credential, ps ...eventlog.Payload) (events []eventlog.Event, failed int, err error)
}

// hook is the pre-receive hook, chosen by TWIN_PUSH_MODE.
const hook = `#!/bin/sh
# The twin's pre-receive hook (internal/github/gitserve/push.go).
case "$TWIN_PUSH_MODE" in
record)
	cat > "$TWIN_PUSH_DIR/commands" || exit 1
	mkdir -p "$TWIN_PUSH_DIR/objects" || exit 1
	if [ -n "$GIT_QUARANTINE_PATH" ]; then
		cp -R "$GIT_QUARANTINE_PATH/." "$TWIN_PUSH_DIR/objects/" || exit 1
	fi
	exit 1 ;;
accept)
	exit 0 ;;
*)
	cat "$TWIN_PUSH_DIR/message" >&2
	exit 1 ;;
esac
`

// zeroSHA is git's "no object": a ref created or deleted.
const zeroSHA = "0000000000000000000000000000000000000000"

// contentsWrite is what an installation token needs to push (GitHub's docs).
var contentsWrite = auth.Permissions{{"contents": "write"}} //nolint:gochecknoglobals // a constant set

// mayPush answers a push the viewer may not make before receive-pack runs,
// as GitHub answers it at the advertisement: anonymously a 401 asking for
// credentials, without write a 403 naming the viewer, and an archived
// repository read-only (all believed: not captured). A fork's reader gets
// through, since a maintainer of a pull request's base may push to its head
// (the domain decides).
func mayPush(w *buffer, c auth.Credential, repo orgproj.Repo) bool {
	switch {
	case c.Viewer == "":
		w.Header().Set("WWW-Authenticate", `Basic realm="GitHub"`)
		writeText(w, http.StatusUnauthorized, "text/plain; charset=UTF-8", "")
		return false
	case c.Installation != nil && !contentsWrite.Permits(c.Installation.Permissions),
		!repo.Permission.AtLeast(orgdomain.Write) && !repo.Fork:
		writeText(w, http.StatusForbidden, "text/plain; charset=UTF-8",
			fmt.Sprintf("Permission to %s.git denied to %s.\n", repo.FullName(), c.Viewer))
		return false
	case repo.Archived:
		writeText(w, http.StatusForbidden, "text/plain; charset=UTF-8", "This repository was archived so it is read-only.\n")
		return false
	}
	return true
}

// gitPushes reports, once per process, whether git is new enough for
// pushes: 2.31 brought GIT_CONFIG_COUNT, which receiveEnv configures
// receive-pack with.
var gitPushes = func() func(context.Context, string) bool { //nolint:gochecknoglobals // a once-per-process check of the machine's git
	var (
		once sync.Once
		ok   bool
	)
	return func(ctx context.Context, git string) bool {
		once.Do(func() {
			out, err := exec.CommandContext(ctx, git, "--version").Output()
			ok = err == nil && newEnough(string(out))
		})
		return ok
	}
}()

// newEnough reads "git version 2.56.1" (with any vendor suffix) and says
// whether it is 2.31 or later.
func newEnough(version string) bool {
	f := strings.Fields(version)
	if len(f) < 3 {
		return false
	}
	parts := strings.SplitN(f[2], ".", 3)
	if len(parts) < 2 {
		return false
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	return err1 == nil && err2 == nil && (major > 2 || major == 2 && minor >= 31)
}

// receiveEnv is the environment receive-pack runs in: enabled over HTTP
// (http-backend refuses it without a REMOTE_USER otherwise) and with the
// twin's hook.
func (h *Handler) receiveEnv(mode string) []string {
	return []string{
		"GIT_CONFIG_COUNT=2",
		"GIT_CONFIG_KEY_0=http.receivepack", "GIT_CONFIG_VALUE_0=true",
		"GIT_CONFIG_KEY_1=core.hooksPath", "GIT_CONFIG_VALUE_1=" + filepath.Join(h.dir, "hooks"),
		"TWIN_PUSH_DIR=" + h.pushDir(), "TWIN_PUSH_MODE=" + mode,
	}
}

func (h *Handler) pushDir() string { return filepath.Join(h.dir, "push") }

// writeHook puts the hook where core.hooksPath names.
func (h *Handler) writeHook() error {
	dir := filepath.Join(h.dir, "hooks")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("%w: %w", ErrServe, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pre-receive"), []byte(hook), 0o755); err != nil { //nolint:gosec // G306: git runs the hook, so it must be executable
		return fmt.Errorf("%w: %w", ErrServe, err)
	}
	return nil
}

// push serves a POST to git-receive-pack (the advertisement goes straight
// to the backend).
func (h *Handler) push(ctx context.Context, w *buffer, r *http.Request, c auth.Credential, snap prproj.GitSnapshot, repoDir string, body []byte) error {
	if err := os.RemoveAll(h.pushDir()); err != nil {
		return fmt.Errorf("%w: %w", ErrServe, err)
	}
	if err := os.MkdirAll(h.pushDir(), 0o750); err != nil {
		return fmt.Errorf("%w: %w", ErrServe, err)
	}
	recorded := newBuffer()
	h.backend(recorded, r, snap.Repo.ID, receivePack, body, h.receiveEnv("record"))
	cmds, err := os.ReadFile(filepath.Join(h.pushDir(), "commands"))
	if errors.Is(err, fs.ErrNotExist) {
		recorded.copyTo(w) // refused before the hook, or nothing to do
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrServe, err)
	}
	payloads, err := h.pushEvents(ctx, snap, repoDir, cmds)
	if err != nil {
		return err
	}
	mode := "accept"
	if _, _, err := h.writer.AppendAll(c, payloads...); err != nil {
		if !refusal(err) {
			return fmt.Errorf("%w: %w", ErrServe, err)
		}
		mode = "refuse"
		msg := "error: " + err.Error() + "\n"
		if err := os.WriteFile(filepath.Join(h.pushDir(), "message"), []byte(msg), 0o600); err != nil { //nolint:gosec // G703: the twin's own directory and a fixed name; the client's input is only the file's content
			return fmt.Errorf("%w: %w", ErrServe, err)
		}
	}
	h.backend(w, r, snap.Repo.ID, receivePack, body, h.receiveEnv(mode))
	return nil
}

// refusal reports whether the log refused an event, which the client is
// told, rather than failed.
func refusal(err error) bool {
	for _, e := range []error{eventlog.ErrInvalid, eventlog.ErrReference, eventlog.ErrExists, eventlog.ErrNotAllowed} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// command is one ref update as pre-receive reads it.
type command struct{ old, new, ref string }

func parseCommands(data []byte) ([]command, error) {
	var out []command
	for line := range strings.SplitSeq(strings.TrimRight(string(data), "\n"), "\n") {
		f := strings.Fields(line)
		if len(f) != 3 {
			return nil, fmt.Errorf("%w: pre-receive line %q", ErrServe, line)
		}
		out = append(out, command{old: f[0], new: f[1], ref: f[2]})
	}
	return out, nil
}

// pushEvents are a push's events: one per ref, in the client's order, the
// objects the twin doesn't have yet riding on the first that isn't a
// deletion.
func (h *Handler) pushEvents(ctx context.Context, snap prproj.GitSnapshot, repoDir string, data []byte) ([]eventlog.Payload, error) {
	cmds, err := parseCommands(data)
	if err != nil {
		return nil, err
	}
	objs, err := h.pushedObjects(ctx, snap, repoDir)
	if err != nil {
		return nil, err
	}
	repo := snap.Repo.FullName()
	out := make([]eventlog.Payload, 0, len(cmds))
	for _, c := range cmds {
		if c.new == zeroSHA {
			out = append(out, prdomain.RefDeleted{Repo: repo, Ref: c.ref})
			continue
		}
		carried := objs
		objs = nil
		force := c.old != zeroSHA && !h.isAncestor(ctx, repoDir, c.old, c.new)
		switch b, isBranch := strings.CutPrefix(c.ref, gitmodel.HeadsPrefix); {
		case isBranch:
			out = append(out, prdomain.CommitsPushed{Repo: repo, Branch: b, SHA: c.new, Force: force, Objects: carried})
		case c.old == zeroSHA:
			out = append(out, prdomain.RefCreated{Repo: repo, Ref: c.ref, SHA: c.new, Objects: carried})
		default:
			out = append(out, prdomain.RefUpdated{Repo: repo, Ref: c.ref, SHA: c.new, Force: force, Objects: carried})
		}
	}
	return out, nil
}

// pushedObjects reads the objects the recording run kept, leaving out those
// the repository already has (a thin pack's bases), in git's order (by ID).
func (h *Handler) pushedObjects(ctx context.Context, snap prproj.GitSnapshot, repoDir string) ([]prdomain.PushedObject, error) {
	have := map[string]bool{}
	for _, c := range snap.Commits {
		for o := range c.Objects {
			have[o.SHA] = true
		}
	}
	for _, o := range snap.Objects {
		have[o.SHA] = true
	}
	cmd := exec.CommandContext(ctx, h.git, "cat-file", "--batch-all-objects", "--batch") //nolint:gosec // G204: the git binary found on PATH
	cmd.Env = append(gitEnv(h.dir), "GIT_DIR="+repoDir, "GIT_OBJECT_DIRECTORY="+filepath.Join(h.pushDir(), "objects"))
	raw, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%w: read the pushed objects: %w", ErrServe, err)
	}
	var out []prdomain.PushedObject
	rd := bufio.NewReader(bytes.NewReader(raw))
	for {
		header, err := rd.ReadString('\n')
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrServe, err)
		}
		f := strings.Fields(header)
		if len(f) != 3 {
			return nil, fmt.Errorf("%w: cat-file header %q", ErrServe, header)
		}
		size, err := strconv.Atoi(f[2])
		if err != nil {
			return nil, fmt.Errorf("%w: cat-file header %q", ErrServe, header)
		}
		body := make([]byte, size+1) // and its newline
		if _, err := io.ReadFull(rd, body); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrServe, err)
		}
		if !have[f[0]] {
			out = append(out, prdomain.NewPushedObject(gitmodel.Object{Kind: f[1], SHA: f[0], Body: body[:size]}))
		}
	}
}

// isAncestor asks git whether a ref's move is a fast-forward, with the
// pushed objects beside the repository's.
func (h *Handler) isAncestor(ctx context.Context, repoDir, old, sha string) bool {
	cmd := exec.CommandContext(ctx, h.git, "merge-base", "--is-ancestor", old, sha) //nolint:gosec // G204: the git binary found on PATH, given SHAs
	cmd.Env = append(gitEnv(h.dir), "GIT_DIR="+repoDir, "GIT_ALTERNATE_OBJECT_DIRECTORIES="+filepath.Join(h.pushDir(), "objects"))
	return cmd.Run() == nil
}

// gitEnv is the environment every git the handler runs gets: no system or
// global configuration.
func gitEnv(dir string) []string {
	return []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "HOME=" + dir, "PATH=" + os.Getenv("PATH")}
}

// copyTo replays a buffered answer into another buffer.
func (b *buffer) copyTo(w *buffer) {
	maps.Copy(w.header, b.header)
	w.status = b.status
	w.body.Write(b.body.Bytes())
}
