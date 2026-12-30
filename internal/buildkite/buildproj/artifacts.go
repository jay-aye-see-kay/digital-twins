package buildproj

import (
	"context"
	"strings"
	"time"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Retention is how long an artifact is kept, "measured from each artifact's upload
// date": what most plans have, and the longest that the Free one does
// (docs/buildkite.md, B6 and B71).
const Retention = 30 * 24 * time.Hour

// Artifact is an artifact at a moment.
type Artifact struct {
	ID        int64
	UUID, Job string // the job's is its UUID
	JobNumber int
	Number    int // among the job's
	Path      string
	MimeType  string
	Size      int64
	SHA1      string
	State     builddomain.ArtifactState
	// Digest is of its bytes, or empty if the twin has none.
	Digest     digest.Digest
	UploadedAt time.Time
}

// ExpiresAt is when the artifact's retention runs out.
func (a Artifact) ExpiresAt() time.Time { return a.UploadedAt.Add(Retention) }

// ArtifactFilter is what a list of artifacts is narrowed by. What is empty asks for
// nothing, but that a deleted one is listed only by its state.
type ArtifactFilter struct {
	Build, Job int64
	State      builddomain.ArtifactState
	Path       string // may have a * for any text
}

// artifactState is an artifact's state, given the last moment whose uploads have
// expired.
const artifactState = `iif(a.state = 'finished' AND a.uploaded_at <= ?, 'expired', a.state)`

func expired(now time.Time) string { return projection.FormatTime(now.Add(-Retention)) }

// Artifacts are a build's or a job's as they are now, in the order they were uploaded.
func (r *Reader) Artifacts(ctx context.Context, now time.Time, f ArtifactFilter, page projection.PageArgs) (projection.Paged[Artifact], error) {
	var c conditions
	if f.Build != 0 {
		c.and(`a.build_id = ?`, f.Build)
	}
	if f.Job != 0 {
		c.and(`a.job_id = ?`, f.Job)
	}
	if f.State == "" {
		c.and(`a.state <> 'deleted'`)
	} else {
		c.and(artifactState+` = ?`, expired(now), string(f.State))
	}
	if f.Path != "" {
		c.either(`a.path`, []string{f.Path}, strings.Contains(f.Path, "*"))
	}
	return r.artifacts(ctx, now, c, page)
}

// Artifact is a job's artifact with a UUID, deleted or not, or orgproj.ErrNotFound.
func (r *Reader) Artifact(ctx context.Context, now time.Time, job int64, uuid string) (Artifact, error) {
	return only(r.artifacts(ctx, now, conditions{[]string{`a.job_id = ?`, `a.uuid = ?`}, []any{job, uuid}}, projection.PageArgs{Size: 1}))
}

// ArtifactByUUID is Artifact of any job, for a link that says no more.
func (r *Reader) ArtifactByUUID(ctx context.Context, now time.Time, uuid string) (Artifact, error) {
	return only(r.artifacts(ctx, now, conditions{[]string{`a.uuid = ?`}, []any{uuid}}, projection.PageArgs{Size: 1}))
}

func (r *Reader) artifacts(ctx context.Context, now time.Time, c conditions, page projection.PageArgs) (projection.Paged[Artifact], error) {
	return list(ctx, r, projection.Spec[Artifact]{
		Select:     `a.id, a.uuid, j.uuid, j.number, a.number, a.path, a.mime_type, a.size, a.sha1, ` + artifactState + `, coalesce(a.digest, ''), a.uploaded_at`,
		SelectArgs: []any{expired(now)},
		From:       `FROM artifacts a JOIN jobs j ON j.id = a.job_id`, Where: c.where, Args: c.args, ID: `a.id`, Page: page,
		Scan: func(scan func(dest ...any) error) (Artifact, error) {
			var a Artifact
			return a, scan(&a.ID, &a.UUID, &a.Job, &a.JobNumber, &a.Number, &a.Path, &a.MimeType, &a.Size, &a.SHA1, &a.State, &a.Digest, orgproj.Time(&a.UploadedAt))
		},
	})
}
