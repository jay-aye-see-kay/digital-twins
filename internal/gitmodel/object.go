// Package gitmodel is the small piece of git the pull request domain needs:
// commits with real SHAs, the trees they hold, branches, ancestry, merge
// bases, line diffs and merges. It is pure and knows nothing about GitHub.
//
// The twin keeps commits as data (docs/domain-pull-requests.md "Commits on a
// PR") and hashes them the way git does, so a SHA the twin reports is the one
// a clone shows; a test checks that against the real git binary. Objects
// yields the bytes, which internal/gitrepo writes into the real repositories
// clones are served from (docs/git.md). Dates come
// from the caller, never the clock: a commit pushed today can be years old.
//
// The pull request domain's validation index and the projection both use a
// Store, so there is one implementation of what a push, a merge base or a
// merge is.
package gitmodel

import (
	"crypto/sha1" //nolint:gosec // G505: git object IDs are SHA-1; this is not a security use
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Sentinel errors.
var (
	// ErrIdentity means a name or email can't be written into a commit.
	ErrIdentity = errors.New("invalid git identity")
	// ErrChange means a file change is invalid: a bad path, the same path
	// twice, or a delete of a file the commit's parent doesn't have.
	ErrChange = errors.New("invalid file change")
	// ErrBranch means a branch operation can't be done: a missing branch, a
	// new branch with nothing to start from, a push that isn't a fast-forward
	// and wasn't forced.
	ErrBranch = errors.New("invalid branch operation")
	// ErrCommit means a commit isn't in the store.
	ErrCommit = errors.New("unknown commit")
)

// Identity is a git name and email.
type Identity struct {
	Name  string
	Email string
}

// Valid reports whether the identity can be written into a commit: git
// refuses an empty name and strips angle brackets and newlines, so the twin
// refuses them rather than hash something else.
func (i Identity) Valid() error {
	for _, s := range []string{i.Name, i.Email} {
		if s == "" || strings.ContainsAny(s, "<>\n\x00") {
			return fmt.Errorf("%w: %q <%q>", ErrIdentity, i.Name, i.Email)
		}
	}
	return nil
}

// NoReplyEmail is the address GitHub gives an account that keeps its email
// private: "<id>+<login>@users.noreply.github.com" (docs/test-org.md).
func NoReplyEmail(accountID int64, login string) string {
	return strconv.FormatInt(accountID, 10) + "+" + login + "@users.noreply.github.com"
}

var noReply = regexp.MustCompile(`^(\d+)\+(.+)@users\.noreply\.github\.com$`)

// ParseNoReplyEmail reads the account's ID and login back from a NoReplyEmail.
func ParseNoReplyEmail(email string) (accountID int64, login string, ok bool) {
	m := noReply.FindStringSubmatch(email)
	if m == nil {
		return 0, "", false
	}
	id, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return 0, "", false
	}
	return id, m[2], true
}

// Signature is an identity at a moment. When keeps its zone, which is part
// of the commit's hash.
type Signature struct {
	Identity
	When time.Time
}

func (s Signature) line() string {
	_, offset := s.When.Zone()
	sign := '+'
	if offset < 0 {
		sign, offset = '-', -offset
	}
	return fmt.Sprintf("%s <%s> %d %c%02d%02d", s.Name, s.Email, s.When.Unix(), sign, offset/3600, offset%3600/60)
}

// Commit is a git commit with the whole tree it points at. Files is path to
// content for every file in the tree; it is shared and must not be changed.
type Commit struct {
	SHA       string
	Tree      string
	Parents   []string
	Author    Signature
	Committer Signature
	// Message has no trailing newline.
	Message string
	Files   map[string]string
	// Modes is the mode of each path in Files that isn't a regular file
	// (ModeFile); nil when all are. A submodule's (ModeGitlink) content in
	// Files is the SHA of the commit it pins, which has no blob.
	Modes map[string]Mode
	// raw is the commit object's exact bytes for a commit made from an
	// object (Store.CommitFromObject), whose message, headers and tree the
	// fields above don't capture byte for byte; nil for a commit built from
	// a spec, whose bytes body computes.
	raw []byte
	// rawObjects are the trees and blobs a commit from an object names, as
	// they were stored (a tree may hold an empty subtree, which Files can't).
	rawObjects []Object
	// line is where the commit is in its history (Store.lineOf), nil until that is known.
	line *line
}

// FromObject reports whether the commit was made from a commit object's
// bytes (Store.CommitFromObject), which its fields don't capture exactly.
func (c *Commit) FromObject() bool { return c.raw != nil }

// HasSignature reports whether the commit's bytes carry a signature (a gpgsig
// header, or gpgsig-sha256): whose, and whether it is any good, the model
// can't say. A commit built from a spec carries none.
func (c *Commit) HasSignature() bool {
	if c.raw == nil {
		return false
	}
	o, err := ParseCommit(c.raw)
	return err == nil && slices.ContainsFunc(o.Extra, func(h Header) bool { return h.Key == "gpgsig" || h.Key == "gpgsig-sha256" })
}

// Raw is a commit made from an object: its bytes, and the trees and blobs
// its tree names as they were stored (children before their tree); nil for a
// commit built from a spec.
func (c *Commit) Raw() (body []byte, objects []Object) { return c.raw, c.rawObjects }

// ModeOf is the mode of a path in the commit's tree.
func (c *Commit) ModeOf(path string) Mode {
	if m, ok := c.Modes[path]; ok {
		return m
	}
	return ModeFile
}

// Change is a file written or deleted by a commit, relative to its first
// parent's tree.
type Change struct {
	Path    string
	Content string
	Delete  bool
	// Mode is the file's mode; empty keeps the parent's mode for a path it
	// has, and is a regular file for a new path. A submodule's Content is
	// the SHA of the commit it pins.
	Mode Mode
}

// CommitSpec is what a push says about one commit: its message, who and when,
// and the files it changes. Its parents come from where it is pushed.
type CommitSpec struct {
	Message   string
	Author    Signature
	Committer Signature
	Changes   []Change
}

// ValidPath reports whether p is a path git can store: relative, no empty,
// "." or ".." segments, no NUL.
func ValidPath(p string) bool {
	if p == "" || strings.ContainsRune(p, 0) || strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/") {
		return false
	}
	for seg := range strings.SplitSeq(p, "/") {
		if seg == "" || seg == "." || seg == ".." || seg == ".git" {
			return false
		}
	}
	return true
}

// newCommit builds a commit on parents (the first parent's tree is
// parentFiles) with the changes applied, and hashes it.
func newCommit(parents []string, parentFiles map[string]string, parentModes map[string]Mode, spec CommitSpec) (*Commit, error) {
	if err := spec.Author.Valid(); err != nil {
		return nil, err
	}
	if err := spec.Committer.Valid(); err != nil {
		return nil, err
	}
	files := make(map[string]string, len(parentFiles)+len(spec.Changes))
	maps.Copy(files, parentFiles)
	modes := maps.Clone(parentModes)
	touched := map[string]bool{}
	for _, ch := range spec.Changes {
		if !ValidPath(ch.Path) {
			return nil, fmt.Errorf("%w: path %q", ErrChange, ch.Path)
		}
		if touched[ch.Path] {
			return nil, fmt.Errorf("%w: %q changed twice in one commit", ErrChange, ch.Path)
		}
		touched[ch.Path] = true
		if ch.Delete {
			if _, ok := files[ch.Path]; !ok {
				return nil, fmt.Errorf("%w: %q is deleted but the commit's parent has no such file", ErrChange, ch.Path)
			}
			delete(files, ch.Path)
			delete(modes, ch.Path)
			continue
		}
		if ch.Mode != "" {
			if ch.Mode.Kind() == "" || ch.Mode == ModeTree || (ch.Mode == ModeGitlink && !ValidSHA(ch.Content)) {
				return nil, fmt.Errorf("%w: %q with mode %q", ErrChange, ch.Path, ch.Mode)
			}
			if modes == nil {
				modes = map[string]Mode{}
			}
			if ch.Mode == ModeFile {
				delete(modes, ch.Path)
			} else {
				modes[ch.Path] = ch.Mode
			}
		}
		files[ch.Path] = ch.Content
	}
	return finish(parents, files, modes, spec.Author, spec.Committer, spec.Message), nil
}

// finish hashes a commit whose tree is already computed.
func finish(parents []string, files map[string]string, modes map[string]Mode, author, committer Signature, message string) *Commit {
	if len(modes) == 0 {
		modes = nil
	}
	c := &Commit{
		Tree: buildTree(files, modes, "", nil), Parents: append([]string(nil), parents...),
		Author: author, Committer: committer, Message: strings.TrimRight(message, "\n"), Files: files, Modes: modes,
	}
	c.SHA = c.hash()
	return c
}

func (c *Commit) hash() string { return objectSHA("commit", c.body()) }

// body is the commit object's bytes.
func (c *Commit) body() []byte {
	if c.raw != nil {
		return c.raw
	}
	var b strings.Builder
	b.WriteString("tree " + c.Tree + "\n")
	for _, p := range c.Parents {
		b.WriteString("parent " + p + "\n")
	}
	b.WriteString("author " + c.Author.line() + "\n")
	b.WriteString("committer " + c.Committer.line() + "\n\n")
	b.WriteString(c.Message + "\n")
	return []byte(b.String())
}

// RootCommit is the initial commit GitHub makes when a repository is created
// with a README: one file, README.md, with no parent, authored by the creator
// and committed by GitHub <noreply@github.com> when it was created
// (captured: new-repos 019, git-rest 303; signed with GitHub's web-flow key,
// which the twin can't reproduce). The README is "# name" with
// no newline, or with a description "# name", a newline, the description and
// a newline (captured: new-repos 021, 27 bytes for "# cap-init-...";
// git-rest 016).
func RootCommit(name, description string, who Signature) *Commit {
	readme := "# " + name
	if description != "" {
		readme += "\n" + description + "\n"
	}
	committer := Signature{Name: "GitHub", Email: "noreply@github.com", When: who.When}
	return finish(nil, map[string]string{"README.md": readme}, nil, who, committer, "Initial commit")
}

func objectSHA(kind string, body []byte) string {
	h := sha1.New() //nolint:gosec // G401: git object IDs are SHA-1
	h.Write([]byte(kind + " " + strconv.Itoa(len(body)) + "\x00"))
	h.Write(body)
	return hex.EncodeToString(h.Sum(nil))
}

// BlobSHA is the git object ID of a file's content.
func BlobSHA(content string) string { return objectSHA("blob", []byte(content)) }

// TreeSHA is the git object ID of the root tree holding files (path to
// content), with directories as nested trees. The empty tree is git's.
func TreeSHA(files map[string]string) string {
	return buildTree(files, nil, "", nil)
}

// Object is a git object as git stores it: its kind ("blob", "tree" or
// "commit"), its ID, and its body (without the "kind size\x00" header).
type Object struct {
	Kind string
	SHA  string
	Body []byte
}

// Objects yields every object the commit needs that its tree holds and then
// the commit itself, last: blobs before the trees that name them and trees
// before their parents, so a writer that stops part way never leaves an
// object naming one that isn't written. An object may be yielded more than
// once (two paths with the same content). The bytes are the ones the SHAs
// were computed from, so a written object has the ID the APIs report.
func (c *Commit) Objects(yield func(Object) bool) {
	stopped := false
	emit := func(o Object) {
		if !stopped && !yield(o) {
			stopped = true
		}
	}
	if c.raw != nil {
		for _, o := range c.rawObjects {
			emit(o)
		}
	} else {
		buildTree(c.Files, c.Modes, "", emit)
	}
	if !stopped {
		yield(Object{Kind: "commit", SHA: c.SHA, Body: c.body()})
	}
}

// leaf is a file's mode (regular if none was given) and the ID its tree
// entry names: its blob, passed to emit if emit isn't nil, or for a
// submodule the commit it pins, which is its content.
func leaf(content string, mode Mode, emit func(Object)) (Mode, string) {
	if mode == "" {
		mode = ModeFile
	}
	if mode == ModeGitlink {
		return mode, content
	}
	sha := BlobSHA(content)
	if emit != nil {
		emit(Object{Kind: "blob", SHA: sha, Body: []byte(content)})
	}
	return mode, sha
}

// buildTree hashes the tree for the paths under prefix (which ends in "/" or
// is empty), passing each blob and tree it makes to emit if emit isn't nil.
func buildTree(files map[string]string, modes map[string]Mode, prefix string, emit func(Object)) string {
	type entry struct {
		name string
		dir  bool
		mode Mode
		sha  string
	}
	var entries []entry
	dirs := map[string]bool{}
	for p, content := range files {
		rest, ok := strings.CutPrefix(p, prefix)
		if !ok {
			continue
		}
		if dir, _, isDir := strings.Cut(rest, "/"); isDir {
			if !dirs[dir] {
				dirs[dir] = true
				entries = append(entries, entry{name: dir, dir: true})
			}
			continue
		}
		mode, sha := leaf(content, modes[p], emit)
		entries = append(entries, entry{name: rest, mode: mode, sha: sha})
	}
	key := func(e entry) string {
		if e.dir {
			return e.name + "/" // git sorts a directory as if its name ended in a slash
		}
		return e.name
	}
	slices.SortFunc(entries, func(a, b entry) int { return strings.Compare(key(a), key(b)) })
	var body []byte
	for _, e := range entries {
		mode := string(e.mode)
		if e.dir {
			mode = string(ModeTree)
			e.sha = buildTree(files, modes, prefix+e.name+"/", emit)
		}
		raw, err := hex.DecodeString(e.sha)
		if err != nil {
			panic(err) // e.sha came from hex.EncodeToString
		}
		body = append(body, mode+" "+e.name+"\x00"...)
		body = append(body, raw...)
	}
	sha := objectSHA("tree", body)
	if emit != nil {
		emit(Object{Kind: "tree", SHA: sha, Body: body})
	}
	return sha
}

// TemplateCommit is the root commit a repository made from a template
// starts a branch with: the template branch tip's files and modes, with no
// parent, "Initial commit", authored by who and committed by GitHub
// <noreply@github.com> at the same moment (believed, as RootCommit's
// identities; orgdomain.RepoGenerated).
func TemplateCommit(files map[string]string, modes map[string]Mode, who Signature) *Commit {
	committer := Signature{Name: "GitHub", Email: "noreply@github.com", When: who.When}
	return finish(nil, files, modes, who, committer, "Initial commit")
}
