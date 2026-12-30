package rest

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The artifacts of workflow runs (card 331, docs/actions.md#artifacts). A download is a
// redirect to a link that ends after a minute, which the server answers without holding
// the twin (internal/server).

// What a download is refused with. The statuses are documented for an expired one, and
// believed for a caller without a credential; the words are remembered (A59).
const (
	msgArtifactExpired = "Artifact has expired"
	msgArtifactScope   = "You must have the actions scope to download artifacts."
)

// ActionsListArtifactsForRepo is GET /repos/{owner}/{repo}/actions/artifacts.
func (s *service) ActionsListArtifactsForRepo(ctx context.Context, p oas.ActionsListArtifactsForRepoParams) (*oas.ActionsListArtifactsForRepoOKHeaders, error) {
	list, total, link, err := s.workflowArtifacts(ctx, p.Owner, p.Repo, 0, "", artifactListParams{name: p.Name, perPage: p.PerPage, page: p.Page})
	if err != nil {
		return nil, err
	}
	return &oas.ActionsListArtifactsForRepoOKHeaders{Link: link, Response: oas.ActionsListArtifactsForRepoOK{TotalCount: total, Artifacts: list}}, nil
}

// ActionsListWorkflowRunArtifacts is GET
// /repos/{owner}/{repo}/actions/runs/{run_id}/artifacts: those of all its attempts.
func (s *service) ActionsListWorkflowRunArtifacts(ctx context.Context, p oas.ActionsListWorkflowRunArtifactsParams) (*oas.ActionsListWorkflowRunArtifactsOKHeaders, error) {
	if p.RunID < 1 {
		return nil, exchangeFrom(ctx).notFound() // 0 would be every run's
	}
	list, total, link, err := s.workflowArtifacts(ctx, p.Owner, p.Repo, int64(p.RunID), "/runs/"+strconv.Itoa(p.RunID), artifactListParams{p.Name, p.Direction, p.PerPage, p.Page})
	if err != nil {
		return nil, err
	}
	return &oas.ActionsListWorkflowRunArtifactsOKHeaders{Link: link, Response: oas.ActionsListWorkflowRunArtifactsOK{TotalCount: total, Artifacts: list}}, nil
}

type artifactListParams struct{ name, direction, perPage, page oas.OptString }

// workflowArtifacts is a page of a repository's artifacts, or one run's if that isn't 0,
// with the count and the links of the whole list, whose path under the repository's
// Actions begins with under. As with a page of runs, one with an artifact that the twin
// can't represent is refused, naming it.
func (s *service) workflowArtifacts(ctx context.Context, owner, repo string, run int64, under string, p artifactListParams) ([]oas.Artifact, int, oas.OptString, error) {
	x, v, none := exchangeFrom(ctx), auth.ViewerFrom(ctx), oas.OptString{}
	r, err := s.checkReadRepo(ctx, x, v, owner, repo)
	if err != nil {
		return nil, 0, none, err
	}
	if p.name.Set && p.name.Value == "" {
		return nil, 0, none, x.notImplemented("GitHub's answer to an empty name in a list of artifacts")
	}
	if d := p.direction; d.Set && d.Value != ascending && d.Value != "desc" {
		return nil, 0, none, x.notImplemented("GitHub's answer to direction=" + d.Value + " in a list of artifacts")
	}
	pg, err := x.paginate(p.perPage.Value, p.page.Value)
	if err != nil {
		return nil, 0, none, err
	}
	list, err := s.pulls.Artifacts(ctx, v, r.ID, prproj.ArtifactFilter{Run: run, Name: p.name.Value}, p.direction.Value == ascending, pg.args())
	if err != nil {
		return nil, 0, none, actionsReadError(x, err)
	}
	out := make([]oas.Artifact, 0, len(list.Items))
	for _, a := range list.Items {
		o, err := represented[oas.Artifact](s.artifactObj(x, r, a))
		if err != nil {
			return nil, 0, none, x.inList(fmt.Sprintf("artifact %d", a.ID), err)
		}
		out = append(out, *o)
	}
	return out, list.Total, optLink(x.link(fmt.Sprintf("/repositories/%d/actions%s/artifacts", r.ID, under), pg, list.Total)), nil
}

// ActionsGetArtifact is GET /repos/{owner}/{repo}/actions/artifacts/{artifact_id}.
func (s *service) ActionsGetArtifact(ctx context.Context, p oas.ActionsGetArtifactParams) (*oas.Artifact, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, p.Owner, p.Repo)
	if err != nil {
		return nil, err
	}
	a, err := s.pulls.Artifact(ctx, v, r.ID, int64(p.ArtifactID))
	if err != nil {
		return nil, actionsReadError(x, err)
	}
	return represented[oas.Artifact](s.artifactObj(x, r, a))
}

// artifactObj is an artifact, as the description has it: no answer with one was seen.
func (s *service) artifactObj(x *exchange, r orgproj.Repo, a prproj.Artifact) (*obj, error) {
	if a.Run.HeadRepository == nil {
		return nil, x.notImplemented("the head_repository_id of an artifact of a workflow run whose branch is in a repository that is deleted, that the viewer can't see, or that the twin can't tell")
	}
	api := x.repoAPI(r.FullName()) + "/actions/artifacts/" + strconv.FormatInt(a.ID, 10)
	return newObj().set("id", a.ID).set("node_id", a.NodeID()).set("name", a.Name).set("size_in_bytes", a.Size).
		set("url", api).set("archive_download_url", api+"/zip").set("expired", a.Expired(s.clock.Now())).
		set("digest", a.Digest.String()).set("created_at", timestamp(a.CreatedAt)).
		// Nothing changes one once it is there.
		set("updated_at", timestamp(a.CreatedAt)).set("expires_at", timestamp(a.ExpiresAt)).
		set("workflow_run", newObj().set("id", a.Run.ID).set("repository_id", r.ID).set("head_repository_id", a.Run.HeadRepository.ID).
			set("head_branch", optString(a.HeadBranch)).set("head_sha", a.HeadSHA)), nil
}

// ActionsDownloadArtifact is GET
// /repos/{owner}/{repo}/actions/artifacts/{artifact_id}/{archive_format}. Unlike the reads'
// pages, its own doesn't say that no credential is needed for what is public, and asks a
// classic token for repo "to use this endpoint", whatever the repository.
func (s *service) ActionsDownloadArtifact(ctx context.Context, p oas.ActionsDownloadArtifactParams) (oas.ActionsDownloadArtifactRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, p.Owner, p.Repo)
	if err != nil {
		return nil, err
	}
	if v == "" {
		return nil, x.fail(http.StatusUnauthorized, msgArtifactScope)
	}
	if err := x.requireScope(func() error { return x.fail(http.StatusForbidden, msgArtifactScope) }, scopeRepo); err != nil {
		return nil, err
	}
	a, err := s.pulls.Artifact(ctx, v, r.ID, int64(p.ArtifactID))
	now := s.clock.Now()
	switch {
	case err != nil:
		return nil, actionsReadError(x, err)
	case p.ArchiveFormat != "zip":
		return nil, x.notImplemented("GitHub's answer to the archive format " + p.ArchiveFormat + ", which must be zip")
	case a.Expired(now):
		return nil, x.fail(http.StatusGone, msgArtifactExpired)
	case s.artifacts == nil:
		return nil, x.notImplemented("artifacts, by a twin that was made without links to them")
	}
	return &oas.ActionsDownloadArtifactFound{Location: oas.NewOptString(x.api + s.artifacts.Link(a.ID, a.Name, now))}, nil
}

// ActionsDeleteArtifact is DELETE /repos/{owner}/{repo}/actions/artifacts/{artifact_id}: 204.
func (s *service) ActionsDeleteArtifact(ctx context.Context, p oas.ActionsDeleteArtifactParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.actionsWriteRepo(ctx, x, v, p.Owner, p.Repo, func(orgproj.Repo) scopeCheck { return x.requireAccepted })
	if err != nil {
		return err
	}
	return s.command(x, v, prdomain.WorkflowArtifactDeleted{Repo: r.FullName(), Artifact: int64(p.ArtifactID)}, refusals{
		notAllowed: x.needRepoAdmin,
		reference:  x.notFound,
	})
}
