package rest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// A release's assets (card 358, docs/domain-releases.md#assets): the upload,
// the two reads, the update and the deletion, and the redirect to an asset's
// bytes. Every rule is believed, from GitHub's pinned description and pages.

const (
	opGetReleaseAsset    = "repos/get-release-asset"
	opUploadReleaseAsset = "repos/upload-release-asset"
	opUpdateReleaseAsset = "repos/update-release-asset"
	opDeleteReleaseAsset = "repos/delete-release-asset"
	mediaOctetStream     = "application/octet-stream"
	resourceReleaseAsset = "ReleaseAsset"
	// assetState is the state of every asset here: an upload is whole or
	// isn't there, so none is left "open" (or "starter", which the page on
	// uploading names and the description doesn't).
	assetState = "uploaded"
	// noAssets is the answer of a twin that has nowhere to keep them.
	noAssets = "release assets, by a twin that was made without a blob store"
)

// acceptsOctetStream takes application/octet-stream out of an Accept header,
// and says whether it was there: it asks get-release-asset for the asset's
// bytes ("set the Accept header of the request to application/octet-stream").
func acceptsOctetStream(accept []string) (bool, []string) {
	var rest []string
	found := false
	for _, value := range accept {
		for raw := range strings.SplitSeq(value, ",") {
			if name, _, _ := strings.Cut(raw, ";"); strings.EqualFold(strings.TrimSpace(name), mediaOctetStream) {
				found = true
				continue
			}
			rest = append(rest, raw)
		}
	}
	if !found {
		return false, accept
	}
	if len(rest) == 0 {
		return true, nil
	}
	return true, []string{strings.Join(rest, ",")}
}

// accepted is the request's Accept header as the media types are chosen
// from it: for get-release-asset without application/octet-stream, which asks
// for the asset's bytes and is no media type of the JSON.
func (x *exchange) accepted(r *http.Request) []string {
	accept := r.Header.Values("Accept")
	if x.op.id == opGetReleaseAsset {
		x.octet, accept = acceptsOctetStream(accept)
	}
	return accept
}

// bodyType gives the generated server the one type of body its description
// has: JSON (jsonBody), and for an asset's upload application/octet-stream,
// keeping the Content-Type it was sent with, which is the asset's.
func bodyType(x *exchange, r *http.Request) {
	if x.op.id != opUploadReleaseAsset {
		jsonBody(r)
		return
	}
	x.uploadType = r.Header.Get("Content-Type")
	r.Header.Set("Content-Type", mediaOctetStream)
}

// releasePage is the last part of a release's page on github.com, and of its
// assets' download addresses: its tag, or a draft's "untagged-" name.
func releasePage(r prproj.Release) string {
	if r.Draft {
		return untaggedName(r.ID)
	}
	return r.TagName
}

// assetObj is an asset as REST shows it. browser_download_url is github.com's
// path on the twin's own origin, as a clone's is, so that following it comes
// back to the twin (docs/domain-releases.md#downloads).
func (x *exchange) assetObj(repo string, rel prproj.Release, a prproj.ReleaseAsset) *obj {
	return newObj().
		set("url", x.repoAPI(repo)+"/releases/assets/"+strconv.FormatInt(a.ID, 10)).
		set("browser_download_url", x.api+"/"+repo+"/releases/download/"+releasePage(rel)+"/"+a.Name).
		set("id", a.ID).set("node_id", a.NodeID()).set("name", a.Name).set("label", a.Label).
		set("state", assetState).set("content_type", a.ContentType).set("size", a.Size).set("digest", a.Digest.String()).
		set("download_count", a.DownloadCount).
		set("created_at", timestamp(a.CreatedAt)).set("updated_at", timestamp(a.UpdatedAt)).
		set("uploader", x.simpleUser(a.Uploader.Actor))
}

// assetsOf are all of a release's assets, as its body lists them.
func (s *service) assetsOf(ctx context.Context, x *exchange, v auth.Viewer, repo string, rel prproj.Release) ([]*obj, error) {
	list, err := s.pulls.ReleaseAssets(ctx, v, rel.RepoID, rel.ID, projection.PageArgs{Size: prdomain.MaxReleaseAssets})
	if err != nil {
		return nil, fmt.Errorf("release %d's assets: %w", rel.ID, err)
	}
	out := make([]*obj, len(list.Items))
	for i, a := range list.Items {
		out[i] = x.assetObj(repo, rel, a)
	}
	return out, nil
}

// assetOf is the asset an operation names, with its release, as the viewer
// reads them: a draft's is a 404 to who can't push.
func (s *service) assetOf(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, id int) (prproj.Release, prproj.ReleaseAsset, error) {
	a, err := s.pulls.ReleaseAsset(ctx, v, r.ID, int64(id))
	if err != nil {
		return prproj.Release{}, a, releaseRead(x, err)
	}
	rel, err := s.pulls.Release(ctx, v, r.ID, a.ReleaseID)
	if err != nil {
		return rel, a, releaseRead(x, err)
	}
	return rel, a, nil
}

func (x *exchange) asset(repo string, rel prproj.Release, a prproj.ReleaseAsset) (*oas.ReleaseAsset, error) {
	var out oas.ReleaseAsset
	if err := decodeInto(x.assetObj(repo, rel, a), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ReposListReleaseAssets is GET
// /repos/{owner}/{repo}/releases/{release_id}/assets: the release's assets in
// the order they were uploaded (believed), paged with a Link header.
func (s *service) ReposListReleaseAssets(ctx context.Context, params oas.ReposListReleaseAssetsParams) (*oas.ReposListReleaseAssetsOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	r, err := s.checkReadRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	rel, err := s.pulls.Release(ctx, v, r.ID, int64(params.ReleaseID))
	if err != nil {
		return nil, releaseRead(x, err)
	}
	list, err := s.pulls.ReleaseAssets(ctx, v, r.ID, rel.ID, pg.args())
	if err != nil {
		return nil, releaseRead(x, err)
	}
	objs := make([]*obj, len(list.Items))
	for i, a := range list.Items {
		objs[i] = x.assetObj(r.FullName(), rel, a)
	}
	items, err := decodeAll[oas.ReleaseAsset](objs)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repositories/%d/releases/%d/assets", r.ID, rel.ID)
	return &oas.ReposListReleaseAssetsOKHeaders{Link: optLink(x.link(path, pg, list.Total)), Response: items}, nil
}

// ReposGetReleaseAsset is GET /repos/{owner}/{repo}/releases/assets/{asset_id}:
// the asset, or with "Accept: application/octet-stream" a 302 to its bytes
// ("The API will either redirect the client to the location, or stream it
// directly if possible"; the twin always redirects), at a link that needs no
// credential and ends after releaseasset.Lifetime.
func (s *service) ReposGetReleaseAsset(ctx context.Context, params oas.ReposGetReleaseAssetParams) (oas.ReposGetReleaseAssetRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	rel, a, err := s.assetOf(ctx, x, v, r, params.AssetID)
	if err != nil {
		return nil, err
	}
	if !x.octet {
		return x.asset(r.FullName(), rel, a)
	}
	if s.assetLinks == nil {
		return nil, x.notImplemented(noAssets)
	}
	x.location = x.api + s.assetLinks.Link(a.ID, a.Name, s.clock.Now())
	return &oas.Found{}, nil
}

// assetRefusals are an asset write's answers to what the domain refuses: the
// release's own, and the 422 of a name that is taken (believed: as GitHub's
// clients report it).
func (s *service) assetRefusals(x *exchange, r orgproj.Repo) refusals {
	out := s.releaseRefusals(x, r)
	out.cases = append([]refusalCase{
		{err: prdomain.ErrReleaseAssetTaken, answer: func() error {
			return x.validationFailed(msgValidationFailed, fieldError{Resource: resourceReleaseAsset, Code: "already_exists", Field: fieldName})
		}},
		{err: prdomain.ErrReleaseAsset, answer: x.unrecorded("an asset without a name or a content type")},
	}, out.cases...)
	return out
}

// ReposUploadReleaseAsset is POST
// /repos/{owner}/{repo}/releases/{release_id}/assets?name=…&label=…, with the
// file as its body and the file's type as its Content-Type: 201 with the
// asset. GitHub takes it on uploads.github.com, and the twin on its API's
// origin, where a release's upload_url points. A body of more than the
// twin's 32 MiB is refused by name.
func (s *service) ReposUploadReleaseAsset(ctx context.Context, req oas.ReposUploadReleaseAssetReq, params oas.ReposUploadReleaseAssetParams) (oas.ReposUploadReleaseAssetRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.releaseWriteRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	rel, err := s.pulls.Release(ctx, v, r.ID, int64(params.ReleaseID))
	if err != nil {
		return nil, releaseRead(x, err)
	}
	contentType := x.uploadType
	if _, _, err := mime.ParseMediaType(contentType); err != nil {
		return nil, x.unrecorded("an upload without a Content-Type that is a media type")()
	}
	if !params.Name.Set {
		return nil, x.unrecorded("an upload without a name")()
	}
	data, err := io.ReadAll(req.Data)
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return nil, x.notImplemented(fmt.Sprintf("an asset of more than %d MiB, which is all the twin's API reads of a request", control.MaxBody>>20)) //nolint:mnd // bytes in a MiB
		}
		return nil, fmt.Errorf("read the asset: %w", err)
	}
	// A twin without a blob store still takes what fits in its event.
	file := blob.NewRef(data)
	if s.assetStore != nil {
		var withdraw func()
		file, withdraw = s.assetStore.Offer(data)
		defer withdraw()
	} else if !file.Inline() {
		return nil, x.notImplemented(noAssets)
	}
	p := prdomain.ReleaseAssetUploaded{Repo: r.FullName(), Release: rel.ID, Name: params.Name.Value, ContentType: contentType, File: file}
	if label := params.Label.Value; label != "" {
		p.Label = &label
	}
	ev, err := s.commandEvent(x, v, p, s.assetRefusals(x, r))
	if err != nil {
		return nil, err
	}
	a, err := s.pulls.ReleaseAsset(ctx, v, r.ID, ev.Seq)
	if err != nil {
		return nil, fmt.Errorf("asset %d after its upload: %w", ev.Seq, err)
	}
	return x.asset(r.FullName(), rel, a)
}

// ReposUpdateReleaseAsset is PATCH
// /repos/{owner}/{repo}/releases/assets/{asset_id}: 200 with the asset, its
// name or its label changed. What the body restates changes nothing. An
// empty label takes the label away (believed).
func (s *service) ReposUpdateReleaseAsset(ctx context.Context, req oas.OptReposUpdateReleaseAssetReq, params oas.ReposUpdateReleaseAssetParams) (*oas.ReleaseAsset, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.releaseWriteRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	rel, a, err := s.assetOf(ctx, x, v, r, params.AssetID)
	if err != nil {
		return nil, err
	}
	if state, ok := req.Value.State.Get(); ok && state != assetState {
		return nil, x.notImplemented("an asset's state set to " + strconv.Quote(state))
	}
	p := prdomain.ReleaseAssetEdited{Repo: r.FullName(), Asset: a.ID}
	if name, ok := req.Value.Name.Get(); ok && name != a.Name {
		p.Name = &name
	}
	if label, ok := req.Value.Label.Get(); ok && (a.Label == nil && label != "" || a.Label != nil && *a.Label != label) {
		p.Label = &label
	}
	if p.Name != nil || p.Label != nil {
		if err := s.command(x, v, p, s.assetRefusals(x, r)); err != nil {
			return nil, err
		}
		if a, err = s.pulls.ReleaseAsset(ctx, v, r.ID, a.ID); err != nil {
			return nil, fmt.Errorf("asset %d after its update: %w", a.ID, err)
		}
	}
	return x.asset(r.FullName(), rel, a)
}

// ReposDeleteReleaseAsset is DELETE
// /repos/{owner}/{repo}/releases/assets/{asset_id}: 204, and its name is free.
func (s *service) ReposDeleteReleaseAsset(ctx context.Context, params oas.ReposDeleteReleaseAssetParams) (oas.ReposDeleteReleaseAssetRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.releaseWriteRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	_, a, err := s.assetOf(ctx, x, v, r, params.AssetID)
	if err != nil {
		return nil, err
	}
	if err := s.command(x, v, prdomain.ReleaseAssetDeleted{Repo: r.FullName(), Asset: a.ID}, s.assetRefusals(x, r)); err != nil {
		return nil, err
	}
	return &oas.ReposDeleteReleaseAssetNoContent{}, nil
}
