package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// A job's token (card 325, docs/actions.md#job-tokens): how whoever plays a runner gets
// what GitHub gives one with its job.

var errNoJob = errors.New("no job")

type jobTokenRequest struct {
	Job int64 `json:"job"`
	// Token is the string it is to have; left out, the twin draws one of GitHub's form.
	Token string `json:"token,omitempty"`
}

// jobTokenJSON is what GitHub's answer to an App has of an installation token, and whose
// it is.
type jobTokenJSON struct {
	Token       string            `json:"token"`
	ExpiresAt   string            `json:"expires_at"`
	Permissions map[string]string `json:"permissions"`
	Repository  string            `json:"repository"`
	Job         int64             `json:"job"`
}

func (c *ownControl) jobToken(w http.ResponseWriter, r *http.Request) {
	var req jobTokenRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	err := dec.Decode(&req)
	if err == nil && req.Job <= 0 {
		err = errNoJob
	}
	if err != nil {
		control.Fail(w, fmt.Errorf(`%w: want a job by its ID, such as {"job": 292}: %w`, control.ErrBadRequest, err))
		return
	}
	g, repo, err := c.twin.JobToken(r.Context(), req.Job, req.Token)
	if err != nil {
		control.Fail(w, err)
		return
	}
	control.WriteJSON(w, http.StatusCreated, jobTokenJSON{
		Token: g.Token, ExpiresAt: projection.FormatTime(*g.ExpiresAt), Permissions: g.Permissions, Repository: repo, Job: g.Job,
	})
}
