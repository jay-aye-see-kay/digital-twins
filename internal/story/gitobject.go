package story

import (
	"encoding/base64"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// Git objects made directly, as a client of the Git Data API makes them
// (card 108): each is dated at the cursor in UTC, by the repository's actor.

// DataCommit commits one file to branch the way a Git Data API client does:
// a blob, a tree over the tip's, a commit on the tip, and the branch's ref
// moved to it (a fast-forward).
func (r *RepoRef) DataCommit(branch, message, path, content string) *RepoRef {
	tip, ok := r.w.refSHA(r.name, branch)
	if !ok {
		return r
	}
	blob, ok := r.object(prdomain.BlobCreated{Repo: r.name, Content: base64.StdEncoding.EncodeToString([]byte(content))})
	if !ok {
		return r
	}
	tree, ok := r.object(prdomain.TreeCreated{Repo: r.name, BaseTree: tip, Entries: []prdomain.TreeEntrySpec{
		{Path: path, Mode: "100644", Type: "blob", SHA: blob},
	}})
	if !ok {
		return r
	}
	who := r.signature()
	commit, ok := r.object(prdomain.CommitCreated{Repo: r.name, Message: message, Tree: tree, Parents: []string{tip}, Author: who, Committer: who})
	if ok {
		r.w.emit(r.actor, prdomain.RefUpdated{Repo: r.name, Ref: "refs/heads/" + branch, SHA: commit})
	}
	return r
}

// AnnotatedTag makes a tag object on what target points at and the ref
// refs/tags/name to it.
func (r *RepoRef) AnnotatedTag(name, target, message string) *RepoRef {
	sha, ok := r.w.refSHA(r.name, target)
	if !ok {
		return r
	}
	tag, ok := r.object(prdomain.TagCreated{Repo: r.name, Tag: name, Message: message, Object: sha, Tagger: r.signature()})
	if ok {
		r.w.emit(r.actor, prdomain.RefCreated{Repo: r.name, Ref: "refs/tags/" + name, SHA: tag})
	}
	return r
}

// signature is the repository's actor at the cursor, as GitHub names a
// user in an object it makes for them.
func (r *RepoRef) signature() prdomain.GitSignature {
	pd, ok := r.w.replayed("name " + r.actor + " in")
	if !ok {
		return prdomain.GitSignature{}
	}
	id, ok := pd.Identity(r.actor)
	if !ok {
		r.w.failf("no account %q to make an object as", r.actor)
	}
	return prdomain.GitSignature{Name: id.Name, Email: id.Email, Date: r.w.line.Now().UTC().Format(time.RFC3339)}
}

// object emits an object event and returns the SHA of the object it
// answers with.
func (r *RepoRef) object(p prdomain.GitObjectEvent) (string, bool) {
	pd, ok := r.w.replayed("build a " + string(p.EventType()) + " in")
	if !ok {
		return "", false
	}
	sha, err := pd.GitObjectSHA(p)
	if err != nil {
		r.w.fail(fmt.Errorf("%w: %s: %w", ErrStory, p.EventType(), err))
		return "", false
	}
	r.w.emit(r.actor, p)
	return sha, r.w.ok()
}

// Recommit makes a commit object of parent's tree on parent (a commit SHA),
// as a Git Data API client does with git/commits, by the repository's actor
// with the dates given, and returns its SHA ("" once the story has failed).
// It moves no ref: PointRef does, as git/refs does.
func (r *RepoRef) Recommit(parent, message string, authored, committed time.Time) string {
	pd, ok := r.w.replayed("find commit " + parent + " of " + r.name + " in")
	if !ok {
		return ""
	}
	c, ok := pd.Git(r.name).Commit(parent)
	if !ok {
		r.w.failf("no commit %s in %s to recommit", parent, r.name)
		return ""
	}
	author, committer := r.signature(), r.signature()
	author.Date, committer.Date = authored.UTC().Format(time.RFC3339), committed.UTC().Format(time.RFC3339)
	sha, _ := r.object(prdomain.CommitCreated{Repo: r.name, Message: message, Tree: c.Tree, Parents: []string{parent}, Author: author, Committer: committer})
	return sha
}

// RefSHA is where a ref of the repository points now: a branch by its
// short name, or any ref in full.
func (r *RepoRef) RefSHA(ref string) string {
	sha, _ := r.w.refSHA(r.name, ref)
	return sha
}

// PointRef moves a ref to a SHA, a fast-forward unless force.
func (r *RepoRef) PointRef(full, sha string, force bool) *RepoRef {
	r.w.emit(r.actor, prdomain.RefUpdated{Repo: r.name, Ref: full, SHA: sha, Force: force})
	return r
}

// GitDataCommit commits files the way a Git Data API client does: a blob
// for each file, in path order (held content too: a client that posts every
// file makes the same blob again), a tree over from's with each file written and each of
// deletes removed, a commit on from by the actor as author and committer
// at (its zone kept), and then the branch: made if it isn't there,
// moved if it is. from is a branch or a ref in full.
func (r *RepoRef) GitDataCommit(branch, from, message string, at time.Time, files map[string][]byte, deletes []string) *RepoRef {
	parent, ok := r.w.refSHA(r.name, from)
	if !ok {
		return r
	}
	pd, ok := r.w.replayed("commit to " + branch + " of " + r.name + " in")
	if !ok {
		return r
	}
	var entries []prdomain.TreeEntrySpec
	for _, p := range slices.Sorted(maps.Keys(files)) {
		sha, ok := r.object(prdomain.BlobCreated{Repo: r.name, Content: base64.StdEncoding.EncodeToString(files[p])})
		if !ok {
			return r
		}
		entries = append(entries, prdomain.TreeEntrySpec{Path: p, Mode: string(gitmodel.ModeFile), Type: gitmodel.KindBlob, SHA: sha})
	}
	for _, p := range deletes {
		entries = append(entries, prdomain.TreeEntrySpec{Path: p, Mode: string(gitmodel.ModeFile), Type: gitmodel.KindBlob, Delete: true})
	}
	slices.SortStableFunc(entries, func(a, b prdomain.TreeEntrySpec) int { return strings.Compare(a.Path, b.Path) })
	c, ok := pd.Git(r.name).Commit(parent)
	if !ok {
		r.w.failf("no commit %s in %s", parent, r.name)
		return r
	}
	tree, ok := r.object(prdomain.TreeCreated{Repo: r.name, BaseTree: c.Tree, Entries: entries})
	if !ok {
		return r
	}
	who := r.signature()
	who.Date = at.Format(time.RFC3339)
	commit, ok := r.object(prdomain.CommitCreated{Repo: r.name, Message: message, Tree: tree, Parents: []string{parent}, Author: who, Committer: who})
	if !ok {
		return r
	}
	if _, exists := pd.RefSHA(r.name, "refs/heads/"+branch); exists {
		r.w.emit(r.actor, prdomain.RefUpdated{Repo: r.name, Ref: "refs/heads/" + branch, SHA: commit})
	} else {
		r.w.emit(r.actor, prdomain.RefCreated{Repo: r.name, Ref: "refs/heads/" + branch, SHA: commit})
	}
	return r
}
