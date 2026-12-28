package story

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// ReleaseRef is a release of a repository (card 357,
// docs/domain-releases.md): w.Repo("acme/api").Release("v1.0").By("alice").
// Name("One").Publish(), or Draft() and later Publish(). The repository's
// actor writes it unless By says otherwise. Publishing makes the tag at the
// target, the default branch's tip unless Target says otherwise, when the
// repository hasn't got it.
type ReleaseRef struct {
	repo  *RepoRef
	actor string
	// id is the release's ID once it is made, 0 before.
	id int64
	p  prdomain.ReleaseCreated
}

// Release starts a release of a tag.
func (r *RepoRef) Release(tag string) *ReleaseRef {
	return &ReleaseRef{repo: r, actor: r.actor, p: prdomain.ReleaseCreated{Repo: r.name, TagName: tag}}
}

// By sets who makes it, and who writes it from then on.
func (s *ReleaseRef) By(actor string) *ReleaseRef {
	s.actor = actor
	return s
}

// Target sets its target_commitish: a branch or a commit's SHA.
func (s *ReleaseRef) Target(commitish string) *ReleaseRef {
	s.p.TargetCommitish = commitish
	return s
}

// Name sets its title.
func (s *ReleaseRef) Name(name string) *ReleaseRef {
	s.p.Name = &name
	return s
}

// Body sets its notes.
func (s *ReleaseRef) Body(body string) *ReleaseRef {
	s.p.Body = &body
	return s
}

// Prerelease makes it a prerelease.
func (s *ReleaseRef) Prerelease() *ReleaseRef {
	s.p.Prerelease = true
	return s
}

// MakeLatest says whether it is to be the latest release as it is made or
// published, where GitHub's default wouldn't do.
func (s *ReleaseRef) MakeLatest(latest bool) *ReleaseRef {
	s.p.MakeLatest = prdomain.LatestFalse
	if latest {
		s.p.MakeLatest = prdomain.LatestTrue
	}
	return s
}

// ID is the release's database ID, 0 before it is made.
func (s *ReleaseRef) ID() int64 { return s.id }

// Draft makes it as a draft.
func (s *ReleaseRef) Draft() *ReleaseRef {
	s.p.Draft = true
	return s.create()
}

// Publish makes it published, or publishes the draft it is.
func (s *ReleaseRef) Publish() *ReleaseRef {
	if s.id == 0 {
		return s.create()
	}
	s.repo.w.settle()
	s.repo.w.emit(s.actor, prdomain.ReleasePublished{Repo: s.repo.name, Release: s.id, MakeLatest: s.p.MakeLatest})
	return s
}

func (s *ReleaseRef) create() *ReleaseRef {
	s.repo.w.settle()
	s.id = s.repo.w.emitEvent(s.actor, s.p).Seq
	return s
}

// Edit changes it: each field of the edit that is set, of this release.
func (s *ReleaseRef) Edit(e prdomain.ReleaseEdited) *ReleaseRef {
	s.repo.w.settle()
	e.Repo, e.Release = s.repo.name, s.id
	s.repo.w.emit(s.actor, e)
	return s
}

// Delete deletes it. Its tag stays.
func (s *ReleaseRef) Delete() *RepoRef {
	s.repo.w.settle()
	s.repo.w.emit(s.actor, prdomain.ReleaseDeleted{Repo: s.repo.name, Release: s.id})
	return s.repo
}

// AssetRef is an asset of a release (card 358):
// rel.Asset("notes.txt", "text/plain", "What is new.\n"), uploaded by the
// release's actor.
type AssetRef struct {
	release *ReleaseRef
	id      int64
}

// Asset uploads a file to the release, with its name, its content type and
// its text. One of more than blob.InlineMax bytes has to be in the story's
// blob store first.
func (s *ReleaseRef) Asset(name, contentType, text string) *AssetRef {
	s.repo.w.settle()
	ev := s.repo.w.emitEvent(s.actor, prdomain.ReleaseAssetUploaded{
		Repo: s.repo.name, Release: s.id, Name: name, ContentType: contentType, File: blob.NewRef([]byte(text)),
	})
	return &AssetRef{release: s, id: ev.Seq}
}

// ID is the asset's database ID.
func (a *AssetRef) ID() int64 { return a.id }

// Edit renames or labels it: each field of the edit that is set.
func (a *AssetRef) Edit(e prdomain.ReleaseAssetEdited) *AssetRef {
	w := a.release.repo.w
	w.settle()
	e.Repo, e.Asset = a.release.repo.name, a.id
	w.emit(a.release.actor, e)
	return a
}

// Downloaded counts one download of it, which the twin tells as it sends
// the asset.
func (a *AssetRef) Downloaded() *AssetRef {
	w := a.release.repo.w
	w.settle()
	w.emit(orgdomain.HarnessActor, prdomain.ReleaseAssetDownloaded{Repo: a.release.repo.name, Asset: a.id})
	return a
}

// Delete deletes it.
func (a *AssetRef) Delete() *ReleaseRef {
	w := a.release.repo.w
	w.settle()
	w.emit(a.release.actor, prdomain.ReleaseAssetDeleted{Repo: a.release.repo.name, Asset: a.id})
	return a.release
}
