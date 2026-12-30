package prdomain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// releaseWorld is a repository with a second branch, and two Apps: packer,
// with contents at write, and reporter, whose administration makes its role
// admin and who has no contents. carol is a member with only read.
func releaseWorld() *story.World {
	w := story.New(t0())
	for _, u := range []string{"alice", "bob", "carol"} {
		w.User(u)
	}
	acme := w.Org("acme", "alice")
	acme.Member("bob")
	acme.Member("carol")
	acme.App("packer", "Packer").Install(map[string]string{"contents": "write", "metadata": "read"})
	acme.App("reporter", "Reporter").Install(map[string]string{"administration": "write", "metadata": "read"})
	acme.Repo("api").AutoInit().Collaborator("bob", orgdomain.Write)
	w.Wait(orgdomain.SetupTime)
	w.Repo("acme/api").By("bob").Branch("next").From("main").Push(story.Commit("Next").File("n.txt", "n\n"))
	return w
}

// Who may make a release, of what, at what (card 357).
func TestReleaseCreated(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		actor string
		p     prdomain.ReleaseCreated
		err   error
	}{
		{"a writer", "bob", prdomain.ReleaseCreated{TagName: "v1"}, nil},
		{"a draft", "bob", prdomain.ReleaseCreated{TagName: "v1", Draft: true, MakeLatest: prdomain.LatestTrue}, nil},
		{"at a branch", "bob", prdomain.ReleaseCreated{TagName: "v1", TargetCommitish: "next"}, nil},
		{"an App with contents", "packer[bot]", prdomain.ReleaseCreated{TagName: "v1"}, nil},
		{"an App without", "reporter[bot]", prdomain.ReleaseCreated{TagName: "v1"}, orgdomain.ErrAppPermission},
		{"a reader", "carol", prdomain.ReleaseCreated{TagName: "v1"}, eventlog.ErrNotAllowed},
		{"no tag", "bob", prdomain.ReleaseCreated{}, prdomain.ErrReleaseTag},
		{"a name git won't take", "bob", prdomain.ReleaseCreated{TagName: "v 1"}, prdomain.ErrReleaseTag},
		{"a target that isn't there", "bob", prdomain.ReleaseCreated{TagName: "v1", TargetCommitish: "nope"}, prdomain.ErrReleaseTarget},
		{"a draft at one", "bob", prdomain.ReleaseCreated{TagName: "v1", TargetCommitish: "nope", Draft: true}, prdomain.ErrReleaseTarget},
		{"an unknown commit", "bob", prdomain.ReleaseCreated{TagName: "v1", TargetCommitish: "0123456789012345678901234567890123456789"}, prdomain.ErrReleaseTarget},
		{"a target that is a tag", "bob", prdomain.ReleaseCreated{TagName: "v1", TargetCommitish: "v0"}, prdomain.ErrReleaseUnmodelled},
		{"a released tag", "bob", prdomain.ReleaseCreated{TagName: "v0"}, prdomain.ErrReleaseTagTaken},
		{"a draft of a released tag", "bob", prdomain.ReleaseCreated{TagName: "v0", Draft: true}, prdomain.ErrReleaseUnmodelled},
		{"legacy", "bob", prdomain.ReleaseCreated{TagName: "v1", MakeLatest: prdomain.LatestLegacy}, prdomain.ErrReleaseUnmodelled},
		{"a prerelease as the latest", "bob", prdomain.ReleaseCreated{TagName: "v1", Prerelease: true, MakeLatest: prdomain.LatestTrue}, prdomain.ErrReleaseLatest},
		{"a prerelease that isn't", "bob", prdomain.ReleaseCreated{TagName: "v1", Prerelease: true, MakeLatest: prdomain.LatestFalse}, nil},
		{"not the latest, beside one", "bob", prdomain.ReleaseCreated{TagName: "v1", MakeLatest: prdomain.LatestFalse}, nil},
		{"an unknown make_latest", "bob", prdomain.ReleaseCreated{TagName: "v1", MakeLatest: "yes"}, eventlog.ErrInvalid},
		{"a tag beside a ref it can't sit beside", "bob", prdomain.ReleaseCreated{TagName: "v0/1"}, prdomain.ErrRefConflict},
	}
	for _, c := range cases {
		w := releaseWorld()
		w.Repo("acme/api").By("alice").Release("v0").Publish()
		c.p.Repo = "acme/api"
		w.Do(c.actor, c.p)
		if err := w.Err(); !errors.Is(err, c.err) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
	}
	// With no latest release, one that asks not to be would be anyway.
	w := releaseWorld()
	w.Do("bob", prdomain.ReleaseCreated{Repo: "acme/api", TagName: "v1", MakeLatest: prdomain.LatestFalse})
	if err := w.Err(); !errors.Is(err, prdomain.ErrReleaseUnmodelled) {
		t.Errorf("not the latest, alone: %v", err)
	}
}

// A published release has its tag, at its target unless the tag was there; a
// draft has none until it is published, and its tag can't be deleted then.
func TestReleaseMakesItsTag(t *testing.T) {
	t.Parallel()
	tell := func() (*story.World, *story.ReleaseRef) {
		w := releaseWorld()
		api := w.Repo("acme/api").By("bob")
		// The draft made no tag, so one can be: and publishing then uses it.
		draft := api.Release("v1").Target("next").Draft()
		api.Tag("v1", "main")
		draft.Publish()
		api.Release("v2").Target("next").Publish()
		return w, draft
	}
	w, _ := tell()
	api := w.Repo("acme/api")
	main, next := api.RefSHA("main"), api.RefSHA("next")
	if v1, v2 := api.RefSHA("refs/tags/v1"), api.RefSHA("refs/tags/v2"); v1 != main || v2 != next {
		t.Errorf("v1 at %s (want %s), v2 at %s (want %s)", v1, main, v2, next)
	}
	w.Check(t)
	for name, p := range map[string]func(id int64) eventlog.Payload{
		"the tag deleted": func(int64) eventlog.Payload { return prdomain.RefDeleted{Repo: "acme/api", Ref: "refs/tags/v1"} },
		"published again": func(id int64) eventlog.Payload { return prdomain.ReleasePublished{Repo: "acme/api", Release: id} },
		"another tag_name": func(id int64) eventlog.Payload {
			return prdomain.ReleaseEdited{Repo: "acme/api", Release: id, TagName: new("v9")}
		},
		"an edit of nothing":  func(id int64) eventlog.Payload { return prdomain.ReleaseEdited{Repo: "acme/api", Release: id} },
		"a release not there": func(int64) eventlog.Payload { return prdomain.ReleaseDeleted{Repo: "acme/api", Release: 1} },
	} {
		w, draft := tell()
		w.Do("bob", p(draft.ID()))
		if err := w.Err(); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
	// Deleted, a release leaves its tag, which can then be deleted too.
	w, draft := tell()
	draft.Delete().By("bob").DeleteRef("refs/tags/v1")
	w.Check(t)
}

// Which release is the latest (prdomain.LatestRelease): the one a write
// names, which stays while it may; else the most recent by created_at, ties
// by ID.
func TestLatestRelease(t *testing.T) {
	t.Parallel()
	at := func(day int) time.Time { return time.Date(2026, time.January, day, 0, 0, 0, 0, time.UTC) }
	all := []prdomain.ReleaseStanding{
		{ID: 1, CreatedAt: at(3)},
		{ID: 2, CreatedAt: at(5), Prerelease: true},
		{ID: 3, CreatedAt: at(4), Draft: true},
		{ID: 4, CreatedAt: at(2)},
		{ID: 5, CreatedAt: at(3)},
	}
	for current, want := range map[int64]int64{0: 5, 1: 1, 4: 4, 2: 5, 3: 5, 9: 5} {
		if got := prdomain.LatestRelease(current, all); got != want {
			t.Errorf("after %d: %d, want %d", current, got, want)
		}
	}
	if got := prdomain.LatestRelease(2, all[1:3]); got != 0 {
		t.Errorf("of a prerelease and a draft: %d, want none", got)
	}
}

// What an asset of a release can be, and who may write one (card 358).
func TestReleaseAssets(t *testing.T) { //nolint:funlen // a table of what is refused, then one story
	t.Parallel()
	file := blob.NewRef([]byte("a"))
	tell := func() (*story.World, *story.ReleaseRef, *story.AssetRef) {
		w := releaseWorld()
		rel := w.Repo("acme/api").By("bob").Release("v1").Publish()
		return w, rel, rel.Asset("notes.txt", "text/plain", "notes\n")
	}
	upload := func(name string) prdomain.ReleaseAssetUploaded {
		return prdomain.ReleaseAssetUploaded{Repo: "acme/api", Name: name, ContentType: "text/plain", File: file}
	}
	for _, c := range []struct {
		name  string
		actor string
		p     func(rel, asset int64) eventlog.Payload
		err   error
	}{
		{"another", "bob", func(rel, _ int64) eventlog.Payload { p := upload("more.txt"); p.Release = rel; return p }, nil},
		{"by an App with contents", "packer[bot]", func(rel, _ int64) eventlog.Payload { p := upload("more.txt"); p.Release = rel; return p }, nil},
		{"by a reader", "carol", func(rel, _ int64) eventlog.Payload { p := upload("more.txt"); p.Release = rel; return p }, eventlog.ErrNotAllowed},
		{"the name again", "bob", func(rel, _ int64) eventlog.Payload { p := upload("notes.txt"); p.Release = rel; return p }, prdomain.ErrReleaseAssetTaken},
		{"a name GitHub renames", "bob", func(rel, _ int64) eventlog.Payload { p := upload("my notes.txt"); p.Release = rel; return p }, prdomain.ErrReleaseUnmodelled},
		{"a name that ends in a period", "bob", func(rel, _ int64) eventlog.Payload { p := upload("notes."); p.Release = rel; return p }, prdomain.ErrReleaseUnmodelled},
		{"no name", "bob", func(rel, _ int64) eventlog.Payload { p := upload(""); p.Release = rel; return p }, prdomain.ErrReleaseAsset},
		{"no type", "bob", func(rel, _ int64) eventlog.Payload {
			p := upload("more.txt")
			p.Release, p.ContentType = rel, ""
			return p
		}, prdomain.ErrReleaseAsset},
		{"no bytes", "bob", func(rel, _ int64) eventlog.Payload {
			p := upload("more.txt")
			p.Release, p.File = rel, blob.NewRef(nil)
			return p
		}, prdomain.ErrReleaseUnmodelled},
		{"bytes that aren't there", "bob", func(rel, _ int64) eventlog.Payload {
			p := upload("more.txt")
			p.Release, p.File = rel, blob.Ref{Digest: blob.NewRef(make([]byte, blob.InlineMax+1)).Digest, Size: blob.InlineMax + 1}
			return p
		}, eventlog.ErrReference},
		{"of no release", "bob", func(int64, int64) eventlog.Payload { return upload("more.txt") }, eventlog.ErrReference},
		{"a rename", "bob", func(_, a int64) eventlog.Payload {
			return prdomain.ReleaseAssetEdited{Repo: "acme/api", Asset: a, Name: new("NOTES.txt")}
		}, nil},
		{"an edit of nothing", "bob", func(_, a int64) eventlog.Payload { return prdomain.ReleaseAssetEdited{Repo: "acme/api", Asset: a} }, eventlog.ErrInvalid},
		{"a download told by somebody", "bob", func(_, a int64) eventlog.Payload {
			return prdomain.ReleaseAssetDownloaded{Repo: "acme/api", Asset: a}
		}, eventlog.ErrNotAllowed},
		{"a download of none", orgdomain.HarnessActor, func(int64, int64) eventlog.Payload {
			return prdomain.ReleaseAssetDownloaded{Repo: "acme/api", Asset: 1}
		}, eventlog.ErrReference},
		{"a deletion by a reader", "carol", func(_, a int64) eventlog.Payload {
			return prdomain.ReleaseAssetDeleted{Repo: "acme/api", Asset: a}
		}, eventlog.ErrNotAllowed},
	} {
		w, rel, asset := tell()
		w.Do(c.actor, c.p(rel.ID(), asset.ID()))
		if err := w.Err(); !errors.Is(err, c.err) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
	}
	// Deleted, its name is free; and an asset goes with its release.
	w, rel, asset := tell()
	asset.Delete().Asset("notes.txt", "text/plain", "again\n").Downloaded()
	gone := rel.Asset("gone.txt", "text/plain", "gone\n")
	rel.Delete()
	w.Check(t)
	w.Do(orgdomain.HarnessActor, prdomain.ReleaseAssetDownloaded{Repo: "acme/api", Asset: gone.ID()})
	if err := w.Err(); !errors.Is(err, eventlog.ErrReference) {
		t.Errorf("an asset of a deleted release: %v", err)
	}
}
