package prdomain

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"hash/crc32"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// The artifacts of GitHub Actions' jobs (card 331, docs/actions.md#artifacts). A runner
// tells those its job left in its reports (CheckRunUpdated.Artifacts), and who can write to
// the repository deletes one (WorkflowArtifactDeleted).

// TypeWorkflowArtifactDeleted is an artifact of a workflow run deleted.
const TypeWorkflowArtifactDeleted eventlog.Type = "workflow_artifact_deleted"

// MaxRetentionDays is how long an artifact is kept where nobody chose otherwise
// (orgdomain.Retention): a workflow "cannot exceed the retention limit set by the
// repository".
const MaxRetentionDays = orgdomain.DefaultRetentionDays

// ErrArtifact means that what a report calls an artifact can't be one. It is wrapped with
// an eventlog kind.
var ErrArtifact = errors.New("not an artifact")

// JobArtifact is an artifact as its job uploads it: a name, and one archive of files. It has
// either Files or Zip.
type JobArtifact struct {
	Name string `json:"name"`
	// Files are texts by their paths in the archive, which the twin makes (Archive): enough
	// for a test report. The archive has to fit in its event (blob.InlineMax).
	Files map[string]string `json:"files,omitempty"`
	// Zip is the archive itself, of any files.
	Zip *blob.Ref `json:"zip,omitempty"`
	// RetentionDays is the workflow's retention-days, 0 for the default.
	RetentionDays int `json:"retention_days,omitempty"`
}

// Kept is for how long it can be downloaded, in a repository that keeps artifacts for limit
// days: its own days, and never more than those ("cannot exceed the retention limit set by
// the repository"; that more is cut to the limit, and not refused, is believed).
func (a JobArtifact) Kept(limit int) time.Duration {
	days := a.RetentionDays
	if days == 0 || days > limit {
		days = limit
	}
	return time.Duration(days) * 24 * time.Hour //nolint:mnd // a day
}

// Ref is its archive, with the digest and the size that GitHub shows.
func (a JobArtifact) Ref() blob.Ref {
	if a.Zip != nil {
		return *a.Zip
	}
	return blob.NewRef(Archive(a.Files))
}

// Archive is a zip of texts by their paths. The same files are the same bytes whatever Go
// version writes them, and so have one digest: they aren't compressed, are in the order of
// their paths, and are dated 1980, the first year a zip can say.
func Archive(files map[string]string) []byte {
	var out bytes.Buffer // whose Write never fails
	z := zip.NewWriter(&out)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		text := files[name]
		const utf8Names, january1980 = 0x800, 1<<5 | 1
		h := &zip.FileHeader{
			Name: name, Method: zip.Store, Flags: utf8Names, CRC32: crc32.ChecksumIEEE([]byte(text)),
			CompressedSize64: uint64(len(text)), UncompressedSize64: uint64(len(text)),
			ModifiedDate: january1980, //nolint:staticcheck // CreateRaw writes this field and not Modified
		}
		// With its size before it, not after: some readers of streams refuse a stored file
		// without, java.util.zip's among them.
		if w, err := z.CreateRaw(h); err == nil {
			_, _ = w.Write([]byte(text))
		}
	}
	_ = z.Close()
	return out.Bytes()
}

// WorkflowArtifactDeleted is someone with write, or an App with actions at write, deleting
// an artifact by its database ID, for good.
type WorkflowArtifactDeleted struct {
	Repo     string `json:"repo"`
	Artifact int64  `json:"artifact"`
}

// EventType implements eventlog.Payload.
func (WorkflowArtifactDeleted) EventType() eventlog.Type { return TypeWorkflowArtifactDeleted }

// artifact is what the domain knows of one, for its rules.
type artifact struct {
	suite   int64
	attempt int
	name    string
}

// checkArtifacts checks the artifacts in a report of a job, whose other parts are checked.
func (p CheckRunUpdated) checkArtifacts(d *Domain, cs *checkState, run *checkRun) error {
	if len(p.Artifacts) == 0 {
		return nil
	}
	invalid := func(format string, args ...any) error {
		return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, ErrArtifact, fmt.Sprintf(format, args...))
	}
	switch {
	case run.status == CheckQueued && p.Runner == nil:
		return invalid("job %d has left artifacts, and no runner has started it", p.Run)
	case len(p.Artifacts) >= ids.ChildrenPerSequence:
		return invalid("%d in one report, of %d at most", len(p.Artifacts), ids.ChildrenPerSequence-1)
	}
	told := map[string]bool{}
	for _, a := range p.Artifacts {
		if told[a.Name] || cs.taken[artifact{run.suite, run.attempt, a.Name}] {
			return invalid("attempt %d of the workflow run has one called %q, which can't be changed: delete it first, or give this another name", run.attempt, a.Name)
		}
		told[a.Name] = true
		if err := a.check(d.blobs); err != nil {
			return err
		}
	}
	return nil
}

// badInName are the characters that no artifact's name has, nor a file's path in one but
// for the slash: those some file system refuses (believed, docs/actions.md#artifacts).
const badInName = `\":<>|*?`

func (a JobArtifact) check(blobs blob.Source) error {
	invalid := func(format string, args ...any) error {
		return fmt.Errorf("%w: %w: %q %s", eventlog.ErrInvalid, ErrArtifact, a.Name, fmt.Sprintf(format, args...))
	}
	control := func(s string) bool { return !utf8.ValidString(s) || strings.ContainsFunc(s, unicode.IsControl) }
	switch {
	case a.Name == "":
		return invalid("is no name")
	case strings.ContainsAny(a.Name, badInName+"/") || control(a.Name):
		return invalid(`has a character that no name has: one of %s/ or a line's end`, badInName)
	case a.RetentionDays < 0 || a.RetentionDays > orgdomain.MaxPrivateRetention:
		return invalid("is kept for %d days: from 1 to %d, or leave it out", a.RetentionDays, orgdomain.MaxPrivateRetention)
	case (a.Zip == nil) == (len(a.Files) == 0):
		return invalid(`has "files", texts by their paths, or a "zip", and one of them`)
	}
	if a.Zip != nil {
		return a.checkZip(blobs)
	}
	for _, path := range slices.Sorted(maps.Keys(a.Files)) {
		if path == "." || !fs.ValidPath(path) || strings.ContainsAny(path, badInName) || control(path) {
			return invalid("has a file %q, which isn't a path such as reports/junit.xml", path)
		}
		for up := path; strings.Contains(up, "/"); {
			up = up[:strings.LastIndex(up, "/")]
			if _, file := a.Files[up]; file {
				return invalid("has a file %q, and another in it, %q", up, path)
			}
		}
	}
	if size := len(Archive(a.Files)); size > blob.InlineMax {
		return invalid(`comes to %d bytes, and one of over %d can't be in its event: put its zip at /_twin/blobs/{digest} and say "zip", or POST it to /_twin/actions/artifacts`, size, blob.InlineMax)
	}
	return nil
}

// checkZip checks that the archive is there and is one, by its list of files alone.
func (a JobArtifact) checkZip(blobs blob.Source) error {
	kind := eventlog.ErrInvalid
	err := blobs.Check(*a.Zip)
	if errors.Is(err, blob.ErrMissing) {
		kind = eventlog.ErrReference
		err = fmt.Errorf("%w. One of more than %d bytes is put at /_twin/blobs/{digest} first", err, blob.InlineMax)
	}
	if err != nil {
		return fmt.Errorf("%w: %w: the zip of %q: %w", kind, ErrArtifact, a.Name, err)
	}
	f, err := blobs.File(*a.Zip)
	if err != nil {
		return fmt.Errorf("%w: %w: the zip of %q: %w", kind, ErrArtifact, a.Name, err)
	}
	defer f.Close() //nolint:errcheck // a read-only file
	if _, err := zip.NewReader(f, a.Zip.Size); err != nil {
		return fmt.Errorf("%w: %w: what is given as the zip of %q isn't one (docs/actions.md, open question A60): %w", kind, ErrArtifact, a.Name, err)
	}
	return nil
}

// applyArtifacts records them, each with the ID ids.Child(sequence, i+1).
func (p CheckRunUpdated) applyArtifacts(cs *checkState, run *checkRun, seq int64) {
	for i, a := range p.Artifacts {
		is := artifact{run.suite, run.attempt, a.Name}
		cs.artifacts[ids.Child(seq, i+1)], cs.taken[is] = is, true
	}
}

func (p WorkflowArtifactDeleted) check(d *Domain, ev eventlog.Event) error {
	a, err := d.actionsWriter(ev, p.Repo)
	if err != nil {
		return err
	}
	if _, ok := a.rs.checks().artifacts[p.Artifact]; !ok {
		return fmt.Errorf("%w: artifact %d in %s", eventlog.ErrReference, p.Artifact, p.Repo)
	}
	return nil
}

func (p WorkflowArtifactDeleted) apply(d *Domain, _ eventlog.Event) {
	cs := d.state(p.Repo).checks()
	delete(cs.taken, cs.artifacts[p.Artifact])
	delete(cs.artifacts, p.Artifact)
}

// WorkflowArtifact is the newest artifact of a name that a workflow run left, by the run's
// check suite, or false. The story builder asks it.
func (d *Domain) WorkflowArtifact(repo string, suite int64, name string) (id int64, ok bool) {
	rs := d.current(repo)
	if rs == nil || rs.check == nil {
		return 0, false
	}
	for i, a := range rs.check.artifacts {
		if a.suite == suite && a.name == name {
			id = max(id, i)
		}
	}
	return id, id != 0
}
