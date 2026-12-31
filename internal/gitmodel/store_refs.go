package gitmodel

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// A repository's refs are its branches (refs/heads/*, kept by short name, as
// every pull request and push names them) and every other ref by its full
// name: tags, notes and any refs/* a client makes (card 107). A ref points
// at any object the store has; a branch at a commit.

// HeadsPrefix is where a branch's ref lives.
const HeadsPrefix = "refs/heads/"

// TagsPrefix is a tag's: refs/tags/<name>.
const TagsPrefix = "refs/tags/"

// PullsPrefix is where the refs that GitHub makes for pull requests live.
const PullsPrefix = "refs/pull/"

// ErrRefName is wrapped by CheckRefName's refusal.
var ErrRefName = errors.New("not a valid ref name")

// CheckRefName is git check-ref-format's rule for a ref name (git help
// check-ref-format): at least two components, none empty, starting with "."
// or ending ".lock", no "..", no control character, space, ~, ^, :, ?, *, [
// or \, no "@{", and not ending ".". That it is under refs/ is the caller's
// rule (GitHub words it apart).
func CheckRefName(full string) error {
	if !strings.Contains(full, "/") || strings.HasSuffix(full, ".") ||
		strings.Contains(full, "..") || strings.Contains(full, "@{") ||
		strings.ContainsFunc(full, func(r rune) bool { return r < 0x20 || r == 0x7f || strings.ContainsRune(" ~^:?*[\\", r) }) {
		return fmt.Errorf("%w: %q", ErrRefName, full)
	}
	for c := range strings.SplitSeq(full, "/") {
		if c == "" || strings.HasPrefix(c, ".") || strings.HasSuffix(c, ".lock") {
			return fmt.Errorf("%w: %q", ErrRefName, full)
		}
	}
	return nil
}

// SetRef points a ref at an object, creating it if need be: a branch's
// through SetBranch.
func (s *Store) SetRef(full, sha string) {
	if b, ok := strings.CutPrefix(full, HeadsPrefix); ok {
		s.SetBranch(b, sha)
		return
	}
	if s.refs == nil {
		s.refs = map[string]string{}
	}
	s.refs[full] = sha
}

// DeleteRef removes a ref; what it pointed at stays.
func (s *Store) DeleteRef(full string) {
	if b, ok := strings.CutPrefix(full, HeadsPrefix); ok {
		s.DeleteBranch(b)
		return
	}
	delete(s.refs, full)
}

// Ref is the SHA a ref points at.
func (s *Store) Ref(full string) (string, bool) {
	if b, ok := strings.CutPrefix(full, HeadsPrefix); ok {
		sha, ok := s.branches[b]
		return sha, ok
	}
	if strings.HasPrefix(full, PullsPrefix) {
		s.findPulls()
	}
	sha, ok := s.refs[full]
	return sha, ok
}

// FindPullRefs gives the store refs under PullsPrefix that it is to hold only once somebody asks
// for one, or for all refs. A clone finds them as the store does.
func (s *Store) FindPullRefs(find func() map[string]string) { s.pulls = find }

func (s *Store) findPulls() {
	if find := s.pulls; find != nil {
		s.pulls = nil
		for full, sha := range find() {
			s.SetRef(full, sha)
		}
	}
}

// Peel is the object a SHA names once every annotated tag is followed to what it
// tags. The second result is false for one the store doesn't have.
func (s *Store) Peel(sha string) (Object, bool) {
	o, ok := s.Object(sha)
	for ok && o.Kind == KindTag {
		t, err := ParseTag(o.Body)
		if err != nil {
			return Object{}, false
		}
		o, ok = s.Object(t.Object)
	}
	return o, ok
}

// Refs lists every ref's full name, sorted as git sorts them (by bytes).
func (s *Store) Refs() []string {
	s.findPulls()
	out := make([]string, 0, len(s.branches)+len(s.refs))
	for b := range s.branches {
		out = append(out, HeadsPrefix+b)
	}
	out = append(out, slices.Collect(maps.Keys(s.refs))...)
	slices.Sort(out)
	return out
}

// RefConflict is a ref that full can't sit beside, as a file can't be a
// directory: one named by a prefix of full's components, or one under full
// (git's D/F conflict). The second result is false for none.
func (s *Store) RefConflict(full string) (string, bool) {
	for _, r := range s.Refs() {
		if r != full && (strings.HasPrefix(full, r+"/") || strings.HasPrefix(r, full+"/")) {
			return r, true
		}
	}
	return "", false
}

// RefMap is where every ref points, by its full name.
func (s *Store) RefMap() map[string]string {
	s.findPulls()
	out := make(map[string]string, len(s.branches)+len(s.refs))
	maps.Copy(out, s.refs)
	for b, sha := range s.branches {
		out[HeadsPrefix+b] = sha
	}
	return out
}

// Missing are the commits reachable from head and from none of have: what a push of head
// brings to a repository that has those.
func (s *Store) Missing(head string, have []string) map[string]bool {
	return s.reachableOnly(head, have)
}
