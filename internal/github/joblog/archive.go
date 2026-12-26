package joblog

import (
	"archive/zip"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Omitted are the files of GitHub's archive that the twin's hasn't, for the header that
// says so: what the service itself wrote of each job, such as how its if: was evaluated
// (documented, "Viewing job condition expression logs").
const Omitted = "*/system.txt"

// File is a file of an archive.
type File struct {
	Name  string
	Parts []Part
}

// Archive is the files of a run's archive: for each job that ran, its whole log at the top
// and, where the runner told them apart, a file for each step in the job's folder.
func Archive(jobs []prproj.JobLog, over bool, now time.Time) ([]File, error) {
	if !over {
		return nil, fmt.Errorf("%w: the workflow run isn't over", ErrNone)
	}
	var files []File
	var none error
	names := map[string]string{}
	place := 0
	for _, j := range jobs {
		if !j.Ran && !j.Deleted {
			continue // it was skipped, or stopped first
		}
		parts, err := Job(j, now)
		if err != nil {
			if none = err; !j.Deleted {
				return nil, err
			}
			continue
		}
		name := fileName(j.Name)
		if other, taken := names[name]; taken || name == "" || name == "." || name == ".." {
			return nil, fmt.Errorf("%w: the archive's folder for the job %q, as it comes to %q, which no folder can be called or is also that of %q (docs/actions.md, open question A37)", ErrUntold, j.Name, name, other)
		}
		names[name] = j.Name
		files = append(files, File{Name: strconv.Itoa(place) + "_" + name + ".txt", Parts: parts})
		place++
		for _, s := range j.Steps {
			if s.Log != nil {
				files = append(files, File{Name: name + "/" + strconv.Itoa(s.Number) + "_" + fileName(s.Name) + ".txt", Parts: []Part{{*s.Log, startOf(j, &s)}}})
			}
		}
	}
	switch {
	case len(files) > 0:
		return files, nil
	case none != nil:
		return nil, none
	case len(jobs) > 0 && expired(jobs[0], now):
		// What GitHub has of it is a log too, and goes with the rest.
		return nil, fmt.Errorf("%w: those of a workflow run none of whose jobs ran", ErrExpired)
	}
	return nil, fmt.Errorf("%w: the archive of a workflow run none of whose jobs ran, which has only GitHub's own %s (docs/actions.md#logs)", ErrUntold, Omitted)
}

// maxName is the most UTF-16 units of a job's name that are in a file's: gh cuts there
// too, to find the job again.
const maxName = 90

// fileName is a job's or a step's name in the archive: without / and :, cut to maxName, and
// without spaces around. gh looks for a job's files so, against GitHub's archives. What
// else GitHub takes out isn't known (docs/actions.md, open question A37), and a name that
// lost more would be one that gh doesn't find.
func fileName(name string) string {
	name = strings.NewReplacer("/", "", ":", "").Replace(name)
	if units := utf16.Encode([]rune(name)); len(units) > maxName {
		name = string(utf16.Decode(units[:maxName]))
	}
	return strings.TrimSpace(name)
}

// WriteArchive writes the files as a zip, whose bytes depend on nothing else.
func WriteArchive(w io.Writer, store *blob.Store, files []File) error {
	z := zip.NewWriter(w)
	for _, f := range files {
		to, err := z.CreateHeader(&zip.FileHeader{Name: f.Name, Method: zip.Deflate, Modified: f.Parts[0].At.UTC()})
		if err != nil {
			return fmt.Errorf("write %q to an archive: %w", f.Name, err)
		}
		if err := Write(to, store, f.Parts); err != nil {
			return err
		}
	}
	if err := z.Close(); err != nil {
		return fmt.Errorf("end an archive: %w", err)
	}
	return nil
}
