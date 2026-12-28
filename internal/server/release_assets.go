package server

import (
	"errors"
	"net/http"
	"regexp"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/releaseasset"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// assetDownloads answers what a release's assets are downloaded from
// (docs/domain-releases.md#downloads): the links that the API redirects to,
// and github.com's own addresses of an asset, which redirect to such a link.
type assetDownloads struct {
	twin  *twin.Twin
	links releaseasset.Links
	store *blob.Store
}

// errAssetLink means a link isn't one of the twin's as it was made, or its time is over.
var errAssetLink = errors.New("this link isn't good, or has expired: links to a release's asset last five minutes, so ask for another")

// answer is the asset that a link leads to, or the part of it asked for, and counts
// the download. What there is may have changed since the link was given.
func (a *assetDownloads) answer(r *http.Request) (origin.Answer, error) {
	id, disposition, ok := a.links.Good(r.URL.Path, r.URL.Query(), a.twin.Clock().Now())
	if !ok {
		return refuseLink(http.StatusForbidden, errAssetLink.Error()), nil
	}
	file, err := a.twin.Pulls().ReleaseAssetFile(r.Context(), id)
	if errors.Is(err, prproj.ErrNotFound) {
		return refuseLink(http.StatusNotFound, "the asset was deleted since the link to it was made"), nil
	}
	if err != nil {
		return nil, err //nolint:wrapcheck // the twin's own failure, and it says what it read
	}
	answer, err := origin.Blob(a.store, file.Digest, http.Header{
		"Content-Type": {releaseasset.ContentType}, "Content-Disposition": {disposition},
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // as above
	}
	if r.Method == http.MethodGet {
		if err := a.twin.CountAssetDownload(file.Repo, id); err != nil {
			return nil, err //nolint:wrapcheck // as above
		}
	}
	return answer, nil
}

// The addresses of an asset on github.com: of a release by its tag, and of the latest
// release ("the suffix is /releases/latest/download/asset-name.zip").
var (
	taggedAsset = regexp.MustCompile(`^/([^/]+)/([^/]+)/releases/download/([^/]+)/([^/]+)$`)
	latestAsset = regexp.MustCompile(`^/([^/]+)/([^/]+)/releases/latest/download/([^/]+)$`)
)

// assetPage says what asset a path on github.com names: tag is "" for the latest
// release's.
func assetPage(path string) (repo, tag, name string, ok bool) {
	if m := taggedAsset.FindStringSubmatch(path); m != nil {
		return m[1] + "/" + m[2], m[3], m[4], true
	}
	if m := latestAsset.FindStringSubmatch(path); m != nil {
		return m[1] + "/" + m[2], "", m[3], true
	}
	return "", "", "", false
}

// page answers github.com's address of an asset, as nobody: a 302 to a link to its
// bytes, for a published release of a public repository. Anything else is a 404,
// as github.com answers who isn't signed in; what it answers a request with a
// credential for what is private isn't known, and is refused by name.
func (a *assetDownloads) page(r *http.Request) (origin.Answer, error) {
	full, tag, name, _ := assetPage(r.URL.Path)
	asset, err := a.named(r, full, tag, name)
	switch {
	case errors.Is(err, orgproj.ErrNotFound) && r.Header.Get("Authorization") != "":
		return refuseLink(http.StatusNotImplemented, "not implemented: GitHub's answer to a download from github.com's address with a credential, of an asset that nobody without one is shown"), nil
	case errors.Is(err, orgproj.ErrNotFound):
		return refuseLink(http.StatusNotFound, "Not Found"), nil
	case err != nil:
		return nil, err
	}
	link := a.links.Link(asset.ID, asset.Name, a.twin.Clock().Now())
	return func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, link, http.StatusFound) }, nil
}

func (a *assetDownloads) named(r *http.Request, full, tag, name string) (prproj.ReleaseAsset, error) {
	repo, err := a.twin.Reader().Repo(r.Context(), "", full)
	if err != nil {
		return prproj.ReleaseAsset{}, err //nolint:wrapcheck // page asks which it is
	}
	return a.twin.Pulls().ReleaseAssetNamed(r.Context(), "", repo.ID, tag, name) //nolint:wrapcheck // as above
}

// assetPagesOr sends github.com's addresses of releases' assets to pages and
// everything else to next.
func assetPagesOr(pages, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, _, _, ok := assetPage(r.URL.Path); ok {
			pages.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}
