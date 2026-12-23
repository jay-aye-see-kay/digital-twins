package prdomain

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// A file written or deleted through the contents API (card 111,
// docs/domain-git.md#contents): REST's create-or-update-file-contents and
// delete-file. Each is one commit on a branch, made by GitHub for the caller
// as a push of that commit would be: the branch moves, pushed_at moves, and
// the pull requests whose head it is react as to any push (BranchMove).

// The contents event types.
const (
	TypeFileCommitted eventlog.Type = "file_committed"
	TypeFileDeleted   eventlog.Type = "file_deleted"
)

func contentsPayloads() []eventlog.Payload {
	return []eventlog.Payload{FileCommitted{}, FileDeleted{}, BranchCommitted{}}
}

// Contents refusals, each wrapped beside the eventlog sentinel that
// classifies it.
var (
	// ErrBranchMissing is a write to a branch that isn't there (captured
	// git-rest 275: 404 "Branch no-such-branch not found").
	ErrBranchMissing = errors.New("branch not found")
	// ErrSHARequired is an update of a file that is there without the SHA
	// of the blob it replaces (captured 272: 422 "sha" wasn't supplied).
	ErrSHARequired = errors.New("sha required")
	// ErrSHAMismatch is a write whose SHA isn't the file's blob, or a
	// delete with none (captured 271, 292, 294 and 295: 409 "<path> does
	// not match <sha>").
	ErrSHAMismatch = errors.New("sha does not match")
	// ErrContentsUnmodelled is a contents write whose answer the twin does
	// not model: a directory, a SHA or delete for a missing file, a non-admin
	// writing to a protected branch or an empty repository's other branch.
	ErrContentsUnmodelled = errors.New("contents write not modelled")
)

// FileCommitted is someone with write creating or replacing one file on a
// branch: a commit whose parent is the branch's tip (or, in an empty
// repository, the first commit), dated when GitHub made it, whatever dates
// the caller sent (captured git-rest 269). Its committer is the caller unless
// given, and its author the committer unless given (GitHub's docs; captured
// with neither, 266, and both, 269). SHA is the blob it replaces, required
// when the file is there.
type FileCommitted struct {
	Repo          string  `json:"repo"`
	Branch        string  `json:"branch"`
	Path          string  `json:"path"`
	ContentBase64 string  `json:"content_base64"`
	SHA           string  `json:"sha,omitempty"`
	Message       string  `json:"message"`
	Author        *Person `json:"author,omitempty"`
	Committer     *Person `json:"committer,omitempty"`
}

// FileDeleted is someone with write deleting one file from a branch: a
// commit as FileCommitted's, without the file. SHA must be its blob.
type FileDeleted struct {
	Repo      string  `json:"repo"`
	Branch    string  `json:"branch"`
	Path      string  `json:"path"`
	SHA       string  `json:"sha"`
	Message   string  `json:"message"`
	Author    *Person `json:"author,omitempty"`
	Committer *Person `json:"committer,omitempty"`
}

// EventType implements eventlog.Payload.
func (FileCommitted) EventType() eventlog.Type { return TypeFileCommitted }

// EventType implements eventlog.Payload.
func (FileDeleted) EventType() eventlog.Type { return TypeFileDeleted }

// MovedBranch implements BranchMove.
func (p FileCommitted) MovedBranch() (repo, branch string) { return p.Repo, p.Branch }

// MovedBranch implements BranchMove.
func (p FileDeleted) MovedBranch() (repo, branch string) { return p.Repo, p.Branch }

// fileWrite is what the two events share: one change to one path.
type fileWrite struct {
	repo, branch, path, sha, message string
	author, committer                *Person
	change                           File
	deleting                         bool
}

func (p FileCommitted) write() fileWrite {
	return fileWrite{
		repo: p.Repo, branch: p.Branch, path: p.Path, sha: p.SHA, message: p.Message, author: p.Author, committer: p.Committer,
		change: File{Path: p.Path, ContentBase64: p.ContentBase64},
	}
}

func (p FileDeleted) write() fileWrite {
	return fileWrite{
		repo: p.Repo, branch: p.Branch, path: p.Path, sha: p.SHA, message: p.Message, author: p.Author, committer: p.Committer,
		change: File{Path: p.Path, Delete: true}, deleting: true,
	}
}

// Push is the write as the push of its one commit, with the caller's
// identity for whoever the event leaves out. The projection applies it as
// one.
func (p FileCommitted) Push(caller gitmodel.Identity) CommitsPushed { return p.write().push(caller) }

// Push is the delete as the push of its one commit.
func (p FileDeleted) Push(caller gitmodel.Identity) CommitsPushed { return p.write().push(caller) }

// push is the commit as CommitsPushed has it: GitHub's defaults (the
// committer is the caller, the author the committer) made explicit, as a
// push's are the other way round, and the dates left to the event's time.
func (w fileWrite) push(caller gitmodel.Identity) CommitsPushed {
	committer := &Person{Name: caller.Name, Email: caller.Email}
	if w.committer != nil {
		committer = &Person{Name: w.committer.Name, Email: w.committer.Email}
	}
	author := committer
	if w.author != nil {
		author = &Person{Name: w.author.Name, Email: w.author.Email}
	}
	return CommitsPushed{Repo: w.repo, Branch: w.branch, Commits: []PushedCommit{{
		Message: w.message, Author: author, Committer: committer, Files: []File{w.change},
	}}}
}

func (p FileCommitted) check(d *Domain, ev eventlog.Event) error {
	if _, err := base64.StdEncoding.DecodeString(p.ContentBase64); err != nil {
		return fmt.Errorf("%w: content_base64: %w", eventlog.ErrInvalid, err)
	}
	return d.checkFileWrite(ev, p.write())
}

func (p FileDeleted) check(d *Domain, ev eventlog.Event) error {
	return d.checkFileWrite(ev, p.write())
}

func (p FileCommitted) apply(d *Domain, ev eventlog.Event) { d.applyFileWrite(ev, p.write()) }

func (p FileDeleted) apply(d *Domain, ev eventlog.Event) { d.applyFileWrite(ev, p.write()) }

// checkFileWrite checks a contents write in GitHub's order as far as the
// captures show it: the caller's access, the message, the branch, then the
// SHA against the file.
func (d *Domain) checkFileWrite(ev eventlog.Event, w fileWrite) error {
	a, err := d.repoAccess(ev, w.repo, orgdomain.Write)
	if err != nil {
		return err
	}
	if strings.TrimSpace(w.message) == "" {
		return fmt.Errorf("%w: a contents write with no message", eventlog.ErrInvalid)
	}
	if !gitmodel.ValidPath(w.path) {
		return fmt.Errorf("%w: %w: the path %q", eventlog.ErrInvalid, ErrContentsUnmodelled, w.path)
	}
	for _, per := range []*Person{w.author, w.committer} {
		if per != nil && (per.Name == "" || per.Email == "") {
			return fmt.Errorf("%w: %w: an author or committer without a name and an email", eventlog.ErrInvalid, ErrContentsUnmodelled)
		}
	}
	store := d.git(a.rs)
	tip, ok := store.Tip(w.branch)
	switch {
	case !ok && store.Empty() && !w.deleting && w.branch == a.info.DefaultBranch:
		// The first commit of an empty repository (captured: new-repos 55).
	case !ok && store.Empty():
		return fmt.Errorf("%w: %w: %s is empty", eventlog.ErrInvalid, ErrContentsUnmodelled, w.repo)
	case !ok:
		return fmt.Errorf("%w: %w: branch %q in %s", eventlog.ErrReference, ErrBranchMissing, w.branch, w.repo)
	}
	if ok && a.rs.protected(w.branch) && !a.perm.AtLeast(orgdomain.Admin) {
		// The twin models the admin bypass (captured: merge-gate 048,
		// git-rest 261), not the rule-specific refusal response.
		return fmt.Errorf("%w: %w: a write to the protected branch %q", eventlog.ErrInvalid, ErrContentsUnmodelled, w.branch)
	}
	if err := fileSHA(tip, w); err != nil {
		return err
	}
	if ev.At.Before(a.info.SetUpAt) {
		// As for a push (CommitsPushed.check): nothing is written before
		// GitHub has set the repository up.
		return fmt.Errorf("%w: a contents write to %s before GitHub finishes creating it", eventlog.ErrInvalid, w.repo)
	}
	id, ok := d.org.AccountID(ev.Actor)
	if !ok {
		return fmt.Errorf("%w: %q has no account to commit as", eventlog.ErrNotAllowed, ev.Actor)
	}
	p := w.push(ActorIdentity(ev.Actor, id))
	if _, err := store.PlanPush(p.Branch, "", false, p.Specs(ActorIdentity(ev.Actor, id), ev.At)); err != nil {
		return planError(err)
	}
	return nil
}

// fileSHA checks the SHA a write names against the file at the branch's tip
// (nil in an empty repository).
func fileSHA(tip *gitmodel.Commit, w fileWrite) error {
	var (
		content string
		there   bool
	)
	if tip != nil {
		content, there = tip.Files[w.path]
		if !there && hasDir(tip, w.path) {
			return fmt.Errorf("%w: %w: %q is a directory", eventlog.ErrInvalid, ErrContentsUnmodelled, w.path)
		}
	}
	switch {
	case !there && w.sha != "", !there && w.deleting:
		return fmt.Errorf("%w: %w: a SHA for %q, which isn't there", eventlog.ErrInvalid, ErrContentsUnmodelled, w.path)
	case !there:
		return nil
	case w.sha == "" && !w.deleting:
		return fmt.Errorf("%w: %w: %q is there", eventlog.ErrInvalid, ErrSHARequired, w.path)
	case w.sha != gitmodel.BlobSHA(content):
		return fmt.Errorf("%w: %w: %s does not match %s", eventlog.ErrInvalid, ErrSHAMismatch, w.path, w.sha)
	}
	return nil
}

// hasDir reports whether a commit's tree has a directory at path.
func hasDir(c *gitmodel.Commit, path string) bool {
	for p := range c.Files {
		if strings.HasPrefix(p, path+"/") {
			return true
		}
	}
	return false
}

func (d *Domain) applyFileWrite(ev eventlog.Event, w fileWrite) {
	id, _ := d.org.AccountID(ev.Actor)
	w.push(ActorIdentity(ev.Actor, id)).apply(d, ev)
}

// TypeBranchCommitted is GraphQL's createCommitOnBranch.
const TypeBranchCommitted eventlog.Type = "branch_committed"

// ErrHeadMoved is a createCommitOnBranch whose expectedHeadOid isn't the
// branch's tip. GitHub refuses it; its answer isn't captured (git-graphql,
// card 051 part 2).
var ErrHeadMoved = errors.New("the branch's head is not the expected one")

// BranchCommitted is someone with write making one commit on a branch with
// GraphQL's createCommitOnBranch (card 111): files added or replaced and
// files deleted, on the tip ExpectedHeadOID names. The viewer authors it and
// GitHub commits it, as for the commits GitHub makes for a caller in the web
// UI (believed: the mutation isn't recorded, and GitHub's docs say the
// commit is signed by GitHub). The message is the headline, and the body
// after a blank line.
type BranchCommitted struct {
	Repo           string   `json:"repo"`
	Branch         string   `json:"branch"`
	ExpectedHeadID string   `json:"expected_head_oid"`
	Headline       string   `json:"headline"`
	Body           string   `json:"body,omitempty"`
	Additions      []File   `json:"additions,omitempty"`
	Deletions      []string `json:"deletions,omitempty"`
}

// EventType implements eventlog.Payload.
func (BranchCommitted) EventType() eventlog.Type { return TypeBranchCommitted }

// MovedBranch implements BranchMove.
func (p BranchCommitted) MovedBranch() (repo, branch string) { return p.Repo, p.Branch }

// Message is the commit's message.
func (p BranchCommitted) Message() string {
	if p.Body == "" {
		return p.Headline
	}
	return p.Headline + "\n\n" + p.Body
}

// Push is the commit as the push of it, authored by the caller and
// committed by GitHub.
func (p BranchCommitted) Push(caller gitmodel.Identity) CommitsPushed {
	files := make([]File, 0, len(p.Additions)+len(p.Deletions))
	for _, f := range p.Additions {
		files = append(files, File{Path: f.Path, ContentBase64: f.ContentBase64})
	}
	for _, path := range p.Deletions {
		files = append(files, File{Path: path, Delete: true})
	}
	gh := GitHubIdentity()
	return CommitsPushed{Repo: p.Repo, Branch: p.Branch, Commits: []PushedCommit{{
		Message: p.Message(), Author: &Person{Name: caller.Name, Email: caller.Email},
		Committer: &Person{Name: gh.Name, Email: gh.Email}, Files: files,
	}}}
}

func (p BranchCommitted) check(d *Domain, ev eventlog.Event) error {
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Write)
	if err != nil {
		return err
	}
	if strings.TrimSpace(p.Headline) == "" {
		return fmt.Errorf("%w: %w: a commit with no headline", eventlog.ErrInvalid, ErrContentsUnmodelled)
	}
	store := d.git(a.rs)
	tip, ok := store.Tip(p.Branch)
	if !ok {
		return fmt.Errorf("%w: %w: branch %q in %s", eventlog.ErrReference, ErrBranchMissing, p.Branch, p.Repo)
	}
	if tip.SHA != p.ExpectedHeadID {
		return fmt.Errorf("%w: %w: %s's tip is %s, not %s", eventlog.ErrInvalid, ErrHeadMoved, p.Branch, tip.SHA, p.ExpectedHeadID)
	}
	if a.rs.protected(p.Branch) && !a.perm.AtLeast(orgdomain.Admin) {
		return fmt.Errorf("%w: %w: a commit on the protected branch %q", eventlog.ErrInvalid, ErrContentsUnmodelled, p.Branch)
	}
	seen := map[string]bool{}
	for _, f := range p.Additions {
		if _, err := base64.StdEncoding.DecodeString(f.ContentBase64); err != nil {
			return fmt.Errorf("%w: %w: the contents of %q: %w", eventlog.ErrInvalid, ErrContentsUnmodelled, f.Path, err)
		}
		if err := checkChangedPath(tip, f.Path, false, seen); err != nil {
			return err
		}
	}
	for _, path := range p.Deletions {
		if err := checkChangedPath(tip, path, true, seen); err != nil {
			return err
		}
	}
	id, ok := d.org.AccountID(ev.Actor)
	if !ok {
		return fmt.Errorf("%w: %q has no account to commit as", eventlog.ErrNotAllowed, ev.Actor)
	}
	caller := ActorIdentity(ev.Actor, id)
	push := p.Push(caller)
	if _, err := store.PlanPush(push.Branch, "", false, push.Specs(caller, ev.At)); err != nil {
		return planError(err)
	}
	return nil
}

// checkChangedPath refuses a path GitHub's answer to isn't known: one
// repeated (GitHub's docs: a validation error), not a file's, or deleted
// and not there.
func checkChangedPath(tip *gitmodel.Commit, path string, deleting bool, seen map[string]bool) error {
	_, there := tip.Files[path]
	switch {
	case seen[path]:
		return fmt.Errorf("%w: %w: %q changed twice", eventlog.ErrInvalid, ErrContentsUnmodelled, path)
	case !gitmodel.ValidPath(path):
		return fmt.Errorf("%w: %w: the path %q", eventlog.ErrInvalid, ErrContentsUnmodelled, path)
	case hasDir(tip, path):
		return fmt.Errorf("%w: %w: %q is a directory", eventlog.ErrInvalid, ErrContentsUnmodelled, path)
	case deleting && !there:
		return fmt.Errorf("%w: %w: a deletion of %q, which isn't there", eventlog.ErrInvalid, ErrContentsUnmodelled, path)
	}
	seen[path] = true
	return nil
}

func (p BranchCommitted) apply(d *Domain, ev eventlog.Event) {
	id, _ := d.org.AccountID(ev.Actor)
	p.Push(ActorIdentity(ev.Actor, id)).apply(d, ev)
}
