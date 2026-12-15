package rest

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// Local download URLs are separate from API routes, but are authorized as the
// corresponding contents or archive operation, including installation gates.
type downloadKey struct{}
type download struct{ kind, owner, repo, ref, path string }

const downloadZip = "zip"

func localDownloadURL(origin, kind, repo, ref, path string) string {
	q := url.Values{"kind": {kind}, string(scopeRepo): {repo}, "ref": {ref}}
	if path != "" {
		q.Set("path", path)
	}
	return origin + "/_downloads?" + q.Encode()
}

func downloadRequest(r *http.Request) (*http.Request, bool) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return r, false
	}
	q := r.URL.Query()
	owner, repo, ok := strings.Cut(q.Get(string(scopeRepo)), "/")
	d := download{kind: q.Get("kind"), owner: owner, repo: repo, ref: q.Get("ref"), path: q.Get("path")}
	if !ok || owner == "" || repo == "" || strings.Contains(repo, "/") || d.ref == "" {
		return r, false
	}
	var path string
	switch d.kind {
	case mediaRaw:
		if d.path == "" {
			return r, false
		}
		path = "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/contents/" + escapedPath(d.path)
	case "tar.gz", downloadZip:
		format := "tarball"
		if d.kind == downloadZip {
			format = "zipball"
		}
		path = "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/" + format + "/" + url.PathEscape(d.ref)
	default:
		return r, false
	}
	r = r.Clone(context.WithValue(r.Context(), downloadKey{}, d))
	u := *r.URL
	u.Path, u.RawPath = unescapedPath(path), path
	u.RawQuery = url.Values{"ref": {d.ref}}.Encode()
	r.URL = &u
	if d.kind == mediaRaw {
		r.Header.Set("Accept", "application/vnd.github.raw+json")
	}
	return r, true
}

func (h *Handler) serveDownload(ctx context.Context, w http.ResponseWriter, r *http.Request, x *exchange) bool {
	d, ok := r.Context().Value(downloadKey{}).(download)
	if !ok || d.kind == mediaRaw {
		return false
	}
	s := &service{reader: h.reader, pulls: h.pulls, clock: h.clock}
	if err := s.downloadArchive(ctx, w, x, d); err != nil {
		h.apiError(ctx, w, r, err)
	}
	return true
}

func (s *service) downloadArchive(ctx context.Context, w http.ResponseWriter, x *exchange, d download) error {
	v := auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, d.owner, d.repo)
	if err != nil {
		return err
	}
	g, err := s.gitObjects(ctx, x, v, r.FullName())
	if err != nil {
		return err
	}
	c, ok := g.Commit(d.ref)
	if !ok {
		return x.notFound()
	}
	paths := make([]string, 0, len(c.Files))
	for p := range c.Files {
		if c.ModeOf(p) == gitmodel.ModeGitlink {
			return x.notImplemented("archives containing submodules")
		}
		paths = append(paths, p)
	}
	slices.Sort(paths)
	var b bytes.Buffer
	prefix := r.Owner.Login + "-" + r.Name + "-" + c.SHA[:7] + "/"
	if d.kind == downloadZip {
		err = archiveZip(&b, c, paths, prefix)
		w.Header().Set("Content-Type", "application/zip")
	} else {
		err = archiveTar(&b, c, paths, prefix)
		w.Header().Set("Content-Type", "application/gzip")
	}
	if err != nil {
		return err
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+r.Name+"-"+c.SHA[:7]+"."+d.kind+`"`)
	if _, err = w.Write(b.Bytes()); err != nil {
		return fmt.Errorf("write archive: %w", err)
	}
	return nil
}

func archiveMode(c *gitmodel.Commit, path string) os.FileMode {
	switch c.ModeOf(path) { //nolint:exhaustive // only executable files and symlinks differ from regular files
	case gitmodel.ModeExec:
		return 0o755
	case gitmodel.ModeSymlink:
		return os.ModeSymlink | 0o777
	default:
		return 0o644
	}
}

func archiveZip(b *bytes.Buffer, c *gitmodel.Commit, paths []string, prefix string) error {
	z := zip.NewWriter(b)
	for _, p := range paths {
		h := &zip.FileHeader{Name: prefix + p, Method: zip.Deflate}
		h.SetMode(archiveMode(c, p))
		h.Modified = c.Committer.When.UTC()
		w, err := z.CreateHeader(h)
		if err != nil {
			return fmt.Errorf("zip header: %w", err)
		}
		if _, err = w.Write([]byte(c.Files[p])); err != nil {
			return fmt.Errorf("zip file: %w", err)
		}
	}
	if err := z.Close(); err != nil {
		return fmt.Errorf("zip close: %w", err)
	}
	return nil
}

func archiveTar(b *bytes.Buffer, c *gitmodel.Commit, paths []string, prefix string) error {
	gz := gzip.NewWriter(b)
	t := tar.NewWriter(gz)
	for _, p := range paths {
		mode := archiveMode(c, p)
		h := &tar.Header{Name: prefix + p, Mode: int64(mode.Perm()), Size: int64(len(c.Files[p])), ModTime: c.Committer.When.UTC(), Typeflag: tar.TypeReg}
		if mode&os.ModeSymlink != 0 {
			h.Typeflag, h.Linkname, h.Size = tar.TypeSymlink, c.Files[p], 0
		}
		if err := t.WriteHeader(h); err != nil {
			return fmt.Errorf("tar header: %w", err)
		}
		if h.Typeflag == tar.TypeReg {
			if _, err := t.Write([]byte(c.Files[p])); err != nil {
				return fmt.Errorf("tar file: %w", err)
			}
		}
	}
	if err := t.Close(); err != nil {
		return fmt.Errorf("tar close: %w", err)
	}
	if err := gz.Close(); err != nil {
		return fmt.Errorf("gzip close: %w", err)
	}
	return nil
}
