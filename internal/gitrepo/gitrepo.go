// Package gitrepo writes a repository's state into a real bare git
// repository, so real git can serve it (docs/git.md).
//
// The objects are the ones internal/gitmodel hashes: Write puts their bytes on
// disk, zlib-compressed as loose objects, so every SHA the APIs report is the
// one git reads. Write is a sync, not a build: it adds the objects that
// aren't there yet and rewrites every ref, so a repository written after each
// change follows the twin, moved and deleted branches included. Objects are
// never removed (git's own gc would, later; a force push's old commits stay,
// as on GitHub until its gc).
//
// Nothing here reads the clock or depends on map order: the same snapshot
// writes the same bytes.
package gitrepo

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// Sentinel errors.
var (
	// ErrSnapshot means a snapshot can't be written: a ref to a commit it
	// doesn't hold, a bad ref name, or a branch that doesn't make a ref.
	ErrSnapshot = errors.New("invalid repository snapshot")
	// ErrWrite means the file system refused.
	ErrWrite = errors.New("write repository")
)

// Ref is a ref and the commit it points at.
type Ref struct {
	Name string // in full: refs/heads/main, refs/pull/1/head
	SHA  string
}

// Snapshot is what a repository holds at one moment.
type Snapshot struct {
	// Head is the branch HEAD names (the default branch). It needn't exist:
	// an empty repository's HEAD names a branch with no commits yet.
	Head string
	// Refs are every ref, in any order.
	Refs []Ref
	// Commits are every commit to write, in any order. Every commit a ref or
	// a parent names must be here or already on disk.
	Commits []*gitmodel.Commit
	// Objects are objects no commit holds (blobs, trees and tags made
	// directly), each written as it is.
	Objects []gitmodel.Object
}

// config is the repository's configuration. The upload-pack settings make
// git advertise what GitHub advertises where git can (observed 2026-11-30 on
// github.com: allow-tip-sha1-in-want, allow-reachable-sha1-in-want and filter
// in v0, "fetch=shallow wait-for-done filter" and "ls-refs=unborn" in v2).
// pack.threads = 1 makes a pack's bytes depend only on the objects.
const config = `[core]
	repositoryformatversion = 0
	filemode = true
	bare = true
[uploadpack]
	allowTipSHA1InWant = true
	allowReachableSHA1InWant = true
	allowFilter = true
	allowAnySHA1InWant = false
[lsrefs]
	unborn = advertise
[pack]
	threads = 1
[receive]
	denyCurrentBranch = refuse
[gc]
	auto = 0
`

// Write makes dir a bare repository holding snap: it creates the repository
// if need be, writes the objects not yet there, and replaces every ref and
// HEAD. It must not run while git reads dir.
func Write(dir string, snap Snapshot) error {
	if err := validate(snap); err != nil {
		return err
	}
	if err := initRepo(dir); err != nil {
		return err
	}
	for _, c := range sorted(snap.Commits) {
		if err := writeCommit(dir, c); err != nil {
			return err
		}
	}
	for _, o := range snap.Objects {
		if err := writeObject(dir, o); err != nil {
			return err
		}
	}
	for _, r := range snap.Refs {
		if !exists(objectPath(dir, r.SHA)) {
			return fmt.Errorf("%w: %s points at %s, which isn't in the snapshot or the repository", ErrSnapshot, r.Name, r.SHA)
		}
	}
	if err := writeRefs(dir, snap.Refs); err != nil {
		return err
	}
	return writeFile(dir, "HEAD", []byte("ref: refs/heads/"+snap.Head+"\n"))
}

// Borrow makes dir, which must not be there, a bare repository with the refs of
// the one at from, reading that one's objects and never writing to it: git may
// be let loose on it and it thrown away.
func Borrow(dir, from string) error {
	from, err := filepath.Abs(from)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrWrite, err)
	}
	if err := initRepo(dir); err != nil {
		return err
	}
	for _, name := range []string{"HEAD", "packed-refs"} {
		data, err := os.ReadFile(filepath.Join(from, name)) //nolint:gosec // G304: a repository this package wrote
		if err != nil {
			return fmt.Errorf("%w: %w", ErrWrite, err)
		}
		if err := writeFile(dir, name, data); err != nil {
			return err
		}
	}
	return writeFile(dir, "objects/info/alternates", []byte(filepath.Join(from, "objects")+"\n"))
}

func validate(snap Snapshot) error {
	if !validRef("refs/heads/" + snap.Head) {
		return fmt.Errorf("%w: HEAD branch %q", ErrSnapshot, snap.Head)
	}
	names := map[string]bool{}
	for _, r := range snap.Refs {
		if !validRef(r.Name) || len(r.SHA) != 40 {
			return fmt.Errorf("%w: ref %q at %q", ErrSnapshot, r.Name, r.SHA)
		}
		if names[r.Name] {
			return fmt.Errorf("%w: ref %q twice", ErrSnapshot, r.Name)
		}
		names[r.Name] = true
	}
	return nil
}

// validRef is a conservative check of git's ref name rules (git
// check-ref-format): under refs/, no empty, "." or ".lock" components, none
// of git's special characters.
func validRef(name string) bool {
	if !strings.HasPrefix(name, "refs/") || strings.Contains(name, "..") || strings.Contains(name, "@{") || strings.HasSuffix(name, ".") {
		return false
	}
	if strings.ContainsAny(name, " ~^:?*[\\\x7f") {
		return false
	}
	for _, r := range name {
		if r < 0x20 {
			return false
		}
	}
	for seg := range strings.SplitSeq(name, "/") {
		if seg == "" || strings.HasPrefix(seg, ".") || strings.HasSuffix(seg, ".lock") {
			return false
		}
	}
	return true
}

// sorted orders commits by SHA, so the write order (and so any partial
// result) doesn't depend on the caller's.
func sorted(cs []*gitmodel.Commit) []*gitmodel.Commit {
	out := slices.Clone(cs)
	slices.SortFunc(out, func(a, b *gitmodel.Commit) int { return strings.Compare(a.SHA, b.SHA) })
	return out
}

func initRepo(dir string) error {
	if exists(filepath.Join(dir, "HEAD")) {
		return nil
	}
	for _, d := range []string{"objects/info", "objects/pack", "refs/heads", "refs/tags", "info"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o750); err != nil {
			return fmt.Errorf("%w: %w", ErrWrite, err)
		}
	}
	if err := writeFile(dir, "config", []byte(config)); err != nil {
		return err
	}
	if err := writeFile(dir, "description", []byte("Written by the GitHub twin.\n")); err != nil {
		return err
	}
	// HEAD last: its presence is what marks a repository as made.
	return writeFile(dir, "HEAD", []byte("ref: refs/heads/main\n"))
}

// writeCommit writes a commit's objects unless the commit is already there.
// The commit is written last, so its presence means its tree is complete.
func writeCommit(dir string, c *gitmodel.Commit) error {
	if exists(objectPath(dir, c.SHA)) {
		return nil
	}
	var err error
	c.Objects(func(o gitmodel.Object) bool {
		err = writeObject(dir, o)
		return err == nil
	})
	return err
}

func objectPath(dir, sha string) string {
	return filepath.Join(dir, "objects", sha[:2], sha[2:])
}

// writeObject writes a loose object, unless it is there already.
func writeObject(dir string, o gitmodel.Object) error {
	path := objectPath(dir, o.SHA)
	if exists(path) {
		return nil
	}
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	_, _ = zw.Write([]byte(o.Kind + " " + strconv.Itoa(len(o.Body)) + "\x00"))
	_, _ = zw.Write(o.Body)
	if err := zw.Close(); err != nil {
		return fmt.Errorf("%w: compress %s: %w", ErrWrite, o.SHA, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return fmt.Errorf("%w: %w", ErrWrite, err)
	}
	return atomicWrite(path, buf.Bytes(), 0o444)
}

// writeRefs replaces every ref with refs, in packed-refs (sorted, as git
// keeps it). Loose refs would shadow it, so any there are removed; Write
// never makes them, but git might have.
func writeRefs(dir string, refs []Ref) error {
	refs = slices.Clone(refs)
	slices.SortFunc(refs, func(a, b Ref) int { return strings.Compare(a.Name, b.Name) })
	var b strings.Builder
	b.WriteString("# pack-refs with: peeled fully-peeled sorted \n")
	for _, r := range refs {
		b.WriteString(r.SHA + " " + r.Name + "\n")
	}
	if err := writeFile(dir, "packed-refs", []byte(b.String())); err != nil {
		return err
	}
	return removeLooseRefs(filepath.Join(dir, "refs"))
}

func removeLooseRefs(root string) error {
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("%w: %w", ErrWrite, err)
	}
	for _, f := range files {
		if err := os.Remove(f); err != nil {
			return fmt.Errorf("%w: %w", ErrWrite, err)
		}
	}
	return nil
}

func writeFile(dir, name string, data []byte) error {
	return atomicWrite(filepath.Join(dir, name), data, 0o644)
}

// atomicWrite writes a file by renaming a temporary one over it, so a reader
// sees the old file or the new one, never part of one.
func atomicWrite(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-")
	if err != nil {
		return fmt.Errorf("%w: %w", ErrWrite, err)
	}
	name := tmp.Name()
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr, os.Chmod(name, mode)); err != nil {
		_ = os.Remove(name)
		return fmt.Errorf("%w: %w", ErrWrite, err)
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return fmt.Errorf("%w: %w", ErrWrite, err)
	}
	return nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
