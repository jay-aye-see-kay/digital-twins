package server

import (
	"errors"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/artifact"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// artifactDownloads answers the links that artifacts are downloaded from
// (docs/actions.md#artifacts).
type artifactDownloads struct {
	twin  *twin.Twin
	links artifact.Links
	store *blob.Store
}

// answer is the archive that a link leads to, or the part of it asked for. What there is may
// have changed since the link was given.
func (a *artifactDownloads) answer(r *http.Request) (origin.Answer, error) {
	now := a.twin.Clock().Now()
	id, disposition, ok := a.links.Good(r.URL.Path, r.URL.Query(), now)
	if !ok {
		return refuseLink(http.StatusForbidden, errLink.Error()), nil
	}
	file, err := a.twin.Pulls().ArtifactFile(r.Context(), id)
	if errors.Is(err, prproj.ErrNotFound) || err == nil && file.Expired(now) {
		return refuseLink(http.StatusNotFound, "the artifact was deleted, or has expired, since the link to it was made"), nil
	}
	if err != nil {
		return nil, err //nolint:wrapcheck // the twin's own failure, and it says what it read
	}
	return origin.Blob(a.store, file.Digest, http.Header{ //nolint:wrapcheck // as above
		"Content-Type": {artifact.ContentType}, "Content-Disposition": {disposition},
	})
}

func refuseLink(status int, why string) origin.Answer {
	return func(w http.ResponseWriter, _ *http.Request) { linkRefused(w, status, why) }
}
