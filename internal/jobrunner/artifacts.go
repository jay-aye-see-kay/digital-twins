package jobrunner

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
)

// The runner's own upload and download of artifacts, in place of actions/upload-artifact
// and actions/download-artifact (docs/actions-runner.md#artifacts-between-jobs): GitHub's
// actions speak to a service of its own that no page describes, so they can't run against
// the twin, and a job that builds for another to release needs them. The inputs are the
// actions' own, and one that isn't done is refused by name.

// checkInputs refuses an input that a stand-in doesn't take.
func checkInputs(action string, with map[string]string, known ...string) error {
	for _, name := range slices.Sorted(maps.Keys(with)) {
		if !slices.Contains(known, name) {
			return fmt.Errorf("%w: the input `%s` of %s: the runner's own takes %s", ErrStep, name, action, strings.Join(known, ", "))
		}
	}
	return nil
}

// search finds the files of one line of `path`: a file, a folder with all in it, or a
// pattern, whose root is what is before its first wildcard.
func search(line string, hidden bool) (root string, files []string, err error) {
	parts := strings.Split(filepath.ToSlash(line), "/")
	wild := slices.IndexFunc(parts, func(p string) bool { return strings.ContainsAny(p, "*?[") })
	if wild < 0 {
		info, err := os.Stat(line)
		switch {
		case err != nil:
			return filepath.Dir(line), nil, nil //nolint:nilerr // nothing is there: the caller says what that means
		case !info.IsDir():
			return filepath.Dir(line), []string{line}, nil
		}
		wild = len(parts)
	}
	root = filepath.FromSlash(strings.Join(parts[:wild], "/"))
	if root == "" {
		root = string(filepath.Separator)
	}
	pattern := parts[wild:]
	err = filepath.WalkDir(root, func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			if file == root {
				return fs.SkipAll // nothing is there
			}
			return err
		}
		rel, _ := filepath.Rel(root, file)
		if rel == "." {
			return nil
		}
		if !hidden && strings.HasPrefix(d.Name(), ".") { // "any file beginning with . or files within folders beginning with ."
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() && (len(pattern) == 0 || matches(pattern, strings.Split(filepath.ToSlash(rel), "/"))) {
			files = append(files, file)
		}
		return nil
	})
	if err != nil {
		return "", nil, fmt.Errorf("%w: %w", ErrSetting, err)
	}
	return root, files, nil
}

// matches says that a path is what a pattern asks for, part by part: `**` is any number of
// folders, and the rest is as path.Match has it. A pattern that names a folder has all in it.
func matches(pattern, parts []string) bool {
	switch {
	case len(pattern) == 0:
		return true
	case pattern[0] == "**":
		for skip := 0; skip <= len(parts); skip++ {
			if matches(pattern[1:], parts[skip:]) {
				return true
			}
		}
		return false
	case len(parts) == 0:
		return false
	}
	ok, err := path.Match(pattern[0], parts[0])
	return err == nil && ok && matches(pattern[1:], parts[1:])
}

// commonRoot is "the least common ancestor of all the search paths", which is "the root
// directory of the artifact".
func commonRoot(roots []string) string {
	common := strings.Split(filepath.ToSlash(roots[0]), "/")
	for _, root := range roots[1:] {
		parts := strings.Split(filepath.ToSlash(root), "/")
		n := 0
		for n < len(common) && n < len(parts) && common[n] == parts[n] {
			n++
		}
		common = common[:n]
	}
	if out := filepath.FromSlash(strings.Join(common, "/")); out != "" {
		return out
	}
	return string(filepath.Separator)
}

// upload is the runner's stand-in for actions/upload-artifact: the files that `path` names,
// zipped under their common root, and given to the twin as the job's artifact.
func (j *running) upload(ctx context.Context, s *ranStep, with map[string]string, u used) error { //nolint:funlen // an input after the other
	const action = "actions/upload-artifact"
	if err := checkInputs(action, with, "name", "path", "if-no-files-found", "retention-days", "compression-level", "overwrite", "include-hidden-files", "archive"); err != nil {
		return err
	}
	switch {
	case with["overwrite"] == yes:
		return fmt.Errorf("%w: `overwrite: true` of %s", ErrStep, action)
	case with["archive"] == "false":
		return fmt.Errorf("%w: `archive: false` of %s: the twin's artifacts are archives", ErrStep, action)
	}
	name := with["name"]
	if name == "" {
		name = "artifact"
	}
	var roots, files []string
	for line := range strings.SplitSeq(with["path"], "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "":
			continue
		case strings.HasPrefix(line, "!"):
			return fmt.Errorf("%w: a path of %s that excludes, `%s`", ErrStep, action, line)
		case !filepath.IsAbs(line):
			line = filepath.Join(j.workspace, line)
		}
		root, some, err := search(filepath.Clean(line), with["include-hidden-files"] == yes)
		if err != nil {
			return err
		}
		roots, files = append(roots, root), append(files, some...)
	}
	if len(roots) == 0 {
		return fmt.Errorf("%w: %s without a `path`", ErrFile, action)
	}
	if len(files) == 0 {
		const none = "No files were found with the provided path: %s. No artifacts will be uploaded."
		switch with["if-no-files-found"] {
		case "error":
			return fmt.Errorf("%w: "+none, ErrFile, with["path"]) //nolint:staticcheck // ST1005: the action's own words end so
		case "ignore":
		default:
			fmt.Fprintf(&s.log, "##[warning]"+none+"\n", with["path"])
		}
		return nil
	}
	slices.Sort(files)
	archive, err := zipped(commonRoot(roots), slices.Compact(files))
	if err != nil {
		return err
	}
	query := url.Values{"job": {strconv.FormatInt(j.h.Job, 10)}, "name": {name}}
	if days := with["retention-days"]; days != "" && days != "0" {
		query.Set("retention_days", days)
	}
	var made struct {
		ID     int64  `json:"id"`
		Digest string `json:"digest"`
	}
	switch status, said, err := j.r.twin().ask(ctx, http.MethodPost, "/_twin/actions/artifacts?"+query.Encode(), archive, &made); {
	case err != nil:
		return err
	case status/100 != 2:
		return fmt.Errorf("%w: the artifact `%s` isn't taken: %s", ErrTwin, name, strings.TrimSpace(said))
	}
	fmt.Fprintf(&s.log, "With the provided path, there will be %d file(s) uploaded\nArtifact %s has been successfully uploaded! Final size is %d bytes. Artifact ID is %d\n",
		len(files), name, len(archive), made.ID)
	link := fmt.Sprintf("%s/%s/actions/runs/%d/artifacts/%d", serverURL, j.h.Repository, j.h.Run.ID, made.ID)
	*u.outputs = workflowplan.Map(
		workflowplan.Field{Name: "artifact-id", Value: workflowplan.Text(strconv.FormatInt(made.ID, 10))},
		workflowplan.Field{Name: "artifact-digest", Value: workflowplan.Text(strings.TrimPrefix(made.Digest, "sha256:"))},
		workflowplan.Field{Name: "artifact-url", Value: workflowplan.Text(link)},
	)
	return nil
}

// zipped is an archive of files, each by its place under a root. "File permissions are not
// maintained", and nor are their times, so the same files are the same archive.
func zipped(root string, files []string) ([]byte, error) {
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, file := range files {
		rel, err := filepath.Rel(root, file)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrSetting, err)
		}
		data, err := os.ReadFile(file) //nolint:gosec // G304: a file that the step named, under the job's own folders or not
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrSetting, err)
		}
		to, err := w.CreateHeader(&zip.FileHeader{Name: filepath.ToSlash(rel), Method: zip.Deflate})
		if err == nil {
			_, err = to.Write(data)
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrSetting, err)
		}
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSetting, err)
	}
	return out.Bytes(), nil
}

// leftArtifact is an artifact of the job's run, as the twin tells its runner.
type leftArtifact struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Digest  string `json:"digest"`
	Expired bool   `json:"expired"`
	URL     string `json:"archive_download_url"`
}

// download is the runner's stand-in for actions/download-artifact: an artifact of the run
// by its name into `path`, or all of them, each into a folder of its name unless
// `merge-multiple` says otherwise.
func (j *running) download(ctx context.Context, s *ranStep, with map[string]string, u used) error { //nolint:funlen // an input after the other
	const action = "actions/download-artifact"
	if err := checkInputs(action, with, "name", "path", "pattern", "merge-multiple", "repository", "run-id", "github-token", "digest-mismatch"); err != nil {
		return err
	}
	switch run := strconv.FormatInt(j.h.Run.ID, 10); {
	case with["repository"] != "" && !strings.EqualFold(with["repository"], j.h.Repository), with["run-id"] != "" && with["run-id"] != run:
		return fmt.Errorf("%w: %s of another repository or run: the runner's own downloads what its run's jobs left", ErrStep, action)
	case with["digest-mismatch"] != "" && with["digest-mismatch"] != "error":
		return fmt.Errorf("%w: `digest-mismatch: %s` of %s", ErrStep, with["digest-mismatch"], action)
	}
	var page struct {
		Artifacts []leftArtifact `json:"artifacts"`
	}
	t := j.r.twin()
	if err := t.must(ctx, http.MethodGet, "/_twin/actions/artifacts?job="+strconv.FormatInt(j.h.Job, 10), nil, &page); err != nil {
		return err
	}
	var wanted []leftArtifact
	for _, a := range page.Artifacts { // the newest first: of two of a name, it
		ok := !a.Expired && !slices.ContainsFunc(wanted, func(w leftArtifact) bool { return w.Name == a.Name })
		switch {
		case with["name"] != "":
			ok = ok && a.Name == with["name"]
		case with["pattern"] != "":
			match, err := path.Match(with["pattern"], a.Name)
			ok = ok && err == nil && match
		}
		if ok {
			wanted = append(wanted, a)
		}
	}
	if with["name"] != "" && len(wanted) == 0 {
		return fmt.Errorf("%w: the run has no artifact `%s`", ErrFile, with["name"])
	}
	to := with["path"]
	switch {
	case to == "":
		to = j.workspace
	case strings.HasPrefix(to, "~/"):
		return fmt.Errorf("%w: `path: %s` of %s, in a home folder", ErrStep, to, action)
	case !filepath.IsAbs(to):
		to = filepath.Join(j.workspace, to)
	}
	slices.Reverse(wanted) // in the order they were left
	for _, a := range wanted {
		dir := to
		if with["name"] == "" && with["merge-multiple"] != yes {
			dir = filepath.Join(to, a.Name)
		}
		n, err := j.unpack(ctx, a, dir)
		if err != nil {
			return err
		}
		fmt.Fprintf(&s.log, "Downloading artifact %s (ID %d) to %s: %d file(s)\n", a.Name, a.ID, dir, n)
	}
	fmt.Fprintf(&s.log, "Total of %d artifact(s) downloaded\n", len(wanted))
	*u.outputs = workflowplan.Map(workflowplan.Field{Name: "download-path", Value: workflowplan.Text(to)})
	return nil
}

// unpack fetches an artifact's archive by its link, checks it against its digest, and
// unpacks it into a folder. It says how many files it had.
func (j *running) unpack(ctx context.Context, a leftArtifact, dir string) (int, error) {
	t := j.r.twin()
	if a.URL == "" {
		return 0, fmt.Errorf("%w: the artifact `%s` has no link: the twin has no blob store (-blob-dir)", ErrTwin, a.Name)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrTwin, err)
	}
	res, err := t.http.Do(req)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrTwin, err)
	}
	defer res.Body.Close() //nolint:errcheck // read to its end
	data, err := io.ReadAll(res.Body)
	switch {
	case err != nil:
		return 0, fmt.Errorf("%w: the archive of the artifact `%s`: %w", ErrTwin, a.Name, err)
	case res.StatusCode != http.StatusOK:
		return 0, fmt.Errorf("%w: the archive of the artifact `%s`: %d", ErrTwin, a.Name, res.StatusCode)
	}
	if sum := sha256.Sum256(data); "sha256:"+hex.EncodeToString(sum[:]) != a.Digest {
		return 0, fmt.Errorf("%w: the archive of the artifact `%s` isn't what its digest says", ErrTwin, a.Name)
	}
	files, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return 0, fmt.Errorf("%w: the archive of the artifact `%s`: %w", ErrTwin, a.Name, err)
	}
	n := 0
	for _, f := range files.File {
		to := filepath.Join(dir, filepath.FromSlash(f.Name))
		if rel, err := filepath.Rel(dir, to); err != nil || strings.HasPrefix(rel, "..") {
			return 0, fmt.Errorf("%w: a file %q of the artifact `%s` that isn't in it", ErrTwin, f.Name, a.Name)
		}
		if f.FileInfo().IsDir() {
			continue
		}
		from, err := f.Open()
		if err == nil {
			if err = os.MkdirAll(filepath.Dir(to), 0o750); err == nil {
				err = writeFile(to, from, false)
			}
			_ = from.Close()
		}
		if err != nil {
			return 0, fmt.Errorf("%w: %w", ErrSetting, err)
		}
		n++
	}
	return n, nil
}
