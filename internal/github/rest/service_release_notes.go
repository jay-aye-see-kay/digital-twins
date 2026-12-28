package rest

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/releasenotes"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// A release's generated notes (card 361,
// docs/domain-releases.md#generated-notes): the merged pull requests between
// two tags, who among their authors is new, and a link to the comparison, in
// the layout that public repositories' notes were seen to have. Which pull
// requests, in which order, and which tag is "the previous" where none is
// named, are believed.

const opGenerateReleaseNotes = "repos/generate-release-notes"

// The files a repository's configuration of its notes is read from, where
// the request names none: "the configuration file located in the repository at
// '.github/release.yml' or '.github/release.yaml' will be used".
func notesConfigPaths() []string { return []string{".github/release.yml", ".github/release.yaml"} }

// notesAsked is what a request for notes says: the release's tag and target,
// the tag before it or "" for the twin to find one, and a configuration
// file's path or "" for the repository's own.
type notesAsked struct{ tag, target, previous, config string }

type notes struct{ name, body string }

// releaseNotes writes the notes of a release that isn't made yet.
func (s *service) releaseNotes(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, asked notesAsked) (notes, error) {
	g, err := s.gitObjects(ctx, x, v, r.FullName())
	if err != nil {
		return notes{}, err
	}
	head, _, err := prdomain.ReleaseCommit(g.Store, r.DefaultBranch, asked.tag, asked.target)
	switch {
	case asked.tag == "":
		return notes{}, x.unrecorded("notes for a release without a tag_name")()
	case errors.Is(err, prdomain.ErrReleaseUnmodelled):
		return notes{}, x.notImplemented(prdomain.ReleaseCase(err))
	case err != nil:
		return notes{}, x.validationFailed(msgValidationFailed, fieldError{Resource: resourceRelease, Code: "invalid", Field: "target_commitish"})
	}
	previous, base, err := s.previousTag(ctx, x, v, r, g, head, asked)
	if err != nil {
		return notes{}, err
	}
	cfg, err := notesConfig(x, g, r.DefaultBranch, asked.config)
	if err != nil {
		return notes{}, err
	}
	merged, err := s.pulls.MergedPulls(ctx, v, r.ID)
	if err != nil {
		return notes{}, fmt.Errorf("merged pull requests: %w", err)
	}
	since := g.Store.Between(base, head.SHA)
	page := webURL + r.FullName()
	var pulls []releasenotes.Pull
	for _, p := range merged {
		if slices.Contains(since, p.MergeCommit) {
			pulls = append(pulls, releasenotes.Pull{
				Number: p.Number, Title: p.Title, Author: p.Author.Login, URL: fmt.Sprintf("%s/pull/%d", page, p.Number),
				Labels: p.Labels, First: p.First && p.Author.Kind != orgproj.KindBot,
			})
		}
	}
	return notes{name: releasenotes.Name(asked.tag), body: releasenotes.Body(page, asked.tag, previous, pulls, cfg)}, nil
}

// previousTag is the tag a release's notes start from, and its commit: the
// one named, or else the tag of the published release nearest before this
// one, which is the one of the latest created_at among those whose tag's
// commit this release's has in its history (believed: GitHub's page calls the
// choice "Previous tag: auto" and says no more; RL21). "" and "" for a release
// with none before it.
func (s *service) previousTag(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, g prproj.GitObjects, head *gitmodel.Commit, asked notesAsked) (tag, sha string, err error) {
	commitOf := func(tag string) (string, bool) {
		ref, ok := g.Store.Ref(gitmodel.TagsPrefix + tag)
		if !ok {
			return "", false
		}
		o, ok := g.Store.Peel(ref)
		return o.SHA, ok && o.Kind == gitmodel.KindCommit
	}
	if asked.previous != "" {
		sha, ok := commitOf(asked.previous)
		if !ok {
			return "", "", x.unrecorded("a previous_tag_name that is no tag of a commit")()
		}
		return asked.previous, sha, nil
	}
	list, err := s.pulls.Releases(ctx, v, r.ID, prproj.ReleasesByCreated, false, projection.PageArgs{Size: maxPerPage})
	if err != nil {
		return "", "", releaseRead(x, err)
	}
	if list.Total > len(list.Items) {
		return "", "", x.notImplemented(fmt.Sprintf("the previous tag of a release's notes, of a repository with more than %d releases: name it (previous_tag_name)", maxPerPage))
	}
	for _, rel := range list.Items { // the latest created_at first
		if rel.Draft || rel.TagName == asked.tag {
			continue
		}
		if sha, ok := commitOf(rel.TagName); ok && g.Store.IsAncestor(sha, head.SHA) {
			return rel.TagName, sha, nil
		}
	}
	return "", "", nil
}

// notesConfig is the configuration of a repository's notes, read on its
// default branch (believed: the page has it made there): the file named, or
// the repository's own, or none.
func notesConfig(x *exchange, g prproj.GitObjects, branch, path string) (releasenotes.Config, error) {
	tip, ok := g.Store.Tip(branch)
	paths := notesConfigPaths()
	if path != "" {
		paths = []string{path}
	}
	for _, p := range paths {
		text, there := "", false
		if ok {
			text, there = tip.Files[p]
		}
		if !there {
			continue
		}
		cfg, err := releasenotes.ParseConfig(text)
		if err != nil {
			return cfg, x.notImplemented("release notes by the configuration in " + p + ", which the twin can't read as GitHub's page has it: " + err.Error())
		}
		return cfg, nil
	}
	if path != "" {
		return releasenotes.Config{}, x.unrecorded("a configuration_file_path that names no file")()
	}
	return releasenotes.Config{}, nil
}

// ReposGenerateReleaseNotes is POST /repos/{owner}/{repo}/releases/generate-notes:
// 200 with a name and a body, which "are not saved anywhere". For who can
// push (believed: its page asks a token for contents at write).
func (s *service) ReposGenerateReleaseNotes(ctx context.Context, req *oas.ReposGenerateReleaseNotesReq, params oas.ReposGenerateReleaseNotesParams) (oas.ReposGenerateReleaseNotesRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.releaseWriteRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	n, err := s.releaseNotes(ctx, x, v, r, notesAsked{
		tag: req.TagName, target: req.TargetCommitish.Value, previous: req.PreviousTagName.Value, config: req.ConfigurationFilePath.Value,
	})
	if err != nil {
		return nil, err
	}
	return &oas.ReleaseNotesContent{Name: n.name, Body: n.body}, nil
}
