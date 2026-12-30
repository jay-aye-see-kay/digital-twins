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
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/urls"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitrepo"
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
// A refusal of a branch's protection rule or of a ruleset is GitHub's (cards 174
// and 226, protectedAnswer): GH006 or GH013, and its reason for the ref, which
// only a proc-receive hook can give.
//
// So refs move in the bare repository only for events the twin took, and the next request writes
// the repository from the projection anyway. A push that receive-pack refuses before its hook (a
// bad pack, a stale old value) is answered from the first run.

// Appender is the twin's append function as a write handler has it:
// twin.Writer.
type Appender interface {
	AppendAll(c orgproj.Credential, ps ...eventlog.Payload) (events []eventlog.Event, failed int, err error)
}

// hook is the pre-receive hook, chosen by TWIN_PUSH_MODE. In "accept" it prints
// what the pusher is to be told, if anything (bypassNotice). In "protected" it
// prints the refusal and leaves the refs to procHook.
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
	[ ! -f "$TWIN_PUSH_DIR/message" ] || cat "$TWIN_PUSH_DIR/message" >&2
	exit 0 ;;
protected)
	cat "$TWIN_PUSH_DIR/message" >&2
	exit 0 ;;
*)
	cat "$TWIN_PUSH_DIR/message" >&2
	exit 1 ;;
esac
`

// procHook is the proc-receive hook (git 2.29), which git asks in place of
// moving a ref. It answers what the twin wrote (procReport) without looking at
// the question, which is the commands pre-receive was given; it drains that
// meanwhile, so that neither side waits on a full pipe.
const procHook = `#!/bin/sh
# The twin's proc-receive hook (internal/github/gitserve/push.go).
exec 3<&0
cat <&3 > /dev/null &
cat "$TWIN_PUSH_DIR/report" || exit 1
wait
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
	config := [][2]string{{"http.receivepack", "true"}, {"core.hooksPath", filepath.Join(h.dir, "hooks")}}
	if mode == modeProtected {
		config = append(config, [2]string{"receive.procReceiveRefs", "refs"}) // every ref
	}
	env := append(make([]string, 0, 3+2*len(config)), "TWIN_PUSH_DIR="+h.pushDir(), "TWIN_PUSH_MODE="+mode, "GIT_CONFIG_COUNT="+strconv.Itoa(len(config)))
	for i, kv := range config {
		n := strconv.Itoa(i)
		env = append(env, "GIT_CONFIG_KEY_"+n+"="+kv[0], "GIT_CONFIG_VALUE_"+n+"="+kv[1])
	}
	return env
}

// modeProtected is the hooks' mode for a refusal of a branch's layers.
const modeProtected = "protected"

func (h *Handler) pushDir() string { return filepath.Join(h.dir, "push") }

// writeHook puts the hooks where core.hooksPath names.
func (h *Handler) writeHook() error {
	dir := filepath.Join(h.dir, "hooks")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("%w: %w", ErrServe, err)
	}
	for name, script := range map[string]string{"pre-receive": hook, "proc-receive": procHook} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil { //nolint:gosec // G306: git runs the hook, so it must be executable
			return fmt.Errorf("%w: %w", ErrServe, err)
		}
	}
	return nil
}

// push serves a POST to git-receive-pack (the advertisement goes straight
// to the backend).
func (h *Handler) push(ctx context.Context, w *buffer, r *http.Request, c auth.Credential, snap prproj.GitSnapshot, name string, body []byte) error {
	repoDir := filepath.Join(h.dir, name)
	if err := os.RemoveAll(h.pushDir()); err != nil {
		return fmt.Errorf("%w: %w", ErrServe, err)
	}
	if err := os.MkdirAll(h.pushDir(), 0o750); err != nil {
		return fmt.Errorf("%w: %w", ErrServe, err)
	}
	recorded := newBuffer()
	answered := h.backend(recorded, r, name, receivePack, body, h.receiveEnv("record"))
	lines, err := os.ReadFile(filepath.Join(h.pushDir(), "commands"))
	if errors.Is(err, fs.ErrNotExist) {
		recorded.copyTo(w) // refused before the hook, or nothing to do
		return answered
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrServe, err)
	}
	cmds, err := parseCommands(lines)
	if err != nil {
		return err
	}
	objs, err := h.pushedObjects(ctx, snap, repoDir, cmds)
	if err != nil {
		return err
	}
	refused, err := h.record(c, cmds, func(cmds []command) []eventlog.Payload {
		return h.pushEvents(ctx, snap.Repo.FullName(), repoDir, cmds, objs)
	})
	switch {
	case err != nil:
		return err
	case len(refused) == 0:
		notice, err := h.bypassNotice(ctx, c, snap.Repo, cmds)
		if err != nil {
			return err
		}
		if notice != "" {
			if err := h.tell("message", notice); err != nil {
				return err
			}
		}
		return h.backend(w, r, name, receivePack, body, h.receiveEnv("accept"))
	}
	if err := h.tell("message", refusedMessage(snap.Repo.FullName(), refused)); err != nil {
		return err
	}
	if !slices.ContainsFunc(refused, refusedRef.protected) {
		return h.backend(w, r, name, receivePack, body, h.receiveEnv("refuse"))
	}
	return h.protectedAnswer(w, r, name, body, cmds, refused)
}

// refusedRef is a ref the twin refused to move, and why.
type refusedRef struct {
	ref string
	err error
}

// protected says a branch's layers refused it, or a merge queue its head is in.
func (r refusedRef) protected() bool {
	return errors.Is(r.err, prdomain.ErrBranchProtected) || errors.Is(r.err, prdomain.ErrHeadQueued)
}

// reason is what git reports beside a ref that is protected.
func (r refusedRef) reason() string {
	if prdomain.RulesetRefused(r.err) {
		return reasonRuleset
	}
	return reasonProtected
}

// record appends the events of a push, all or nothing, or finds every ref the
// twin refuses, in the client's order: a refusal names one event, so the push is tried again
// without it, beside an event that can't be taken, which keeps the rest from being.
func (h *Handler) record(c auth.Credential, cmds []command, events func([]command) []eventlog.Payload) ([]refusedRef, error) {
	var refused []refusedRef
	for len(cmds) > 0 {
		ps := events(cmds)
		if len(refused) > 0 {
			ps = append(ps, prdomain.RefDeleted{}) // of no repository
		}
		_, failed, err := h.writer.AppendAll(c, ps...)
		switch {
		case err == nil:
			return nil, nil
		case failed < 0 || !refusal(err):
			return nil, fmt.Errorf("%w: %w", ErrServe, err)
		case failed >= len(cmds):
			return refused, nil
		}
		refused = append(refused, refusedRef{cmds[failed].ref, err})
		cmds = slices.Delete(slices.Clone(cmds), failed, failed+1)
	}
	return refused, nil
}

// refusedMessage is what the client reads after "remote: ": for a branch its
// rule protects, GitHub's GH006 and a line per violation (GitHub's docs,
// "Troubleshooting required status checks"); for one a ruleset holds, alone or
// with such a rule, GH013, where the rules are read, and the violations with an
// empty line before each (docs/rulesets.md#the-words, believed); for the head of a
// queued pull request, GH006 too (docs/merge-queue.md#refusals, believed); and the twin's
// own words for any other refusal.
func refusedMessage(repo string, refused []refusedRef) string {
	var b strings.Builder
	for _, r := range refused {
		switch {
		case !r.protected():
			b.WriteString("error: " + r.err.Error() + "\n")
			continue
		case prdomain.RulesetRefused(r.err):
			b.WriteString("error: GH013: Repository rule violations found for " + r.ref + ".\n")
			b.WriteString("Review all repository rules at " + urls.Web + repo + "/rules?ref=" + url.QueryEscape(r.ref) + "\n")
			for _, v := range prdomain.ProtectionViolations(r.err) {
				b.WriteString("\n- " + v.Words + "\n")
			}
			continue
		}
		b.WriteString("error: GH006: Protected branch update failed for " + r.ref + ".\n")
		for _, v := range prdomain.ProtectionViolations(r.err) {
			b.WriteString("error: " + v.Words + "\n")
		}
		if errors.Is(r.err, prdomain.ErrHeadQueued) {
			b.WriteString("error: " + prdomain.MsgHeadQueued + "\n")
		}
	}
	return b.String()
}

// bypassNotice is what a push that got past rulesets is told, after the twin took it: a line for
// each branch and tag, and what it would have been refused for, as a refusal has it
// (docs/rulesets.md#the-words, believed). Protection's own exemptions print nothing (R11). Where
// part of it isn't known, the twin says so in its own words: the push is taken all the same (R131).
// One exempt from a ruleset is told nothing of it.
func (h *Handler) bypassNotice(ctx context.Context, c auth.Credential, repo orgproj.Repo, cmds []command) (string, error) {
	var b strings.Builder
	pushed := make([]prproj.PushedRef, 0, len(cmds))
	sha := func(s string) string { return strings.TrimPrefix(s, zeroSHA) }
	for _, cmd := range cmds {
		pushed = append(pushed, prproj.PushedRef{Ref: cmd.ref, Old: sha(cmd.old), New: sha(cmd.new)})
	}
	for _, p := range pushed {
		past, err := h.pulls.Bypassed(ctx, c.Viewer, repo, p, pushed)
		unknown := errors.Is(err, prdomain.ErrProtectionUnmodelled)
		if err != nil && !unknown {
			return "", fmt.Errorf("%w: what the push of %s got past: %w", ErrServe, p.Ref, err)
		}
		if len(past) > 0 {
			b.WriteString("Bypassed rule violations for " + p.Ref + ":\n")
		}
		for _, v := range past {
			b.WriteString("\n- " + v.Words + "\n")
		}
		switch {
		case errors.Is(err, prdomain.ErrExemptUnknown):
			b.WriteString("not implemented: whether the push of " + p.Ref + " bypassed a rule: " + prdomain.ProtectionCase(err) + "\n")
		case unknown:
			b.WriteString("not implemented: whether the push of " + p.Ref + " bypassed another rule: " + prdomain.ProtectionCase(err) + " (R131)\n")
		}
	}
	return b.String(), nil
}

// tell writes a file the hooks read.
func (h *Handler) tell(name, text string) error {
	if err := os.WriteFile(filepath.Join(h.pushDir(), name), []byte(text), 0o600); err != nil {
		return fmt.Errorf("%w: %w", ErrServe, err)
	}
	return nil
}

// The reasons git reports beside a ref it didn't move: GitHub's for a
// protected branch and for a ruleset's (believed), and git's own when pre-receive declines, for
// the rest of the push, which is all or nothing.
const (
	reasonProtected = "protected branch hook declined"
	reasonRuleset   = "push declined due to repository rule violations"
	reasonDeclined  = "pre-receive hook declined"
)

// protectedAnswer runs receive-pack so that it refuses the push with GitHub's
// reason for each protected ref. Every ref goes to the proc-receive hook, so
// git moves none; but once pre-receive passes, git keeps the pushed objects,
// and a later push of them would come without them. So it runs on a copy of the
// repository that goes away with the push's directory.
func (h *Handler) protectedAnswer(w *buffer, r *http.Request, name string, body []byte, cmds []command, refused []refusedRef) error {
	reasons := map[string]string{}
	for _, x := range refused {
		if x.protected() {
			reasons[x.ref] = x.reason()
		}
	}
	if err := h.tell("report", procReport(cmds, reasons)); err != nil {
		return err
	}
	if err := gitrepo.Borrow(filepath.Join(h.pushDir(), name), filepath.Join(h.dir, name)); err != nil {
		return fmt.Errorf("%w: %w", ErrServe, err)
	}
	return h.backend(w, r, filepath.Base(h.pushDir())+"/"+name, receivePack, body, h.receiveEnv(modeProtected))
}

// procReport is all a proc-receive hook says (git's githooks(5)): its version,
// then each ref refused with its reason.
func procReport(cmds []command, reasons map[string]string) string {
	const flush = "0000"
	line := func(s string) string { return fmt.Sprintf("%04x%s", len(s)+4, s) }
	var b strings.Builder
	b.WriteString(line("version=1") + flush)
	for _, c := range cmds {
		reason, ok := reasons[c.ref]
		if !ok {
			reason = reasonDeclined
		}
		b.WriteString(line("ng " + c.ref + " " + reason))
	}
	b.WriteString(flush)
	return b.String()
}

// refusal reports whether the twin refused an event, which the client is told, rather than failed.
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
// deletion, and each saying how many came together.
func (h *Handler) pushEvents(ctx context.Context, repo, repoDir string, cmds []command, objs []prdomain.PushedObject) []eventlog.Payload {
	out := make([]eventlog.Payload, 0, len(cmds))
	for _, c := range cmds {
		if c.new == zeroSHA {
			out = append(out, prdomain.RefDeleted{Repo: repo, Ref: c.ref})
			continue
		}
		carried := objs
		objs = nil
		force := c.old != zeroSHA && !h.fastForwards(ctx, repoDir, c.old, c.new)
		switch b, isBranch := strings.CutPrefix(c.ref, gitmodel.HeadsPrefix); {
		case isBranch:
			out = append(out, prdomain.CommitsPushed{Repo: repo, Branch: b, SHA: c.new, Force: force, Objects: carried})
		case c.old == zeroSHA:
			out = append(out, prdomain.RefCreated{Repo: repo, Ref: c.ref, SHA: c.new, Objects: carried})
		default:
			out = append(out, prdomain.RefUpdated{Repo: repo, Ref: c.ref, SHA: c.new, Force: force, Objects: carried})
		}
	}
	prdomain.WriteTogether(out, false)
	return out
}

// pushedObjects are the objects a push brings the twin, by ID: those the recording run kept, and
// those its refs reach that git left out of what it kept because the repository on disk has them.
// The twin's rows may not: the disk also holds the pull requests' test merges
// (prproj.GitSnapshot.TestMerges), old ones too, and a client that merges a base into a head makes
// the test merge's own tree. What the rows have (a thin pack's bases) is left out.
func (h *Handler) pushedObjects(ctx context.Context, snap prproj.GitSnapshot, repoDir string, cmds []command) ([]prdomain.PushedObject, error) {
	have := map[string]bool{}
	for _, c := range snap.Commits {
		for o := range c.Objects {
			have[o.SHA] = true
		}
	}
	for _, o := range snap.Objects {
		have[o.SHA] = true
	}
	kept := filepath.Join(h.pushDir(), "objects")
	both := []string{"GIT_DIR=" + repoDir, "GIT_ALTERNATE_OBJECT_DIRECTORIES=" + kept}
	found, err := h.gitOutput(ctx, "", []string{"GIT_DIR=" + repoDir, "GIT_OBJECT_DIRECTORY=" + kept}, "cat-file", "--batch-all-objects", "--batch-check=%(objectname)")
	if err != nil {
		return nil, err
	}
	var tips strings.Builder
	for _, c := range cmds {
		if c.new != zeroSHA {
			tips.WriteString(c.new + "\n")
		}
	}
	if tips.Len() > 0 {
		reached, err := h.gitOutput(ctx, tips.String(), both, "rev-list", "--objects", "--stdin")
		if err != nil {
			return nil, err
		}
		found = append(found, reached...)
	}
	var missing []string
	for line := range strings.Lines(string(found)) {
		if sha := strings.Fields(line)[0]; !have[sha] { // rev-list has a path after it
			have[sha] = true
			missing = append(missing, sha)
		}
	}
	if len(missing) == 0 {
		return nil, nil
	}
	slices.Sort(missing)
	raw, err := h.gitOutput(ctx, strings.Join(missing, "\n")+"\n", both, "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	return readBatch(raw)
}

// gitOutput is what git prints, given a standard input, on the repositories env names.
func (h *Handler) gitOutput(ctx context.Context, stdin string, env []string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, h.git, args...) //nolint:gosec // G204: the git binary found on PATH
	cmd.Env = append(gitEnv(h.dir), env...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%w: read the pushed objects: git %s: %w", ErrServe, args[0], err)
	}
	return out, nil
}

// readBatch reads what cat-file --batch prints.
func readBatch(raw []byte) ([]prdomain.PushedObject, error) {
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
		out = append(out, prdomain.NewPushedObject(gitmodel.Object{Kind: f[1], SHA: f[0], Body: body[:size]}))
	}
}

// fastForwards asks git whether a ref's move is a fast-forward, with the pushed
// objects beside the repository's: from a commit to one that has it in its history.
// An annotated tag moved is none (prdomain.RefUpdated), though merge-base would look
// through it, so one cat-file says what kind each end is: a line each, which
// for an object that isn't there is not a kind.
func (h *Handler) fastForwards(ctx context.Context, repoDir, old, sha string) bool {
	git := func(stdin string, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, h.git, args...) //nolint:gosec // G204: the git binary found on PATH, given SHAs
		cmd.Env = append(gitEnv(h.dir), "GIT_DIR="+repoDir, "GIT_ALTERNATE_OBJECT_DIRECTORIES="+filepath.Join(h.pushDir(), "objects"))
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.Output()
		return string(out), err
	}
	if _, err := git("", "merge-base", "--is-ancestor", old, sha); err != nil {
		return false
	}
	kinds, err := git(old+"\n"+sha+"\n", "cat-file", "--batch-check=%(objecttype)")
	return err == nil && kinds == gitmodel.KindCommit+"\n"+gitmodel.KindCommit+"\n"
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
