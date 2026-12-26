package gitmodel

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// Store is one repository's commits and branches. Reads and plans never
// change it; the caller records a plan with Add and SetBranch, so a domain's
// Check can plan a push without changing anything.
type Store struct {
	commits  map[string]*Commit
	branches map[string]string
	// refs are every ref outside refs/heads/, by full name (store_refs.go).
	refs map[string]string
	// anc memoises ancestors: a commit's parents never change, so its
	// ancestors don't, until a commit is added that one was waiting for.
	anc map[string]map[string]bool
	// loose are the objects PutObject recorded; derived indexes the trees
	// and blobs of the commits by SHA, built when Object first needs it.
	loose   map[string]Object
	derived map[string]Object
}

// NewStore returns an empty store.
func NewStore() *Store {
	return &Store{commits: map[string]*Commit{}, branches: map[string]string{}, anc: map[string]map[string]bool{}}
}

// Add records a commit. Its parents must already be there.
func (s *Store) Add(c *Commit) {
	s.commits[c.SHA] = c
	clear(s.anc)
	s.derived = nil
}

// SetBranch points a branch at a commit, creating it if need be.
func (s *Store) SetBranch(name, sha string) { s.branches[name] = sha }

// DeleteBranch removes a branch; its commits stay (as in git, until a gc).
func (s *Store) DeleteBranch(name string) { delete(s.branches, name) }

// Commit returns a commit by SHA.
func (s *Store) Commit(sha string) (*Commit, bool) {
	c, ok := s.commits[sha]
	return c, ok
}

// Tip returns the commit a branch points at.
func (s *Store) Tip(branch string) (*Commit, bool) {
	sha, ok := s.branches[branch]
	if !ok {
		return nil, false
	}
	c, ok := s.commits[sha]
	return c, ok
}

// Branches lists the branch names, sorted.
func (s *Store) Branches() []string { return slices.Sorted(maps.Keys(s.branches)) }

// Commits lists every commit's SHA, sorted.
func (s *Store) Commits() []string { return slices.Sorted(maps.Keys(s.commits)) }

// Empty reports whether the store has no branches.
func (s *Store) Empty() bool { return len(s.branches) == 0 }

// Fetch copies into s every commit reachable from sha in src that s doesn't
// have, parents first, as a git fetch does: how a fork starts from its
// source's history, and how a pull request's base repository gets the
// commits of a head in a fork (GitHub's refs/pull/N/head). A commit already
// there is the same commit (its SHA is its content), so it is left alone.
// It returns the commits added, oldest first.
func (s *Store) Fetch(src *Store, sha string) []*Commit {
	var missing []*Commit
	seen := map[string]bool{}
	stack := []string{sha}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[cur] || s.commits[cur] != nil {
			continue
		}
		seen[cur] = true
		c, ok := src.commits[cur]
		if !ok {
			continue // not in src either: nothing to fetch
		}
		missing = append(missing, c)
		stack = append(stack, c.Parents...)
	}
	// Parents before children: a commit's committer date is no guide (it can
	// be older than its parent's), so order by ancestry.
	added := make([]*Commit, 0, len(missing))
	done := map[string]bool{}
	var visit func(c *Commit)
	visit = func(c *Commit) {
		if done[c.SHA] {
			return
		}
		done[c.SHA] = true
		for _, p := range c.Parents {
			if pc, ok := src.commits[p]; ok && seen[p] {
				visit(pc)
			}
		}
		added = append(added, c)
	}
	slices.SortFunc(missing, func(a, b *Commit) int { return strings.Compare(a.SHA, b.SHA) })
	for _, c := range missing {
		visit(c)
	}
	for _, c := range added {
		s.Add(c)
	}
	return added
}

// PlanPush plans pushing commits to a branch and returns them, oldest first,
// without recording them. The first commit's parent is where the branch is:
//
//   - an existing branch is fast-forwarded, and from must be empty;
//   - an existing branch with force is reset onto the tip of from, which
//     replaces whatever it held (a force push, as after a rebase);
//   - a new branch starts at the tip of from;
//   - a new branch in a repository with no branches, and no from, starts
//     with a commit that has no parent.
func (s *Store) PlanPush(branch, from string, force bool, specs []CommitSpec) ([]*Commit, error) {
	parent, err := s.pushParent(branch, from, force)
	if err != nil {
		return nil, err
	}
	var parents []string
	var files map[string]string
	var modes map[string]Mode
	if parent != nil { // nil: the first commit of a repository with no history
		parents, files, modes = []string{parent.SHA}, parent.Files, parent.Modes
	}
	out := make([]*Commit, 0, len(specs))
	for i, spec := range specs {
		c, err := newCommit(parents, files, modes, spec)
		if err != nil {
			return nil, fmt.Errorf("commit %d: %w", i+1, err)
		}
		out = append(out, c)
		parents, files, modes = []string{c.SHA}, c.Files, c.Modes
	}
	return out, nil
}

// pushParent is the commit a push builds on. It is nil, with no error, only
// for the first push to a repository with no branches, which has no parent.
func (s *Store) pushParent(branch, from string, force bool) (*Commit, error) {
	_, exists := s.branches[branch]
	switch {
	case exists && !force && from != "":
		return nil, fmt.Errorf("%w: %q exists, so a push to it fast-forwards and takes no from (use force to reset it)", ErrBranch, branch)
	case exists && !force:
		tip, _ := s.Tip(branch)
		return tip, nil
	case exists && from == "":
		return nil, fmt.Errorf("%w: a forced push to %q needs a from branch to reset onto", ErrBranch, branch)
	case !exists && force:
		return nil, fmt.Errorf("%w: %q doesn't exist, so there is nothing to force", ErrBranch, branch)
	case from != "":
		tip, ok := s.Tip(from)
		if !ok {
			return nil, fmt.Errorf("%w: branch %q to start from doesn't exist", ErrBranch, from)
		}
		return tip, nil
	case s.Empty():
		return nil, nil //nolint:nilnil // the first push of an empty repository has no parent commit, and that is not an error
	}
	return nil, fmt.Errorf("%w: new branch %q needs a from branch to start at", ErrBranch, branch)
}

// ancestors is the set of SHAs reachable from sha through parents, sha
// included.
//
// The result is shared: callers must not change it.
func (s *Store) ancestors(sha string) map[string]bool {
	if m, ok := s.anc[sha]; ok {
		return m
	}
	m := s.walk(sha)
	s.anc[sha] = m
	return m
}

func (s *Store) walk(sha string) map[string]bool {
	seen := map[string]bool{}
	stack := []string{sha}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[cur] {
			continue
		}
		seen[cur] = true
		if c, ok := s.commits[cur]; ok {
			stack = append(stack, c.Parents...)
		}
	}
	return seen
}

// Unreferenced are the commits reachable from a commit and from no ref of the repository,
// sorted: what a ref made there would bring, whatever else the store holds.
func (s *Store) Unreferenced(sha string) []string {
	had := map[string]bool{}
	for _, ref := range s.Refs() {
		at, _ := s.Ref(ref)
		if o, ok := s.Peel(at); ok {
			maps.Copy(had, s.ancestors(o.SHA))
		}
	}
	var out []string
	for c := range s.ancestors(sha) {
		if !had[c] {
			out = append(out, c)
		}
	}
	slices.Sort(out)
	return out
}

// IsAncestor reports whether a is reachable from b (a commit is its own
// ancestor).
func (s *Store) IsAncestor(a, b string) bool { return s.ancestors(b)[a] }

// MergeBase is the best common ancestor of two commits: a common ancestor
// that isn't an ancestor of another. If there are several (a criss-cross
// merge), the latest by committer date, then the smallest SHA: what a diff
// from the merge base starts at. A merge has them all merged for its base
// instead (mergeBaseTree). The second result is false if the histories share
// nothing.
func (s *Store) MergeBase(a, b string) (string, bool) {
	best := s.bestCommon(s.ancestors(a), s.ancestors(b))
	if len(best) == 0 {
		return "", false
	}
	return slices.MinFunc(best, func(x, y string) int {
		if c := s.when(y).Compare(s.when(x)); c != 0 {
			return c
		}
		return strings.Compare(x, y)
	}), true
}

// bestCommon is the best common ancestors of two sets of ancestors, in no
// order.
func (s *Store) bestCommon(inA, inB map[string]bool) []string {
	var common []string
	for sha := range inA {
		if inB[sha] {
			common = append(common, sha)
		}
	}
	dominated := map[string]bool{}
	for _, c := range common {
		if dominated[c] {
			continue // and so are its ancestors
		}
		for sha := range s.ancestors(c) {
			if sha != c {
				dominated[sha] = true
			}
		}
	}
	return slices.DeleteFunc(common, func(sha string) bool { return dominated[sha] })
}

func (s *Store) when(sha string) time.Time {
	if c, ok := s.commits[sha]; ok {
		return c.Committer.When
	}
	return time.Time{}
}

// Between lists the commits reachable from head and not from base, oldest
// first: parents before children, and among the commits that could come next,
// the earliest committer date, then the smallest SHA (believed: GitHub orders
// a PR's commits by topology and then date, docs/domain-pull-requests.md).
func (s *Store) Between(base, head string) []string {
	exclude := s.ancestors(base)
	in := map[string]bool{}
	for sha := range s.ancestors(head) {
		if !exclude[sha] {
			in[sha] = true
		}
	}
	var out []string
	emitted := map[string]bool{}
	for len(out) < len(in) {
		var ready []string
		for sha := range in {
			if emitted[sha] {
				continue
			}
			c := s.commits[sha]
			ok := true
			if c != nil {
				for _, p := range c.Parents {
					if in[p] && !emitted[p] {
						ok = false
					}
				}
			}
			if ok {
				ready = append(ready, sha)
			}
		}
		slices.SortFunc(ready, func(x, y string) int {
			if c := s.when(x).Compare(s.when(y)); c != 0 {
				return c
			}
			return strings.Compare(x, y)
		})
		out = append(out, ready[0])
		emitted[ready[0]] = true
	}
	return out
}

// MergeMethod is how a pull request is merged.
type MergeMethod string

// Merge methods, as REST's merge_method.
const (
	MergeCommit MergeMethod = "merge"
	Squash      MergeMethod = "squash"
	Rebase      MergeMethod = "rebase"
)

// Valid reports whether m is one of the three.
func (m MergeMethod) Valid() bool { return m == MergeCommit || m == Squash || m == Rebase }

// MergeSpec is what a merge needs to know.
type MergeSpec struct {
	Method MergeMethod
	// Base and Head are the tips of the two branches.
	Base, Head string
	// Message is the whole message of the commit a merge commit or a squash
	// makes; the caller composes it (GitHub's titles are its conventions,
	// not git's). A rebase keeps each commit's own.
	Message string
	// Author authors the commit a merge commit or a squash makes, and
	// Committer commits it.
	Author, Committer Identity
	// Merger is who merged it and when: the committer of a rebase's commits,
	// and the time of everything made.
	Merger Signature
}

// PlanMerge plans merging head into base and returns the commits it makes,
// oldest first; the last is the new tip of base. The tree is git's
// three-way merge (MergeTrees), and a merge that conflicts is ErrConflict:
//
//   - merge makes one commit with parents base and head;
//   - squash makes one commit on base with the merged tree;
//   - rebase replays each of the PR's commits on base, each a three-way
//     merge against its parent (a cherry-pick), keeping its author and
//     message, committed by the merger now.
func (s *Store) PlanMerge(spec MergeSpec) ([]*Commit, error) {
	if !spec.Method.Valid() {
		return nil, fmt.Errorf("%w: merge method %q", ErrBranch, spec.Method)
	}
	base, ok := s.commits[spec.Base]
	if !ok {
		return nil, fmt.Errorf("%w: base %s", ErrCommit, spec.Base)
	}
	if _, ok := s.commits[spec.Head]; !ok {
		return nil, fmt.Errorf("%w: head %s", ErrCommit, spec.Head)
	}
	if err := spec.Merger.Valid(); err != nil {
		return nil, err
	}
	if spec.Method == Rebase {
		return s.planRebase(spec, base)
	}
	files, modes, conflicts, err := s.testMerge(spec.Base, spec.Head)
	if err != nil {
		return nil, err
	}
	if len(conflicts) > 0 {
		return nil, fmt.Errorf("%w: %s", ErrConflict, strings.Join(conflicts, ", "))
	}
	author := Signature{Identity: spec.Author, When: spec.Merger.When}
	committer := Signature{Identity: spec.Committer, When: spec.Merger.When}
	for _, who := range []Signature{author, committer} {
		if err := who.Valid(); err != nil {
			return nil, err
		}
	}
	parents := []string{base.SHA}
	if spec.Method == MergeCommit {
		parents = append(parents, spec.Head)
	}
	return []*Commit{finish(parents, files, modes, author, committer, spec.Message)}, nil
}

func (s *Store) planRebase(spec MergeSpec, base *Commit) ([]*Commit, error) {
	between := s.Between(spec.Base, spec.Head)
	out := make([]*Commit, 0, len(between))
	tip := base
	for _, sha := range between {
		c := s.commits[sha]
		var parent *Commit
		if len(c.Parents) > 0 {
			parent = s.commits[c.Parents[0]]
		}
		files, modes, conflicts := mergeSides(sideOf(parent), sideOf(tip), sideOf(c))
		if len(conflicts) > 0 {
			return nil, fmt.Errorf("%w: rebasing %s: %s", ErrConflict, sha, strings.Join(conflicts, ", "))
		}
		next := finish([]string{tip.SHA}, files, modes, c.Author, spec.Merger, c.Message)
		out = append(out, next)
		tip = next
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: nothing to rebase", ErrBranch)
	}
	return out, nil
}

// PullRange is the two commits a pull request spans: its head and the merge
// base of the head with the base branch. A closed pull request, or one whose
// head branch was deleted, is frozen at the commits it had (frozenHead, and
// frozenMergeBase if it was closed), which are empty while the pull request
// follows its branches. ok is false if a branch it needs is missing. The
// merge base is empty if the histories share nothing.
func (s *Store) PullRange(baseBranch, headBranch, frozenHead, frozenMergeBase string) (head, mergeBase string, ok bool) {
	head = frozenHead
	if head == "" {
		tip, found := s.Tip(headBranch)
		if !found {
			return "", "", false
		}
		head = tip.SHA
	}
	if frozenMergeBase != "" {
		return head, frozenMergeBase, true
	}
	base, found := s.Tip(baseBranch)
	if !found {
		return "", "", false
	}
	mergeBase, _ = s.MergeBase(base.SHA, head)
	return head, mergeBase, true
}

// DiffRange is the changes from the merge base to head: a pull request's
// changed files. An empty merge base is an empty tree.
func (s *Store) DiffRange(mergeBase, head string) []FileDiff {
	h, ok := s.commits[head]
	if !ok {
		return nil
	}
	return diffTrees(sideOf(s.commits[mergeBase]), sideOf(h), interHunkContext)
}
