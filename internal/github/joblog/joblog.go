// Package joblog is what the logs of GitHub Actions' jobs are as downloaded: a job's or a
// step's text (Write), a run's archive (WriteArchive), and the links they are had from
// (Links). Whether a job has a log is decided from what its runner told (Job, Step,
// Archive), once as the link is given and again as it is followed, and both hold the
// twin. Writing doesn't, and holds no log in memory. The rules, and how sure each is, are
// in docs/actions.md#logs.
package joblog

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Why there is no log to give.
var (
	// ErrNone means GitHub has none: the job isn't over, or no runner had it, or the log
	// was deleted.
	ErrNone = errors.New("there is no log")
	// ErrExpired means it was kept for Retention, and is deleted since.
	ErrExpired = errors.New("the log has expired")
	// ErrUntold means GitHub would have one, and the twin wasn't told what it says or
	// doesn't know how GitHub shows it: "not implemented", by the name in the error.
	ErrUntold = errors.New("the log isn't known")
)

// Retention is how long a log is kept where nobody chose otherwise (prproj.JobLog.Kept
// has the repository's days): "retained for 90 days before they are
// automatically deleted".
const Retention = 90 * 24 * time.Hour

// timeForm is how the runner writes the time in front of each line, and the service the
// one in a link: .NET's round-trip form, in UTC.
const timeForm = "2006-01-02T15:04:05.0000000Z"

// bom is the byte order mark that a text of .NET's may begin with.
const bom = "\ufeff"

// stamp is a line with the runner's time in front.
var stamp = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{7}Z[ \r\n]`)

// Part is some of a log: a blob, and the time that its lines get if they have none.
type Part struct {
	prproj.LogBlob

	At time.Time
}

// readable is why a job's log can't be had whatever its runner told, or nil.
func readable(j prproj.JobLog, now time.Time) error {
	switch {
	case j.Status != prdomain.CheckCompleted:
		return fmt.Errorf("%w: job %d isn't over", ErrNone, j.JobID)
	case !j.Ran:
		return fmt.Errorf("%w: no runner had job %d", ErrNone, j.JobID)
	case j.Deleted:
		return fmt.Errorf("%w: that of job %d was deleted", ErrNone, j.JobID)
	case expired(j, now):
		return fmt.Errorf("%w: that of job %d", ErrExpired, j.JobID)
	}
	return nil
}

// expired is whether the logs of the attempt that ran the job have had their time.
func expired(j prproj.JobLog, now time.Time) bool {
	return !now.Before(j.RanFor.Add(j.Kept))
}

// Job is a job's log as its parts.
func Job(j prproj.JobLog, now time.Time) ([]Part, error) {
	if err := readable(j, now); err != nil {
		return nil, err
	}
	if j.Whole != nil {
		return []Part{{*j.Whole, startOf(j, nil)}}, nil
	}
	var parts []Part
	var without *prproj.StepLog
	for i := range j.Steps {
		s := &j.Steps[i]
		switch {
		case s.Log != nil:
			parts = append(parts, Part{*s.Log, startOf(j, s)})
		case s.Conclusion != prdomain.ConclusionSkipped && without == nil:
			without = s
		}
	}
	switch {
	case len(parts) == 0:
		return nil, fmt.Errorf("%w: that of job %d, %q, whose runner told none in its reports (docs/actions.md#logs)", ErrUntold, j.JobID, j.Name)
	case without != nil:
		return nil, fmt.Errorf("%w: that of step %d, %q, of job %d, %q, which other steps have (docs/actions.md#logs)", ErrUntold, without.Number, without.Name, j.JobID, j.Name)
	}
	return parts, nil
}

// Step is the log of a job's step, by its number.
func Step(j prproj.JobLog, number int, now time.Time) ([]Part, error) {
	if err := readable(j, now); err != nil {
		return nil, err
	}
	i := slices.IndexFunc(j.Steps, func(s prproj.StepLog) bool { return s.Number == number })
	if i < 0 || j.Steps[i].Conclusion == prdomain.ConclusionSkipped {
		return nil, fmt.Errorf("%w: job %d has no step %d, or skipped it", ErrNone, j.JobID, number)
	}
	s := &j.Steps[i]
	if s.Log == nil {
		return nil, fmt.Errorf("%w: that of step %d, %q, of job %d, %q, whose runner told none for it (docs/actions.md#logs)", ErrUntold, number, s.Name, j.JobID, j.Name)
	}
	return []Part{{*s.Log, startOf(j, s)}}, nil
}

// startOf is when a step started, or its job.
func startOf(j prproj.JobLog, s *prproj.StepLog) time.Time {
	switch {
	case s != nil && s.StartedAt != nil:
		return *s.StartedAt
	case j.StartedAt != nil:
		return *j.StartedAt
	}
	return j.RanFor
}

// Check is whether the parts are all in the store, so that an answer isn't begun that
// can't be ended.
func Check(store *blob.Store, parts []Part) error {
	for _, p := range parts {
		if size, err := store.Stat(p.Digest); err != nil {
			return fmt.Errorf("a log: %w", err)
		} else if size != p.Size {
			return fmt.Errorf("a log: %w: %s has %d bytes, not %d", ErrStored, p.Digest, size, p.Size)
		}
	}
	return nil
}

// ErrStored means the store doesn't have what the log was recorded with.
var ErrStored = errors.New("the stored blob has another size")

// Write writes a log. A part whose first line has the runner's time in front is what a
// runner uploads, and is written as it is. Any other is what the job printed, and each of
// its lines gets the part's time. One part begins on a line of its own after another.
func Write(w io.Writer, store *blob.Store, parts []Part) error {
	out := bufio.NewWriterSize(w, copySize)
	for i, p := range parts {
		if err := writePart(out, store, p, i == 0, i == len(parts)-1); err != nil {
			return err
		}
	}
	if err := out.Flush(); err != nil {
		return fmt.Errorf("write a log: %w", err)
	}
	return nil
}

// copySize is how much of a log is in memory, twice.
const copySize = 64 << 10

func writePart(w *bufio.Writer, store *blob.Store, p Part, first, last bool) error {
	f, err := store.Open(p.Digest)
	if err != nil {
		return fmt.Errorf("read a log: %w", err)
	}
	defer f.Close() //nolint:errcheck // it was read
	r := bufio.NewReaderSize(f, copySize)
	head, _ := r.Peek(len(bom) + len(timeForm) + 1) // what is wrong shows as it is read
	if rest, ok := bytes.CutPrefix(head, []byte(bom)); ok {
		head = rest
		_, _ = r.Discard(len(bom))
		if first { // a log has one at most, where it begins
			_, _ = w.WriteString(bom)
		}
	}
	told := stamp.Match(head)
	front := p.At.UTC().Format(timeForm) + " "
	atStart := true
	for {
		// A line may be longer than what is held of it, and then comes in pieces.
		piece, err := r.ReadSlice('\n')
		if atStart && len(piece) > 0 && !told {
			_, _ = w.WriteString(front)
		}
		if len(piece) > 0 {
			atStart = piece[len(piece)-1] == '\n'
			if _, err := w.Write(piece); err != nil { // the writer keeps its first error
				return fmt.Errorf("write a log: %w", err)
			}
		}
		switch {
		case err == nil, errors.Is(err, bufio.ErrBufferFull):
			continue
		case !errors.Is(err, io.EOF):
			return fmt.Errorf("read a log: %w", err)
		}
		if !atStart && (!told || !last) {
			_ = w.WriteByte('\n')
		}
		return nil
	}
}
