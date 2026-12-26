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
	data, err := io.ReadAll(r.Body)
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			err = fmt.Errorf("%w. Put a larger one at /_twin/blobs/{digest}, and name it in the job's report", err)
		}
		control.Fail(w, fmt.Errorf("%w: read the zip: %w", control.ErrBadRequest, err))
		return
	}
	a, repo, err := c.twin.JobArtifact(r.Context(), job, prdomain.JobArtifact{Name: name, RetentionDays: days}, data)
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
