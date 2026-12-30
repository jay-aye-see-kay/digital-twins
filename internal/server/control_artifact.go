package server

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// artifactsPath is where a job's artifacts are left, whose zip is the body.
const artifactsPath = "/__control/actions/artifacts"

// What is wrong with a request to have a job leave an artifact.
var (
	errArtifactParam = errors.New("not a parameter of this request, or twice")
	errWholeNumber   = errors.New("not a whole number from 1")
)

type jobArtifactJSON struct {
	ID         int64         `json:"id"`
	Name       string        `json:"name"`
	Digest     digest.Digest `json:"digest"`
	Size       int64         `json:"size_in_bytes"`
	ExpiresAt  string        `json:"expires_at"`
	Repository string        `json:"repository"`
	Job        int64         `json:"job"`
}

// jobArtifact has a running job leave an artifact: its parameters say which job and what
// it is called, and the body is the archive (docs/actions.md#artifacts).
func (c *ownControl) jobArtifact(w http.ResponseWriter, r *http.Request) {
	job, days, name, err := artifactParams(r.URL.Query())
	if err != nil {
		control.Fail(w, fmt.Errorf("%w: want the job's ID and a name, such as ?job=292&name=junit&retention_days=5, and the zip as the body: %w", control.ErrBadRequest, err))
		return
	}
	// Of any size, and as slow as it comes: the twin is held for a chunk at a time.
	zip, err := c.twin.Blobs().Upload()
	if err != nil {
		control.Fail(w, err)
		return
	}
	defer zip.Cancel() //nolint:errcheck // the twin's own fault, which whoever wrote has met too
	if _, err := io.Copy(zip, r.Body); err != nil {
		control.Fail(w, fmt.Errorf("%w: read the zip: %w", control.ErrBadRequest, err))
		return
	}
	if err := zip.Flush(); err != nil {
		control.Fail(w, err)
		return
	}
	a, repo, err := c.twin.JobArtifact(r.Context(), job, prdomain.JobArtifact{Name: name, RetentionDays: days}, zip)
	if err != nil {
		control.Fail(w, err)
		return
	}
	control.WriteJSON(w, http.StatusCreated, jobArtifactJSON{
		ID: a.ID, Name: a.Name, Digest: a.Digest, Size: a.Size, ExpiresAt: projection.FormatTime(a.ExpiresAt), Repository: repo, Job: job,
	})
}

func artifactParams(query url.Values) (job int64, days int, name string, err error) {
	for _, param := range slices.Sorted(maps.Keys(query)) {
		value := query[param][0]
		if len(query[param]) > 1 {
			return 0, 0, "", fmt.Errorf("%q: %w", param, errArtifactParam)
		}
		switch param {
		case "job":
			job, err = strconv.ParseInt(value, 10, 64)
		case "retention_days":
			days, err = strconv.Atoi(value)
			if err == nil && days < 1 {
				err = errWholeNumber
			}
		case "name":
			name = value
		default:
			err = errArtifactParam
		}
		if err != nil {
			return 0, 0, "", fmt.Errorf("%q: %w", param, err)
		}
	}
	if job < 1 {
		err = errNoJob
	}
	return job, days, name, err
}

// runArtifactJSON is an artifact as its run's jobs are told of it: what GitHub's API has of
// it, and a link to its archive that needs no credential, good for a minute.
type runArtifactJSON struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Size    int64  `json:"size_in_bytes"`
	Digest  string `json:"digest"`
	Expired bool   `json:"expired"`
	URL     string `json:"archive_download_url,omitempty"`
}

// runArtifacts is GET /__control/actions/artifacts?job=<ID>: what the jobs of the job's run have
// left so far, the newest first. GitHub tells a runner so in a protocol of its own
// (docs/actions.md#artifacts).
func (c *ownControl) runArtifacts(w http.ResponseWriter, r *http.Request) {
	job, err := strconv.ParseInt(r.URL.Query().Get("job"), 10, 64)
	if err != nil || job <= 0 || len(r.URL.Query()) != 1 {
		control.Fail(w, fmt.Errorf("%w: want a job by its ID, as in ?job=292", control.ErrBadRequest))
		return
	}
	list, err := c.twin.RunArtifacts(r.Context(), job)
	if err != nil {
		control.Fail(w, err)
		return
	}
	now := c.twin.Clock().Now()
	out := struct {
		Artifacts []runArtifactJSON `json:"artifacts"`
	}{Artifacts: []runArtifactJSON{}}
	for _, a := range list {
		item := runArtifactJSON{ID: a.ID, Name: a.Name, Size: a.Size, Digest: a.Digest.String(), Expired: a.Expired(now)}
		if !item.Expired {
			item.URL = "http://" + r.Host + c.artifacts.Link(a.ID, a.Name, now)
		}
		out.Artifacts = append(out.Artifacts, item)
	}
	control.WriteJSON(w, http.StatusOK, out)
}
