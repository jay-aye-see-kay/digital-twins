package builddomain

import (
	"crypto/sha1" //nolint:gosec // G505: what an agent sums an artifact with
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Write types of artifacts.
const (
	TypeArtifactUploaded write.Type = "artifact_uploaded"
	TypeArtifactDeleted  write.Type = "artifact_deleted"
)

// MaxArtifacts is how many a job can upload, and MaxArtifact the largest there is
// (docs/buildkite.md, B6).
const (
	MaxArtifacts = 5000
	MaxArtifact  = 10 << 30
)

// ArtifactState is how far an artifact's upload is. That it has expired is read off the
// clock.
type ArtifactState string

// The states of an artifact.
const (
	ArtifactNew      ArtifactState = "new"   // "registered but not yet uploaded"
	ArtifactError    ArtifactState = "error" // "failed to upload"
	ArtifactFinished ArtifactState = "finished"
	ArtifactGone     ArtifactState = "deleted"
	ArtifactExpired  ArtifactState = "expired"
)

// ArtifactStates are all of them.
func ArtifactStates() []ArtifactState {
	return []ArtifactState{ArtifactNew, ArtifactError, ArtifactFinished, ArtifactGone, ArtifactExpired}
}

// artifacts is how many the job has uploaded, deleted ones too.
func (j job) artifacts(db statedb.DB) (n int) {
	db.Get(`SELECT coalesce(max(number) + 1, 0) FROM artifacts WHERE job_id = ?`, []any{j.id}, &n)
	return n
}

// begun is the ID of the job's first artifact of a path whose upload was begun and hasn't
// ended, or 0.
func (j job) begun(db statedb.DB, path string) (id int64) {
	db.Get(`SELECT id FROM artifacts WHERE job_id = ? AND path = ? AND state = 'new' ORDER BY id LIMIT 1`, []any{j.id, path}, &id)
	return id
}

// ArtifactUploaded is a job that runs leaving a file. With its content it is finished;
// with a state it is told only that the upload was begun, or that it failed. Told again
// of a path whose upload was begun, it says how that one ended.
type ArtifactUploaded struct {
	JobRef

	Path     string `json:"path"` // with slashes, such as log/test.log
	MimeType string `json:"mime_type"`
	// State is new or error for an artifact with no content.
	State   ArtifactState `json:"state,omitempty"`
	Content *blob.Content `json:"content,omitempty"`
	// SHA1Sum and Size are the file's, as the agent says. They have to be said where the
	// write hasn't the bytes: of one that is new or failed, both, and of a blob too
	// large for its write the sum.
	SHA1Sum string `json:"sha1sum,omitempty"`
	Size    *int64 `json:"file_size,omitempty"`
}

// WriteType implements write.Payload.
func (ArtifactUploaded) WriteType() write.Type { return TypeArtifactUploaded }

// Blobs implements blob.Namer.
func (p ArtifactUploaded) Blobs() []blob.Ref {
	if p.Content == nil {
		return nil
	}
	return []blob.Ref{p.Content.Ref}
}

var sha1Pattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Sum is the file's SHA-1, and Bytes how large it is.
func (p ArtifactUploaded) Sum() string {
	if p.SHA1Sum == "" && p.Content != nil && p.Content.Brought() {
		sum := sha1.Sum(p.Content.Data) //nolint:gosec // G401: as above
		return hex.EncodeToString(sum[:])
	}
	return p.SHA1Sum
}

// Bytes is the file's size.
func (p ArtifactUploaded) Bytes() int64 {
	switch {
	case p.Content != nil:
		return p.Content.Size
	case p.Size != nil:
		return *p.Size
	}
	return -1
}

func checkArtifactUploaded(db statedb.DB, w write.Write, p ArtifactUploaded) error {
	_, j, err := reported(db, w, p.JobRef, "uploading artifacts", working()...)
	if err != nil {
		return err
	}
	if j.artifacts(db) >= MaxArtifacts && j.begun(db, p.Path) == 0 {
		return p.invalid("a job has %d artifacts at most", MaxArtifacts)
	}
	return p.checkFile(db)
}

func (p ArtifactUploaded) invalid(format string, args ...any) error {
	return fmt.Errorf("%w: artifact %q: %s", write.ErrInvalid, p.Path, fmt.Sprintf(format, args...))
}

// checkFile is what can be said of the file whatever job left it.
func (p ArtifactUploaded) checkFile(db statedb.DB) error {
	invalid := p.invalid
	for segment := range strings.SplitSeq(p.Path, "/") {
		if segment == "" || segment == "." || segment == ".." { // which a client folds away in an address
			return invalid("a path names a file, from the job's directory, with nothing empty, . or .. in it")
		}
	}
	if strings.TrimSpace(p.MimeType) == "" {
		return invalid("mime_type isn't given")
	}
	if p.Content != nil {
		if p.State != "" {
			return invalid("one with content is finished, and says no state")
		}
		if err := checkContent(db, *p.Content); err != nil {
			return err
		}
		if p.Size != nil {
			return invalid("its content says its size")
		}
	} else if p.State != ArtifactNew && p.State != ArtifactError {
		return invalid("one with no content has the state new or error")
	}
	if size := p.Bytes(); size < 0 || size > MaxArtifact {
		return invalid("file_size is 0 to 10 GiB, and has to be said of one with no content")
	}
	if sum := p.Sum(); !sha1Pattern.MatchString(sum) {
		return invalid("sha1sum has to be said, as 40 hex digits")
	} else if bare := (ArtifactUploaded{Content: p.Content}).Sum(); bare != "" && bare != sum {
		return invalid("its sha1sum is %s", bare)
	}
	return nil
}

func applyArtifactUploaded(tx statedb.Tx, w write.Write, p ArtifactUploaded) {
	b, j := p.checked(tx)
	state, digest := p.State, any(nil)
	if p.Content != nil {
		state, digest = ArtifactFinished, string(p.Content.Digest)
	}
	if id := j.begun(tx.DB, p.Path); id != 0 {
		tx.Exec(`UPDATE artifacts SET state = ?, digest = ?, mime_type = ?, size = ?, sha1 = ?, uploaded_at = ? WHERE id = ?`,
			string(state), digest, p.MimeType, p.Bytes(), p.Sum(), statedb.FormatTime(w.At), id)
	} else {
		tx.Exec(`INSERT INTO artifacts (id, uuid, job_id, build_id, number, path, mime_type, size, sha1, state, digest, uploaded_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			w.Seq, ids.UUID(w.At, w.Seq, 0), j.id, b.id, j.artifacts(tx.DB), p.Path, p.MimeType, p.Bytes(), p.Sum(), string(state), digest, statedb.FormatTime(w.At))
	}
	j.leaves(tx, p.JobRef, p)
}

// ArtifactDeleted is a user deleting an artifact, for good.
type ArtifactDeleted struct {
	JobRef

	// Artifact is its number among the job's: how many it had uploaded before it.
	Artifact *int `json:"artifact"`
}

// WriteType implements write.Payload.
func (ArtifactDeleted) WriteType() write.Type { return TypeArtifactDeleted }

func checkArtifactDeleted(db statedb.DB, w write.Write, p ArtifactDeleted) error {
	if err := orgdomain.RequireAdministrator(db, w, p.Organization); err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	_, j, err := p.find(db)
	if err != nil {
		return err
	}
	if p.Artifact == nil {
		return fmt.Errorf("%w: which artifact of job %d isn't said", write.ErrInvalid, *p.Job)
	}
	if *p.Artifact < 0 || *p.Artifact >= j.artifacts(db) {
		return missing(NoArtifact, "job %d has no artifact %d", *p.Job, *p.Artifact)
	}
	if db.Has(`SELECT 1 FROM artifacts WHERE job_id = ? AND number = ? AND state = 'deleted'`, j.id, *p.Artifact) {
		return why(NoArtifact, fmt.Sprintf("artifact %d of job %d is deleted", *p.Artifact, *p.Job))
	}
	return nil
}

func applyArtifactDeleted(tx statedb.Tx, _ write.Write, p ArtifactDeleted) {
	_, j := p.checked(tx)
	tx.Exec(`UPDATE artifacts SET state = 'deleted' WHERE job_id = ? AND number = ?`, j.id, *p.Artifact)
}
