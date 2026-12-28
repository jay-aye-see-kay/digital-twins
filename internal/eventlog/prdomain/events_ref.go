package prdomain

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// A repository's refs made, moved and deleted directly (card 107,
// docs/domain-git.md#refs): the Git Data API's refs operations and GraphQL's
// createRef, updateRef and deleteRef. A ref is named in full (refs/heads/x,
// refs/tags/v1, refs/notes/n or any refs/*) and points at an object the
// repository has; a branch's (refs/heads/*) at a commit. Moving a branch is
// a push to it, without new commits: the open pull requests from it move and
// the repository's pushed_at with it (BranchMove).

// The ref event types.
const (
	TypeRefCreated eventlog.Type = "ref_created"
	TypeRefUpdated eventlog.Type = "ref_updated"
	TypeRefDeleted eventlog.Type = "ref_deleted"
)

func refPayloads() []eventlog.Payload {
	return []eventlog.Payload{RefCreated{}, RefUpdated{}, RefDeleted{}}
}

// Ref refusals, each beside the eventlog sentinel that classifies it, so an
// operation that words them apart can tell which.
var (
	// ErrRefConflict is a ref beside one it can't sit beside (refs/heads/a
	// and refs/heads/a/b), or one GitHub won't point at what was named (a
	// branch at a blob): GitHub's "Reference update failed".
	ErrRefConflict = errors.New("reference update failed")
	// ErrNotFastForward is a move without force to a commit that doesn't
	// have the old one in its history.
	ErrNotFastForward = errors.New("update is not a fast forward")
	// ErrNotCommit is a branch moved to an object that isn't a commit.
	ErrNotCommit = errors.New("object is not a commit")
	// ErrRefUnmodelled is a ref write whose effects the twin doesn't model:
	// deleting the default branch, or a branch a pull request names.
	ErrRefUnmodelled = errors.New("a ref write the twin doesn't model")
)

// RefCreated is someone making a ref (GitHub's create-ref): Ref is the full
// name and SHA the object it points at.
type RefCreated struct {
	Repo string `json:"repo"`
	Ref  string `json:"ref"`
	SHA  string `json:"sha"`
	// Objects are what a git push brought with it (events_push.go).
	Objects []PushedObject `json:"objects,omitempty"`
	// Together is the write of several refs it came in.
	Together *RefsTogether `json:"together,omitempty"`
}

// RefUpdated is someone moving a ref to another object. Without Force the
// move must be a fast-forward: the old commit in the new one's history.
type RefUpdated struct {
	Repo  string `json:"repo"`
	Ref   string `json:"ref"`
	SHA   string `json:"sha"`
	Force bool   `json:"force,omitempty"`
	// Objects are what a git push brought with it (events_push.go).
	Objects []PushedObject `json:"objects,omitempty"`
	// Together is the write of several refs it came in.
	Together *RefsTogether `json:"together,omitempty"`
}

// RefDeleted is someone deleting a ref; what it pointed at stays.
type RefDeleted struct {
	Repo string `json:"repo"`
	Ref  string `json:"ref"`
	// Together is the write of several refs it came in.
	Together *RefsTogether `json:"together,omitempty"`
}

// EventType implements eventlog.Payload.
func (RefCreated) EventType() eventlog.Type { return TypeRefCreated }

// EventType implements eventlog.Payload.
func (RefUpdated) EventType() eventlog.Type { return TypeRefUpdated }

// EventType implements eventlog.Payload.
func (RefDeleted) EventType() eventlog.Type { return TypeRefDeleted }

// BranchMove is an event that moves a branch of a repository as a push does:
// a push, or a branch's ref moved directly. The projection's systems treat
// them alike.
type BranchMove interface {
	MovedBranch() (repo, branch string)
}

// MovedBranch implements BranchMove.
func (p CommitsPushed) MovedBranch() (repo, branch string) { return p.Repo, p.Branch }

// MovedBranch implements BranchMove: the branch, or "" for a ref that isn't
// one.
func (p RefUpdated) MovedBranch() (repo, branch string) {
	b, _ := strings.CutPrefix(p.Ref, gitmodel.HeadsPrefix)
	if b == p.Ref {
		return p.Repo, ""
	}
	return p.Repo, b
}

// MovedBranchOf is the repository and branch an event moves as a push does,
// and whether it moves one.
func MovedBranchOf(p any) (repo, branch string, ok bool) {
	m, ok := p.(BranchMove)
	if !ok {
		return "", "", false
	}
	repo, branch = m.MovedBranch()
	return repo, branch, branch != ""
}

// MovesRefs reports whether an event of the payload's type can make, move or
// delete a branch or another ref, a new repository's first ones included. What
// it moved is in the refs before it and after. A repository deleted takes its
// refs with it, and moves none. The branches a merge queue makes for its groups are
// apart: MovesQueues says what can move those.
func MovesRefs(p eventlog.Payload) bool {
	switch p.(type) {
	case BranchMove, RefCreated, RefDeleted, HeadRefDeleted, BranchRenamed, CommitReverted, PRMerged, MergeGroupMerged,
		ReleaseCreated, ReleasePublished, // a published release makes its tag
		orgdomain.RepoCreated, orgdomain.RepoForked, orgdomain.RepoGenerated:
		return true
	}
	return false
}

// RefsTogether is how many branches and tags one write moved, made or deleted,
// this one included: what the client sent together, recorded on each event of a
// write of several refs and absent for a ref written alone. GitHub's webhooks
// depend on it (docs/webhooks.md).
type RefsTogether struct {
	Branches int `json:"branches,omitempty"`
	Tags     int `json:"tags,omitempty"`
	// API is GraphQL's updateRefs, false for a git push.
	API bool `json:"api,omitempty"`
}

// WriteTogether records on the events of one write of refs, each a
// CommitsPushed, RefCreated, RefUpdated or RefDeleted, how many it had. One
// alone is left as it is.
func WriteTogether(ps []eventlog.Payload, api bool) {
	if len(ps) < 2 {
		return
	}
	t := &RefsTogether{API: api}
	for i, p := range ps {
		var ref string
		switch p := p.(type) {
		case CommitsPushed:
			ref, p.Together = gitmodel.HeadsPrefix+p.Branch, t
			ps[i] = p
		case RefCreated:
			ref, p.Together = p.Ref, t
			ps[i] = p
		case RefUpdated:
			ref, p.Together = p.Ref, t
			ps[i] = p
		case RefDeleted:
			ref, p.Together = p.Ref, t
			ps[i] = p
		}
		switch {
		case strings.HasPrefix(ref, gitmodel.HeadsPrefix):
			t.Branches++
		case strings.HasPrefix(ref, gitmodel.TagsPrefix):
			t.Tags++
		}
	}
}

// WrittenTogether is the write of several refs an event came in, nil for one
// that came alone.
func WrittenTogether(p eventlog.Payload) *RefsTogether {
	switch p := p.(type) {
	case CommitsPushed:
		return p.Together
	case RefCreated:
		return p.Together
	case RefUpdated:
		return p.Together
	case RefDeleted:
		return p.Together
	}
	return nil
}

func (t *RefsTogether) check(ref string) error {
	if t == nil {
		return nil
	}
	if t.Branches < 0 || t.Tags < 0 ||
		strings.HasPrefix(ref, gitmodel.HeadsPrefix) && t.Branches == 0 || strings.HasPrefix(ref, gitmodel.TagsPrefix) && t.Tags == 0 {
		return fmt.Errorf("%w: %s isn't among the %d branches and %d tags written together", eventlog.ErrInvalid, ref, t.Branches, t.Tags)
	}
	return nil
}

// checkRefName is GitHub's rule for a ref's name: under refs/, and valid to
// git.
func checkRefName(ref string) error {
	if !strings.HasPrefix(ref, "refs/") {
		return fmt.Errorf("%w: %q doesn't start with refs/", eventlog.ErrInvalid, ref)
	}
	if err := gitmodel.CheckRefName(ref); err != nil {
		return fmt.Errorf("%w: %w", eventlog.ErrInvalid, err)
	}
	// refs/pull/ is GitHub's own, written from the pull requests: what it
	// answers to a ref made there isn't captured.
	if strings.HasPrefix(ref, "refs/pull/") {
		return fmt.Errorf("%w: %w: %s is a pull request's", eventlog.ErrInvalid, ErrRefUnmodelled, ref)
	}
	return nil
}

// refTarget checks what a ref is to point at: an object the repository has
// (eventlog.ErrReference for none), and for a branch a commit (refusal for
// anything else).
func refTarget(store *gitmodel.Store, ref, sha string, refusal error) error {
	o, ok := store.Object(sha)
	if !ok {
		return fmt.Errorf("%w: object %s", eventlog.ErrReference, sha)
	}
	if o.Kind == gitmodel.KindCommit {
		return nil
	}
	if strings.HasPrefix(ref, gitmodel.HeadsPrefix) || o.Kind != gitmodel.KindTag {
		return fmt.Errorf("%w: %w: %s is a %s", eventlog.ErrInvalid, refusal, sha, o.Kind)
	}
	return nil
}

func (p RefCreated) check(d *Domain, ev eventlog.Event) error {
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Write)
	if err != nil {
		return err
	}
	if err := checkRefName(p.Ref); err != nil {
		return err
	}
	if err := p.Together.check(p.Ref); err != nil {
		return err
	}
	store, err := withPushed(d.git(a.rs), p.Objects)
	if err != nil {
		return err
	}
	if _, ok := store.Ref(p.Ref); ok {
		return fmt.Errorf("%w: %s in %s", eventlog.ErrExists, p.Ref, p.Repo)
	}
	if err := refTarget(store, p.Ref, p.SHA, ErrRefConflict); err != nil {
		return err
	}
	if other, ok := store.RefConflict(p.Ref); ok {
		return fmt.Errorf("%w: %w: %s beside %s", eventlog.ErrInvalid, ErrRefConflict, p.Ref, other)
	}
	if err := d.checkJobRef(ev, a, store, p.Ref, p.SHA); err != nil {
		return err
	}
	if b, ok := strings.CutPrefix(p.Ref, gitmodel.HeadsPrefix); ok {
		// Before what making it would do to a pull request, as for a deletion.
		if err := d.checkCreation(ev, a, store, b, p.SHA); err != nil {
			return err
		}
		return d.unmodelledBranch(a, b)
	}
	return d.checkTag(ev, a, store, p.Ref, "", p.SHA)
}

func (p RefCreated) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	store := d.git(rs)
	_ = putPushed(store, p.Objects) // Check passed, so they fit
	store.SetRef(p.Ref, p.SHA)
	if b, ok := strings.CutPrefix(p.Ref, gitmodel.HeadsPrefix); ok {
		rs.movedBy(ev, b)
	}
}

func (p RefUpdated) check(d *Domain, ev eventlog.Event) error {
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Write)
	if err != nil {
		return err
	}
	store, err := withPushed(d.git(a.rs), p.Objects)
	if err != nil {
		return err
	}
	old, ok := store.Ref(p.Ref)
	if !ok {
		return fmt.Errorf("%w: %s in %s", eventlog.ErrReference, p.Ref, p.Repo)
	}
	if err := p.Together.check(p.Ref); err != nil {
		return err
	}
	if err := refTarget(store, p.Ref, p.SHA, ErrNotCommit); err != nil {
		return err
	}
	if p.SHA == old {
		return fmt.Errorf("%w: %s already points at %s", eventlog.ErrInvalid, p.Ref, p.SHA)
	}
	if !p.Force {
		_, oldIsCommit := store.Commit(old)
		_, newIsCommit := store.Commit(p.SHA)
		if !oldIsCommit || !newIsCommit || !store.IsAncestor(old, p.SHA) {
			return fmt.Errorf("%w: %w: %s from %s to %s", eventlog.ErrNotAllowed, ErrNotFastForward, p.Ref, old, p.SHA)
		}
	}
	if b, ok := strings.CutPrefix(p.Ref, gitmodel.HeadsPrefix); ok {
		return d.checkMove(ev, a, store, b, p.SHA)
	}
	if err := d.checkJobRef(ev, a, store, p.Ref, p.SHA); err != nil {
		return err
	}
	return d.checkTag(ev, a, store, p.Ref, old, p.SHA)
}

func (p RefUpdated) apply(d *Domain, ev eventlog.Event) {
	store := d.git(d.state(p.Repo))
	_ = putPushed(store, p.Objects) // Check passed, so they fit
	store.SetRef(p.Ref, p.SHA)
	if repo, b, ok := MovedBranchOf(p); ok {
		d.moveHead(ev, repo, b)
	}
}

func (p RefDeleted) check(d *Domain, ev eventlog.Event) error {
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Write)
	if err != nil {
		return err
	}
	old, ok := d.git(a.rs).Ref(p.Ref)
	if !ok {
		return fmt.Errorf("%w: %s in %s", eventlog.ErrReference, p.Ref, p.Repo)
	}
	if err := p.Together.check(p.Ref); err != nil {
		return err
	}
	if b, ok := strings.CutPrefix(p.Ref, gitmodel.HeadsPrefix); ok {
		if b == a.info.DefaultBranch {
			return fmt.Errorf("%w: %w: deleting the default branch %q", eventlog.ErrInvalid, ErrRefUnmodelled, b)
		}
		// Before what a deletion would do to a pull request: a branch that
		// can't be deleted does nothing to one.
		if err := d.checkDeletion(ev, a, b); err != nil {
			return err
		}
		return d.unmodelledBranch(a, b)
	}
	if err := a.rs.releasedTag(p.Ref); err != nil {
		return err
	}
	return d.checkTag(ev, a, d.git(a.rs), p.Ref, old, "")
}

func (p RefDeleted) apply(d *Domain, _ eventlog.Event) {
	rs := d.state(p.Repo)
	d.git(rs).DeleteRef(p.Ref)
	if b, ok := strings.CutPrefix(p.Ref, gitmodel.HeadsPrefix); ok {
		delete(rs.movers, b)
	}
}

// unmodelledBranch refuses a branch made or deleted directly that a pull
// request names, as its head or its base: what GitHub does to the pull
// request then (closing it, a head_ref_restored event) isn't modelled.
func (d *Domain) unmodelledBranch(a access, branch string) error {
	for range d.branchPulls(a.rs.fullName, branch) {
		return fmt.Errorf("%w: %w: branch %q heads a pull request", eventlog.ErrInvalid, ErrRefUnmodelled, branch)
	}
	for _, pr := range a.rs.prs {
		if pr.base == branch {
			return fmt.Errorf("%w: %w: branch %q is #%d's base", eventlog.ErrInvalid, ErrRefUnmodelled, branch, pr.number)
		}
	}
	return nil
}

// RefSHA is what a ref of a repository points at now, for a story that names
// a ref by where another points (story.RepoRef.CreateRef): a branch by its
// short name, or any ref in full. A repository no event of this domain has
// touched yet still has its auto_init commit (state makes its entry, which
// changes nothing the rules see).
func (d *Domain) RefSHA(repo, ref string) (string, bool) {
	if _, ok := d.org.Repo(repo); !ok {
		return "", false
	}
	rs := d.state(repo)
	if !strings.HasPrefix(ref, "refs/") {
		ref = gitmodel.HeadsPrefix + ref
	}
	return d.git(rs).Ref(ref)
}
