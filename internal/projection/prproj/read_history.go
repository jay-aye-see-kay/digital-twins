package prproj

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// Commit is the commit a revision names where GitHub reads a commit-ish
// (card 109: list-commits' sha, get-commit's ref, a compare's ends): what
// Resolve finds, an annotated tag peeled to what it tags, or an abbreviated
// SHA of a commit. False if it names no commit.
func (g GitObjects) Commit(name string) (*gitmodel.Commit, bool) {
	o, ok := g.Resolve(name)
	if !ok {
		return g.Store.Abbreviated(name)
	}
	for o.Kind == gitmodel.KindTag {
		t, err := gitmodel.ParseTag(o.Body)
		if err != nil {
			return nil, false
		}
		if o, ok = g.Store.Object(t.Object); !ok {
			return nil, false
		}
	}
	if o.Kind != gitmodel.KindCommit {
		return nil, false
	}
	return g.Store.Commit(o.SHA)
}

// BranchesAt are the branches whose tip is the commit, by name.
func (g GitObjects) BranchesAt(sha string) []string {
	var out []string
	for _, b := range g.Store.Branches() {
		if tip, ok := g.Store.Tip(b); ok && tip.SHA == sha {
			out = append(out, b)
		}
	}
	return out
}

// HistoryFilter is what list-commits filters a history by: a path, the
// author and committer (a login or an email), and committer dates.
type HistoryFilter struct {
	Path, Author, Committer string
	// AuthorEmails, when set, keeps the commits whose author email is any
	// of them, ignoring case (GraphQL's history(author: {emails})).
	AuthorEmails []string
	// Since and Until bound the committer date, inclusive; zero is unbounded.
	Since, Until time.Time
}

// History is the commits reachable from head, newest first as git log walks
// them (gitmodel.Store.Log), that the filter keeps. A login matches a
// commit whose email belongs to that account, and an email matches itself,
// either ignoring case (believed: GitHub documents "GitHub username or email
// address"). The dates are the committer's (believed: git log's --since).
func (r *Reader) History(ctx context.Context, v Viewer, g GitObjects, head string, f HistoryFilter) ([]string, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, sha := range g.Store.Log(head, f.Path) {
		c, _ := g.Store.Commit(sha)
		if !f.Since.IsZero() && c.Committer.When.Before(f.Since) || !f.Until.IsZero() && c.Committer.When.After(f.Until) {
			continue
		}
		if f.AuthorEmails != nil && !slices.ContainsFunc(f.AuthorEmails, func(m string) bool { return strings.EqualFold(m, c.Author.Email) }) {
			continue
		}
		ok, err := e.names(ctx, f.Author, c.Author.Email)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if ok, err = e.names(ctx, f.Committer, c.Committer.Email); err != nil {
			return nil, err
		}
		if ok {
			out = append(out, sha)
		}
	}
	return out, nil
}

// names reports whether who, a login or an email, names the email; an
// empty who names every one.
func (e *env) names(ctx context.Context, who, email string) (bool, error) {
	if who == "" || strings.EqualFold(who, email) {
		return true, nil
	}
	a, err := e.userOfEmail(ctx, email)
	if err != nil {
		return false, err
	}
	return a != nil && strings.EqualFold(a.Login, who), nil
}

// Changes are the files changed from one commit to another, by path, as a
// pull request's are (DiffRange: renames found, patches shown under the
// same caps); an empty from is the empty tree. A file's blob is the new
// side's, a removed file's the old side's, and a submodule's the commit it
// pins.
func (g GitObjects) Changes(from, to string) []File {
	oldC, _ := g.Store.Commit(from)
	newC, _ := g.Store.Commit(to)
	diffs := g.Store.DiffRange(from, to)
	out := make([]File, 0, len(diffs))
	for _, d := range diffs {
		side := newC
		if d.Status == gitmodel.Removed {
			side = oldC
		}
		blob := ""
		if side != nil {
			if content, ok := side.Files[d.Path]; ok {
				blob = content
				if side.ModeOf(d.Path) != gitmodel.ModeGitlink {
					blob = gitmodel.BlobSHA(content)
				}
			}
		}
		out = append(out, File{
			Path: d.Path, Status: string(d.Status), PreviousPath: d.PreviousPath,
			Additions: d.Additions, Deletions: d.Deletions, Patch: shownPatch(d), BlobSHA: blob,
		})
	}
	slices.SortFunc(out, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	return out
}

// CommitFiles are the files a commit changes, against its first parent (the
// empty tree for a root commit), as REST's single commit and GraphQL's
// additions, deletions and changedFilesIfAvailable count them (believed for
// a merge: git show --first-parent).
func (g GitObjects) CommitFiles(c *gitmodel.Commit) []File {
	parent := ""
	if len(c.Parents) > 0 {
		parent = c.Parents[0]
	}
	return g.Changes(parent, c.SHA)
}

// Comparison is two commits compared as GitHub's compare does (git's
// base...head): their merge base, and the commits each has that the other
// lacks, oldest first.
type Comparison struct {
	Base, Head    *gitmodel.Commit
	MergeBase     string
	Ahead, Behind []string
}

// Compare compares base with head; false if they share no history.
func (g GitObjects) Compare(base, head *gitmodel.Commit) (Comparison, bool) {
	mb, ok := g.Store.MergeBase(base.SHA, head.SHA)
	if !ok {
		return Comparison{}, false
	}
	return Comparison{
		Base: base, Head: head, MergeBase: mb,
		Ahead: g.Store.Between(mb, head.SHA), Behind: g.Store.Between(mb, base.SHA),
	}, true
}

// Status is the comparison's status as REST spells it (captured: ahead,
// behind and identical; diverged believed).
func (c Comparison) Status() string {
	switch {
	case len(c.Ahead) == 0 && len(c.Behind) == 0:
		return "identical"
	case len(c.Behind) == 0:
		return "ahead"
	case len(c.Ahead) == 0:
		return "behind"
	}
	return "diverged"
}
