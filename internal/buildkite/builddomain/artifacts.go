package builddomain

import (
	"crypto/sha1" //nolint:gosec // G505: what an agent sums an artifact with
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Event types of artifacts.
const (
	TypeArtifactUploaded eventlog.Type = "artifact_uploaded"
	TypeArtifactDeleted  eventlog.Type = "artifact_deleted"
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

// artifact is one of a job's.
type artifact struct {
	path    string
	waiting bool // it is new
	deleted bool
}

// waits is the job's artifact of a path whose upload was begun and hasn't ended, or nil.
func (j *job) waits(path string) *artifact {
	for _, a := range j.artifacts {
		if a.waiting && !a.deleted && a.path == path {
			return a
		}
	}
	return nil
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
	// event hasn't the bytes: of one that is new or failed, both, and of a blob too
	// large for its event the sum.
	SHA1Sum string `json:"sha1sum,omitempty"`
	Size    *int64 `json:"file_size,omitempty"`
}

// EventType implements eventlog.Payload.
func (ArtifactUploaded) EventType() eventlog.Type { return TypeArtifactUploaded }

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
	if p.SHA1Sum == "" && p.Content != nil && p.Content.Inline() {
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

func (p ArtifactUploaded) check(d *Domain, ev eventlog.Event) error {
	_, j, err := d.reported(ev, p.JobRef, "uploading artifacts", working()...)
	if err != nil {
		return err
	}
	if len(j.artifacts) >= MaxArtifacts && j.waits(p.Path) == nil {
		return p.invalid("a job has %d artifacts at most", MaxArtifacts)
	}
	return p.checkFile(d)
}

func (p ArtifactUploaded) invalid(format string, args ...any) error {
	return fmt.Errorf("%w: artifact %q: %s", eventlog.ErrInvalid, p.Path, fmt.Sprintf(format, args...))
}

// checkFile is what can be said of the file whatever job left it.
func (p ArtifactUploaded) checkFile(d *Domain) error {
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
		if err := d.checkContent(*p.Content); err != nil {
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

func (p ArtifactUploaded) apply(d *Domain, _ eventlog.Event) {
	b, j, err := d.job(p.JobRef)
	if err != nil {
		return
	}
	a := j.waits(p.Path)
	if a == nil {
		a = &artifact{path: p.Path}
		j.artifacts = append(j.artifacts, a)
	}
	a.waiting = p.State == ArtifactNew
	d.did(b, j, p.JobRef, p)
}

// ArtifactDeleted is a user deleting an artifact, for good.
type ArtifactDeleted struct {
	JobRef

	// Artifact is its number among the job's: how many it had uploaded before it.
	Artifact *int `json:"artifact"`
}

// EventType implements eventlog.Payload.
func (ArtifactDeleted) EventType() eventlog.Type { return TypeArtifactDeleted }

func (p ArtifactDeleted) check(d *Domain, ev eventlog.Event) error {
	if err := d.org.RequireAdministrator(ev, p.Organization); err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	_, j, err := d.job(p.JobRef)
	if err != nil {
		return err
	}
	if p.Artifact == nil {
		return fmt.Errorf("%w: which artifact of job %d isn't said", eventlog.ErrInvalid, *p.Job)
	}
	if *p.Artifact < 0 || *p.Artifact >= len(j.artifacts) {
		return fmt.Errorf("%w: job %d has no artifact %d", eventlog.ErrReference, *p.Job, *p.Artifact)
	}
	if j.artifacts[*p.Artifact].deleted {
		return fmt.Errorf("%w: artifact %d of job %d is deleted", eventlog.ErrInvalid, *p.Artifact, *p.Job)
	}
	return nil
}

func (p ArtifactDeleted) apply(d *Domain, _ eventlog.Event) {
	if _, j, err := d.job(p.JobRef); err == nil {
		j.artifacts[*p.Artifact].deleted = true
	}
}
