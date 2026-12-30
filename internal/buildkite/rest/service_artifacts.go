package rest

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/buildproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
)

func (s *service) ArtifactsListArtifactsForBuild(ctx context.Context, params oas.ArtifactsListArtifactsForBuildParams) ([]oas.Artifact, error) {
	p, b, err := s.build(ctx, params.PipelineSlug, params.BuildNumber)
	if err != nil {
		return nil, err
	}
	return s.listArtifacts(ctx, exchangeFrom(ctx).buildAddress(p, b), buildproj.ArtifactFilter{Build: b.ID})
}

func (s *service) ArtifactsListArtifactsForJob(ctx context.Context, _ oas.ArtifactsListArtifactsForJobParams) ([]oas.Artifact, error) {
	return s.listOfJob(ctx)
}

func (s *service) ArtifactsListArtifactsForJobInBuild(ctx context.Context, _ oas.ArtifactsListArtifactsForJobInBuildParams) ([]oas.Artifact, error) {
	return s.listOfJob(ctx)
}

func (s *service) listOfJob(ctx context.Context) ([]oas.Artifact, error) {
	l, err := s.command(ctx)
	if err != nil {
		return nil, err
	}
	return s.listArtifacts(ctx, l.address, buildproj.ArtifactFilter{Job: l.job.ID})
}

func (s *service) listArtifacts(ctx context.Context, at address, f buildproj.ArtifactFilter) ([]oas.Artifact, error) {
	x := exchangeFrom(ctx)
	f.State, f.Path = builddomain.ArtifactState(x.query.Get("state")), x.query.Get("path")
	if f.State != "" && !slices.Contains(builddomain.ArtifactStates(), f.State) { // "Returns a 422 Unprocessable Entity error for unknown values"
		return nil, x.fail(http.StatusUnprocessableEntity, "Invalid state: "+string(f.State))
	}
	p := x.page()
	got, err := s.Read.Builds.Artifacts(ctx, s.Clock.Now(), f, p.args())
	if err != nil {
		return nil, fmt.Errorf("list: %w", err)
	}
	x.link(p, got.Total)
	all := make([]object, len(got.Items))
	for i, a := range got.Items {
		all[i] = artifact(at, a)
	}
	return representAll[oas.Artifact](all)
}

func artifact(at address, a buildproj.Artifact) object {
	url := at.api + "/jobs/" + a.Job + "/artifacts/" + a.UUID
	return object{
		"id": a.UUID, "job_id": a.Job, "url": url, "download_url": url + "/download", "state": string(a.State),
		"path": a.Path, "dirname": path.Dir(a.Path), "filename": path.Base(a.Path), "mime_type": a.MimeType, "file_size": a.Size, "sha1sum": a.SHA1,
		"glob_path": nil, "original_path": nil, // "deprecated and now return null"
	}
}

// artifact is the artifact of the path, deleted or not, or a 404.
func (s *service) artifact(ctx context.Context) (located, buildproj.Artifact, error) {
	x := exchangeFrom(ctx)
	l, err := s.command(ctx)
	if err != nil {
		return l, buildproj.Artifact{}, err
	}
	id, _ := x.op.param("id", x.path)
	a, err := s.Read.Builds.Artifact(ctx, s.Clock.Now(), l.job.ID, id)
	return l, a, x.found(err, msgNoArtifact)
}

func (s *service) ArtifactsGetArtifact(ctx context.Context, _ oas.ArtifactsGetArtifactParams) (*oas.Artifact, error) {
	return s.answerArtifact(ctx)
}

func (s *service) ArtifactsGetArtifactInBuild(ctx context.Context, _ oas.ArtifactsGetArtifactInBuildParams) (*oas.Artifact, error) {
	return s.answerArtifact(ctx)
}

// there is artifact without one that is deleted, which "will not be returned by the
// artifact APIs".
func (s *service) there(ctx context.Context) (located, buildproj.Artifact, error) {
	l, a, err := s.artifact(ctx)
	if err == nil && a.State == builddomain.ArtifactGone {
		return l, a, exchangeFrom(ctx).fail(http.StatusNotFound, msgNoArtifact)
	}
	return l, a, err
}

func (s *service) answerArtifact(ctx context.Context) (*oas.Artifact, error) {
	l, a, err := s.there(ctx)
	if err != nil {
		return nil, err
	}
	return represent[oas.Artifact](artifact(l.address, a))
}

func (s *service) ArtifactsDeleteArtifact(ctx context.Context, _ oas.ArtifactsDeleteArtifactParams) error {
	return s.deleteArtifact(ctx)
}

func (s *service) ArtifactsDeleteArtifactInBuild(ctx context.Context, _ oas.ArtifactsDeleteArtifactInBuildParams) error {
	return s.deleteArtifact(ctx)
}

func (s *service) deleteArtifact(ctx context.Context) error {
	l, a, err := s.there(ctx)
	if err != nil {
		return err
	}
	_, err = s.append(ctx, builddomain.ArtifactDeleted{JobRef: l.ref(exchangeFrom(ctx).token.Organization.Slug), Artifact: &a.Number})
	return err
}

func (s *service) ArtifactsDownloadArtifact(ctx context.Context, _ oas.ArtifactsDownloadArtifactParams) (*oas.ArtifactDownload, error) {
	return s.linkArtifact(ctx)
}

func (s *service) ArtifactsDownloadArtifactInBuild(ctx context.Context, _ oas.ArtifactsDownloadArtifactInBuildParams) (*oas.ArtifactDownload, error) {
	return s.linkArtifact(ctx)
}

// linkArtifact answers with an address that has the bytes: "in the response body and the
// Location HTTP header".
func (s *service) linkArtifact(ctx context.Context) (*oas.ArtifactDownload, error) {
	x := exchangeFrom(ctx)
	_, a, err := s.artifact(ctx)
	if err != nil {
		return nil, err
	}
	switch a.State {
	case builddomain.ArtifactFinished:
	case builddomain.ArtifactGone:
		return nil, x.fail(http.StatusGone, "Artifact has been deleted")
	case builddomain.ArtifactExpired:
		x.problem = problem{http.StatusGone, problemBody{Message: "Artifact has expired", ExpiredAt: millis(a.ExpiresAt())}}
		return nil, ErrProblem
	case builddomain.ArtifactNew, builddomain.ArtifactError:
		return nil, x.notImplemented("downloading an artifact whose state is `" + string(a.State) + "`, of which no page says what is answered")
	}
	url := x.api + s.Links.Link(a.UUID, a.Path, s.Clock.Now())
	x.header.Set("Location", url)
	return represent[oas.ArtifactDownload](object{"url": url})
}

// storageError is how the storage that Buildkite keeps artifacts in, Amazon S3, says no
// (believed).
type storageError struct {
	XMLName struct{} `xml:"Error"`
	Code    string   `xml:"Code"`
	Message string   `xml:"Message"`
}

func writeStorageError(w http.ResponseWriter, status int, code, message string) {
	body, _ := xml.Marshal(storageError{Code: code, Message: message}) // texts always do
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, xml.Header+string(body)) // the client has gone
}

// rangeOf is an answer to a request for a part of a file. When there is no such part, it
// says so as the storage does and not as net/http.
type rangeOf struct {
	http.ResponseWriter

	refused bool
}

func (w *rangeOf) WriteHeader(status int) {
	if status != http.StatusRequestedRangeNotSatisfiable {
		w.ResponseWriter.WriteHeader(status)
		return
	}
	w.refused = true
	w.Header().Del("Content-Length")
	w.Header().Del("X-Content-Type-Options")
	writeStorageError(w.ResponseWriter, status, "InvalidRange", "The requested range is not satisfiable")
}

func (w *rangeOf) Write(p []byte) (int, error) {
	if w.refused { // net/http's own words
		return len(p), nil
	}
	return w.ResponseWriter.Write(p) //nolint:wrapcheck // the writer it stands for
}

// download answers an address that linkArtifact gave, which asks for no token and counts
// against no limit, as it isn't the API's. Its end is asked before anything else.
func (h *Handler) download(ctx context.Context, x *exchange, r *http.Request) error {
	refuse := func(status int, code, message string) error {
		x.after = func(w http.ResponseWriter, _ *http.Request) {
			writeStorageError(w, status, code, message)
		}
		return nil
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return refuse(http.StatusMethodNotAllowed, "MethodNotAllowed", "The specified method is not allowed against this resource.")
	}
	uuid, signed, over := h.Links.Good(r.URL.Path, r.URL.Query(), h.Clock.Now())
	switch {
	case !signed:
		return refuse(http.StatusForbidden, "SignatureDoesNotMatch", "The request signature we calculated does not match the signature you provided.")
	case over:
		return refuse(http.StatusForbidden, "AccessDenied", "Request has expired")
	}
	a, err := h.Read.Builds.ArtifactByUUID(ctx, h.Clock.Now(), uuid)
	if errors.Is(err, orgproj.ErrNotFound) || err == nil && a.State != builddomain.ArtifactFinished {
		return refuse(http.StatusNotFound, "NoSuchKey", "The specified key does not exist.")
	}
	if err != nil {
		return fmt.Errorf("an artifact: %w", err)
	}
	sends := origin.Origin{Fail: func(w http.ResponseWriter, message string) {
		writeJSON(w, http.StatusInternalServerError, problemBody{Message: message})
	}}
	stream := sends.Blob(h.Blobs, a.Digest, http.Header{"Content-Type": {a.MimeType}})
	x.after = func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			w = &rangeOf{ResponseWriter: w}
		}
		stream(w, r)
	}
	return nil
}
