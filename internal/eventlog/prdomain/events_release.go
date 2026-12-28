package prdomain

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// A repository's releases (card 357, docs/domain-releases.md): made as a draft
// or published, edited, published and deleted. A published release has its
// tag: publishing makes refs/tags/<tag_name> at its target when the
// repository has no such tag, as a push of that tag would (MovesRefs), so a
// clone, the git API, a push webhook and a workflow on a pushed tag all see it.
// Every rule is believed, from GitHub's pinned description and the pages the
// domain doc names; nothing of a release is captured.

// The release event types.
const (
	TypeReleaseCreated   eventlog.Type = "release_created"
	TypeReleaseEdited    eventlog.Type = "release_edited"
	TypeReleasePublished eventlog.Type = "release_published"
	TypeReleaseDeleted   eventlog.Type = "release_deleted"
)

func releasePayloads() []eventlog.Payload {
	return []eventlog.Payload{ReleaseCreated{}, ReleaseEdited{}, ReleasePublished{}, ReleaseDeleted{}}
}

// Release refusals, each wrapped beside the eventlog sentinel that classifies
// it, so an operation that words them apart can tell which.
var (
	// ErrReleaseTag is a tag_name that is empty or no name git takes.
	ErrReleaseTag = errors.New("not a tag name a release can have")
	// ErrReleaseTagTaken is a tag_name that a published release of the
	// repository has (GitHub's already_exists on tag_name).
	ErrReleaseTagTaken = errors.New("a release of this tag exists")
	// ErrReleaseTarget is a target_commitish that names no branch or commit
	// of the repository, where the release's tag isn't there to be used.
	ErrReleaseTarget = errors.New("target_commitish names no branch or commit")
	// ErrReleaseLatest is make_latest asked of a prerelease: "Drafts and
	// prereleases cannot be set as latest".
	ErrReleaseLatest = errors.New("a prerelease can't be the latest release")
	// ErrReleasePublished is a release published twice.
	ErrReleasePublished = errors.New("the release is published already")
	// ErrReleaseUnmodelled is a release write whose effect no page says, so
	// the twin doesn't model it. The text after it names the case.
	ErrReleaseUnmodelled = errors.New("a release write the twin doesn't model")
)

// ReleaseLatest is a release write's make_latest: whether the release is to
// be the repository's latest.
type ReleaseLatest string

// What make_latest may say. Unset is GitHub's default: "true" for a release as
// it is published, and nothing for one that is published already.
const (
	LatestUnset  ReleaseLatest = ""
	LatestTrue   ReleaseLatest = "true"
	LatestFalse  ReleaseLatest = "false"
	LatestLegacy ReleaseLatest = "legacy"
)

// ReleaseCreated is someone making a release: published, or a draft with
// Draft. TargetCommitish is empty for the default branch. Its author is the
// event's actor, and its ID the event's sequence.
type ReleaseCreated struct {
	Repo            string        `json:"repo"`
	TagName         string        `json:"tag_name"`
	TargetCommitish string        `json:"target_commitish,omitempty"`
	Name            *string       `json:"name,omitempty"`
	Body            *string       `json:"body,omitempty"`
	Draft           bool          `json:"draft,omitempty"`
	Prerelease      bool          `json:"prerelease,omitempty"`
	MakeLatest      ReleaseLatest `json:"make_latest,omitempty"`
}

// ReleaseEdited is someone changing a release: each field that is set
// changes. Publishing a draft is ReleasePublished.
type ReleaseEdited struct {
	Repo            string        `json:"repo"`
	Release         int64         `json:"release"`
	TagName         *string       `json:"tag_name,omitempty"`
	TargetCommitish *string       `json:"target_commitish,omitempty"`
	Name            *string       `json:"name,omitempty"`
	Body            *string       `json:"body,omitempty"`
	Prerelease      *bool         `json:"prerelease,omitempty"`
	MakeLatest      ReleaseLatest `json:"make_latest,omitempty"`
}

// ReleasePublished is someone publishing a draft.
type ReleasePublished struct {
	Repo       string        `json:"repo"`
	Release    int64         `json:"release"`
	MakeLatest ReleaseLatest `json:"make_latest,omitempty"`
}

// ReleaseDeleted is someone deleting a release, draft or published. Its tag
// stays.
type ReleaseDeleted struct {
	Repo    string `json:"repo"`
	Release int64  `json:"release"`
}

// EventType implements eventlog.Payload.
func (ReleaseCreated) EventType() eventlog.Type { return TypeReleaseCreated }

// EventType implements eventlog.Payload.
func (ReleaseEdited) EventType() eventlog.Type { return TypeReleaseEdited }

// EventType implements eventlog.Payload.
func (ReleasePublished) EventType() eventlog.Type { return TypeReleasePublished }

// EventType implements eventlog.Payload.
func (ReleaseDeleted) EventType() eventlog.Type { return TypeReleaseDeleted }

// release is what the domain knows of one release.
type release struct {
	id         int64
	tag        string
	target     string // as given: "" for the default branch
	draft      bool
	prerelease bool
	// commit is the commit the release is of, and created its date: the
	// release's created_at (ReleaseCommit).
	commit  string
	created time.Time
}

// releaseState is a repository's releases, and which is its latest (0: none).
type releaseState struct {
	all    map[int64]*release
	latest int64
	// assets are every release's, by ID (events_release_asset.go).
	assets map[int64]*releaseAsset
}

func (rs *repoState) rel() *releaseState {
	if rs.releases == nil {
		rs.releases = &releaseState{all: map[int64]*release{}}
	}
	return rs.releases
}

// ReleaseStanding is what decides which release is a repository's latest.
type ReleaseStanding struct {
	ID                int64
	Draft, Prerelease bool
	// CreatedAt is the release's created_at: the date of its commit.
	CreatedAt time.Time
}

// LatestRelease is the repository's latest release after a write, 0 for none.
// The one that was stays while it may be: a published release that is no
// prerelease. When there is none, or it no longer may be, it is "the most
// recent non-prerelease, non-draft release, sorted by the created_at
// attribute" (the page of repos/get-latest-release); the higher ID of two of
// one second is the twin's choice. The domain and the projection both ask.
func LatestRelease(current int64, all []ReleaseStanding) int64 {
	var best *ReleaseStanding
	for i, r := range all {
		if r.Draft || r.Prerelease {
			continue
		}
		if r.ID == current {
			return current
		}
		if best == nil || r.CreatedAt.After(best.CreatedAt) || r.CreatedAt.Equal(best.CreatedAt) && r.ID > best.ID {
			best = &all[i]
		}
	}
	if best == nil {
		return 0
	}
	return best.ID
}

func (s *releaseState) standings() []ReleaseStanding {
	out := make([]ReleaseStanding, 0, len(s.all))
	for _, id := range slices.Sorted(maps.Keys(s.all)) {
		r := s.all[id]
		out = append(out, ReleaseStanding{ID: r.id, Draft: r.draft, Prerelease: r.prerelease, CreatedAt: r.created})
	}
	return out
}

// settle works the latest release out again after a write that named it
// (explicit, by make_latest) or didn't (0).
func (s *releaseState) settle(explicit int64) {
	if explicit != 0 {
		s.latest = explicit
	}
	s.latest = LatestRelease(s.latest, s.standings())
}

// fullSHA is the shape of a commit's full SHA.
var fullSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

// ReleaseCommit is the commit a release of the tag is of: the one its tag
// names once the repository has the tag, annotated or not ("Unused if the Git
// tag already exists"), else the one its target_commitish names, "any branch
// or commit SHA", the default branch's tip for "". tagged says which. A
// commitish GitHub may take and no page names (another tag, a short SHA) is
// ErrReleaseUnmodelled, and anything else ErrReleaseTarget.
func ReleaseCommit(store *gitmodel.Store, defaultBranch, tag, target string) (c *gitmodel.Commit, tagged bool, err error) {
	if sha, ok := store.Ref(gitmodel.TagsPrefix + tag); ok {
		o, ok := store.Peel(sha)
		if !ok || o.Kind != gitmodel.KindCommit {
			return nil, true, fmt.Errorf("%w: %w: a release of the tag %q, which names no commit", eventlog.ErrInvalid, ErrReleaseUnmodelled, tag)
		}
		c, _ := store.Commit(o.SHA)
		return c, true, nil
	}
	name := target
	if name == "" {
		name = defaultBranch
	}
	if c, ok := store.Tip(name); ok {
		return c, false, nil
	}
	if target == "" {
		return nil, false, fmt.Errorf("%w: %w: the repository has no commit on %q", eventlog.ErrInvalid, ErrReleaseTarget, defaultBranch)
	}
	if fullSHA.MatchString(target) {
		if c, ok := store.Commit(target); ok {
			return c, false, nil
		}
		return nil, false, fmt.Errorf("%w: %w: %q", eventlog.ErrInvalid, ErrReleaseTarget, target)
	}
	if _, ok := store.Ref(gitmodel.TagsPrefix + target); ok {
		return nil, false, fmt.Errorf("%w: %w: a target_commitish that is a tag, %q", eventlog.ErrInvalid, ErrReleaseUnmodelled, target)
	}
	if _, ok := store.Abbreviated(target); ok {
		return nil, false, fmt.Errorf("%w: %w: a target_commitish that is a short SHA, %q", eventlog.ErrInvalid, ErrReleaseUnmodelled, target)
	}
	return nil, false, fmt.Errorf("%w: %w: %q", eventlog.ErrInvalid, ErrReleaseTarget, target)
}

// releaseWrite is a release as a write would leave it, to be checked.
type releaseWrite struct {
	self       *release // nil for a new one
	tag        string
	target     string
	draft      bool
	prerelease bool
	latest     ReleaseLatest
}

// checkRelease is the rules a release must keep after any write, in the order
// GitHub is believed to ask them.
func (d *Domain) checkRelease(ev eventlog.Event, a access, w releaseWrite) error {
	if w.tag == "" || gitmodel.CheckRefName(gitmodel.TagsPrefix+w.tag) != nil {
		return fmt.Errorf("%w: %w: %q", eventlog.ErrInvalid, ErrReleaseTag, w.tag)
	}
	s := a.rs.rel()
	for _, id := range slices.Sorted(maps.Keys(s.all)) {
		other := s.all[id]
		if other == w.self || other.tag != w.tag {
			continue
		}
		if !other.draft && !w.draft {
			return fmt.Errorf("%w: %w: %q in %s", eventlog.ErrExists, ErrReleaseTagTaken, w.tag, a.rs.fullName)
		}
		// Whether a draft may share its tag_name with another release, and
		// what publishing one of two then does, no page says.
		return fmt.Errorf("%w: %w: two releases of the tag %q, one of them a draft", eventlog.ErrInvalid, ErrReleaseUnmodelled, w.tag)
	}
	store := d.git(a.rs)
	c, tagged, err := ReleaseCommit(store, a.info.DefaultBranch, w.tag, w.target)
	if err != nil {
		return err
	}
	if !w.draft && !tagged {
		// Publishing makes the tag, as whoever publishes would by a push.
		if err := (RefCreated{Repo: a.rs.fullName, Ref: gitmodel.TagsPrefix + w.tag, SHA: c.SHA}).check(d, ev); err != nil {
			return err
		}
	}
	return checkLatest(s, w)
}

// checkLatest is what make_latest may ask of a release.
func checkLatest(s *releaseState, w releaseWrite) error {
	switch w.latest {
	case LatestUnset:
		return nil
	case LatestLegacy:
		return fmt.Errorf("%w: %w: make_latest \"legacy\", which is decided by \"the release creation date and higher semantic version\"", eventlog.ErrInvalid, ErrReleaseUnmodelled)
	case LatestTrue, LatestFalse:
	default:
		return fmt.Errorf("%w: make_latest %q (want true, false or legacy)", eventlog.ErrInvalid, w.latest)
	}
	if w.draft {
		// A draft takes either, and is no latest release (gh sends it with a
		// draft it is about to publish).
		return nil
	}
	if w.latest == LatestTrue {
		if w.prerelease {
			return fmt.Errorf("%w: %w", eventlog.ErrInvalid, ErrReleaseLatest)
		}
		return nil
	}
	if w.prerelease {
		return nil
	}
	// "false" for a release that is the latest, or would be for want of
	// another: which release GitHub then calls the latest no page says.
	if w.self != nil && s.latest == w.self.id {
		return fmt.Errorf("%w: %w: make_latest \"false\" for the latest release", eventlog.ErrInvalid, ErrReleaseUnmodelled)
	}
	if s.latest == 0 {
		return fmt.Errorf("%w: %w: make_latest \"false\" for a release where the repository has no latest one", eventlog.ErrInvalid, ErrReleaseUnmodelled)
	}
	return nil
}

func (p ReleaseCreated) check(d *Domain, ev eventlog.Event) error {
	a, err := d.pushAccess(ev, p.Repo)
	if err != nil {
		return err
	}
	return d.checkRelease(ev, a, releaseWrite{
		tag: p.TagName, target: p.TargetCommitish, draft: p.Draft, prerelease: p.Prerelease, latest: p.MakeLatest,
	})
}

func (p ReleaseCreated) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	r := &release{id: ev.Seq, tag: p.TagName, target: p.TargetCommitish, draft: p.Draft, prerelease: p.Prerelease}
	rs.rel().all[r.id] = r
	d.placeRelease(rs, r)
	rs.rel().settle(explicitLatest(r, p.MakeLatest, !p.Draft))
}

// placeRelease puts a release on its commit, and makes its tag if it is
// published and has none.
func (d *Domain) placeRelease(rs *repoState, r *release) {
	info, _ := d.org.Repo(rs.fullName)
	store := d.git(rs)
	c, tagged, err := ReleaseCommit(store, info.DefaultBranch, r.tag, r.target)
	if err != nil {
		return // check passed, so it is there
	}
	r.commit, r.created = c.SHA, c.Committer.When
	if !r.draft && !tagged {
		store.SetRef(gitmodel.TagsPrefix+r.tag, c.SHA)
	}
}

// explicitLatest is the release a write names as the latest, 0 for none: one
// that says "true", or says nothing as it is published ("Defaults to true for
// newly published releases"), and is no draft or prerelease.
func explicitLatest(r *release, asked ReleaseLatest, publishes bool) int64 {
	if r.draft || r.prerelease {
		return 0
	}
	if asked == LatestTrue || asked == LatestUnset && publishes {
		return r.id
	}
	return 0
}

// releaseAccess is pushAccess for an event on a release that is there.
func (d *Domain) releaseAccess(ev eventlog.Event, repo string, id int64) (access, *release, error) {
	a, err := d.pushAccess(ev, repo)
	if err != nil {
		return access{}, nil, err
	}
	r := a.rs.rel().all[id]
	if r == nil {
		return access{}, nil, fmt.Errorf("%w: release %d in %s", eventlog.ErrReference, id, repo)
	}
	return a, r, nil
}

func (p ReleaseEdited) check(d *Domain, ev eventlog.Event) error {
	a, r, err := d.releaseAccess(ev, p.Repo, p.Release)
	if err != nil {
		return err
	}
	if p.TagName == nil && p.TargetCommitish == nil && p.Name == nil && p.Body == nil && p.Prerelease == nil && p.MakeLatest == LatestUnset {
		return fmt.Errorf("%w: an edit of release %d that changes nothing", eventlog.ErrInvalid, p.Release)
	}
	w := releaseWrite{self: r, tag: r.tag, target: r.target, draft: r.draft, prerelease: r.prerelease, latest: p.MakeLatest}
	if p.TagName != nil && *p.TagName != r.tag {
		if !r.draft {
			// Whether the old tag stays, and whether a new one is made.
			return fmt.Errorf("%w: %w: another tag_name for a published release", eventlog.ErrInvalid, ErrReleaseUnmodelled)
		}
		w.tag = *p.TagName
	}
	if p.TargetCommitish != nil {
		w.target = *p.TargetCommitish
	}
	if p.Prerelease != nil {
		w.prerelease = *p.Prerelease
	}
	return d.checkRelease(ev, a, w)
}

func (p ReleaseEdited) apply(d *Domain, _ eventlog.Event) {
	rs := d.state(p.Repo)
	r := rs.rel().all[p.Release]
	if p.TagName != nil {
		r.tag = *p.TagName
	}
	if p.TargetCommitish != nil {
		r.target = *p.TargetCommitish
	}
	if p.Prerelease != nil {
		r.prerelease = *p.Prerelease
	}
	if r.draft {
		d.placeRelease(rs, r)
	}
	rs.rel().settle(explicitLatest(r, p.MakeLatest, false))
}

func (p ReleasePublished) check(d *Domain, ev eventlog.Event) error {
	a, r, err := d.releaseAccess(ev, p.Repo, p.Release)
	if err != nil {
		return err
	}
	if !r.draft {
		return fmt.Errorf("%w: %w: release %d", eventlog.ErrInvalid, ErrReleasePublished, p.Release)
	}
	return d.checkRelease(ev, a, releaseWrite{
		self: r, tag: r.tag, target: r.target, prerelease: r.prerelease, latest: p.MakeLatest,
	})
}

func (p ReleasePublished) apply(d *Domain, _ eventlog.Event) {
	rs := d.state(p.Repo)
	r := rs.rel().all[p.Release]
	r.draft = false
	d.placeRelease(rs, r)
	rs.rel().settle(explicitLatest(r, p.MakeLatest, true))
}

func (p ReleaseDeleted) check(d *Domain, ev eventlog.Event) error {
	_, _, err := d.releaseAccess(ev, p.Repo, p.Release)
	return err
}

func (p ReleaseDeleted) apply(d *Domain, _ eventlog.Event) {
	s := d.state(p.Repo).rel()
	delete(s.all, p.Release)
	for id, a := range s.assets {
		if a.release == p.Release {
			delete(s.assets, id)
		}
	}
	s.settle(0)
}

// releasedTag refuses the deletion of a tag that a published release is of:
// what GitHub makes of the release then no page says.
func (rs *repoState) releasedTag(ref string) error {
	if rs.releases == nil {
		return nil
	}
	for _, r := range rs.releases.all {
		if !r.draft && gitmodel.TagsPrefix+r.tag == ref {
			return fmt.Errorf("%w: %w: deleting the tag %q, which a published release is of", eventlog.ErrInvalid, ErrReleaseUnmodelled, r.tag)
		}
	}
	return nil
}

// ReleaseCase is what an ErrReleaseUnmodelled is about, in the words of
// whoever refused it: what an API names in its own refusal.
func ReleaseCase(err error) string {
	what := err.Error()
	if _, named, ok := strings.Cut(what, ErrReleaseUnmodelled.Error()+": "); ok {
		what = named
	}
	return what
}

// ReleaseWorkflow is the first workflow file, by path, that the commit a
// release's target_commitish names "adds or modifies ... relative to the
// repository's default branch" (the pages of repos/create-release and
// repos/update-release), "" for none: a token then needs to be let to change
// workflows. "" is also the answer for a target that names no commit, which
// the release's own check refuses.
func ReleaseWorkflow(store *gitmodel.Store, defaultBranch, target string) string {
	base, ok := store.Tip(defaultBranch)
	if !ok || target == "" {
		return ""
	}
	c, ok := store.Tip(target)
	if !ok {
		if c, ok = store.Commit(target); !ok || !fullSHA.MatchString(target) {
			return ""
		}
	}
	var out []string
	for path := range c.Files {
		if workflowPath.MatchString(path) && !sameFile(base, c, path) {
			out = append(out, path)
		}
	}
	if len(out) == 0 {
		return ""
	}
	return slices.Min(out)
}
