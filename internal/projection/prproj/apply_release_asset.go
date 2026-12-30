package prproj

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Card 358: a release's assets (docs/domain-releases.md#assets). A row is one
// asset; its bytes are the blob store's, by its digest.

func releaseAssetFeature() feature {
	quiet := none(projection.Believed, "domain-releases.md: an asset is its release's, and no pull request's")
	return feature{
		Name: "release assets",
		Tables: []string{
			`CREATE TABLE release_assets (
		-- id is the sequence of the release_asset_uploaded
		id INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		release_id INTEGER NOT NULL REFERENCES releases (id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		label TEXT,
		content_type TEXT NOT NULL,
		digest TEXT NOT NULL,
		size INTEGER NOT NULL,
		uploader_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		download_count INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	) STRICT`,
			`CREATE INDEX release_assets_by_release ON release_assets (release_id, id)`,
		},
		Writes: map[eventlog.Type]projection.Write{
			prdomain.TypeReleaseAssetUploaded:   projection.Checked(checkReleaseAssetUploaded, applyReleaseAssetUploaded),
			prdomain.TypeReleaseAssetEdited:     projection.Checked(checkReleaseAssetEdited, applyReleaseAssetEdited),
			prdomain.TypeReleaseAssetDeleted:    projection.Checked(checkReleaseAssetDeleted, applyReleaseAssetDeleted),
			prdomain.TypeReleaseAssetDownloaded: projection.Checked(checkReleaseAssetDownloaded, applyReleaseAssetDownloaded),
		},
		Bumps: map[eventlog.Type]rule{
			prdomain.TypeReleaseAssetUploaded:   quiet,
			prdomain.TypeReleaseAssetEdited:     quiet,
			prdomain.TypeReleaseAssetDeleted:    quiet,
			prdomain.TypeReleaseAssetDownloaded: quiet,
		},
	}
}

func applyReleaseAssetUploaded(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.ReleaseAssetUploaded) error {
	repoID, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	uploader, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO release_assets (id, repo_id, release_id, name, label, content_type, digest, size, uploader_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, nullif(?, ''), ?, ?, ?, ?, ?10, ?10)`,
		ev.Seq, repoID, p.Release, p.Name, p.Label, p.ContentType, p.File.Digest.String(), p.File.Size, uploader, ts(ev))
}

func applyReleaseAssetEdited(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.ReleaseAssetEdited) error {
	return execOne(ctx, tx, `UPDATE release_assets SET name = coalesce(?1, name),
		label = CASE WHEN ?2 IS NULL THEN label ELSE nullif(?2, '') END, updated_at = ?3 WHERE id = ?4`, p.Name, p.Label, ts(ev), p.Asset)
}

func applyReleaseAssetDeleted(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.ReleaseAssetDeleted) error {
	return execOne(ctx, tx, `DELETE FROM release_assets WHERE id = ?`, p.Asset)
}

func applyReleaseAssetDownloaded(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.ReleaseAssetDownloaded) error {
	return execOne(ctx, tx, `UPDATE release_assets SET download_count = download_count + 1 WHERE id = ?`, p.Asset)
}

// ReleaseAsset is one asset of a release.
type ReleaseAsset struct {
	ID        int64
	RepoID    int64
	ReleaseID int64
	Name      string
	// Label is nil for none.
	Label       *string
	ContentType string
	// Digest and Size are its bytes'.
	Digest        digest.Digest
	Size          int64
	DownloadCount int
	Uploader      orgproj.Account
	// UpdatedAt is when it was last renamed or labelled, its upload at first.
	CreatedAt, UpdatedAt time.Time
}

// NodeID is the asset's node ID (ids.ReleaseAsset).
func (a ReleaseAsset) NodeID() string { return ids.NodeInRepo(ids.ReleaseAsset, a.RepoID, a.ID) }

const releaseAssetColumns = `a.id, a.repo_id, a.release_id, a.name, a.label, a.content_type, a.digest, a.size, a.download_count, a.uploader_id, a.created_at, a.updated_at`

type releaseAssetRow struct {
	a                ReleaseAsset
	label            sql.NullString
	digest           string
	uploader         int64
	created, updated string
}

func scanReleaseAssetRow(scan func(dest ...any) error) (releaseAssetRow, error) {
	var x releaseAssetRow
	a := &x.a
	err := scan(&a.ID, &a.RepoID, &a.ReleaseID, &a.Name, &x.label, &a.ContentType, &x.digest, &a.Size, &a.DownloadCount, &x.uploader, &x.created, &x.updated)
	return x, scanErr(err)
}

func (e *env) releaseAsset(ctx context.Context, x releaseAssetRow) (ReleaseAsset, error) {
	a := x.a
	a.Label, a.Digest = optional(x.label), digest.Digest(x.digest)
	var err error
	if a.CreatedAt, err = parseTime(x.created, "release asset created_at", a.ID); err != nil {
		return ReleaseAsset{}, err
	}
	if a.UpdatedAt, err = parseTime(x.updated, "release asset updated_at", a.ID); err != nil {
		return ReleaseAsset{}, err
	}
	if a.Uploader, err = e.account(ctx, x.uploader); err != nil {
		return ReleaseAsset{}, err
	}
	return a, nil
}

// ReleaseAssets lists the assets of a release that the viewer can see, a
// draft's only to a viewer who can push, in the order they were uploaded
// (believed: by ID): all of them, or the one of a name.
func (r *Reader) ReleaseAssets(ctx context.Context, v Viewer, repoID, release int64, name *string, page projection.PageArgs) (projection.Paged[ReleaseAsset], error) {
	none := projection.Paged[ReleaseAsset]{}
	if _, err := r.Release(ctx, v, repoID, release); err != nil {
		return none, err
	}
	e, err := r.env(ctx, v)
	if err != nil {
		return none, err
	}
	spec := projection.Spec[releaseAssetRow]{
		Select: releaseAssetColumns, From: `FROM release_assets a`, Where: []string{`a.release_id = ?`}, Args: []any{release},
		ID: `a.id`, Page: page, Scan: scanReleaseAssetRow,
	}
	if name != nil {
		spec.Where, spec.Args = append(spec.Where, `a.name = ?`), append(spec.Args, *name)
	}
	rows, err := projection.Paginate(ctx, e.db, spec)
	if err != nil {
		return none, fmt.Errorf("list release assets: %w", err)
	}
	out := projection.Paged[ReleaseAsset]{Items: make([]ReleaseAsset, len(rows.Items)), Cursors: rows.Cursors, Total: rows.Total, PageInfo: rows.PageInfo}
	for i, x := range rows.Items {
		if out.Items[i], err = e.releaseAsset(ctx, x); err != nil {
			return none, err
		}
	}
	return out, nil
}

// ReleaseAsset is the repository's asset with the ID, of a release the viewer
// can see, or ErrNotFound.
func (r *Reader) ReleaseAsset(ctx context.Context, v Viewer, repoID, id int64) (ReleaseAsset, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return ReleaseAsset{}, err
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (releaseAssetRow, error) { return scanReleaseAssetRow(rows.Scan) },
		`SELECT `+releaseAssetColumns+` FROM release_assets a WHERE a.repo_id = ? AND a.id = ?`, repoID, id)
	if err != nil {
		return ReleaseAsset{}, err
	}
	if len(rows) == 0 {
		// Asked of the repository first, so that one the viewer can't see says no more.
		if _, err := e.repo(ctx, repoID); err != nil {
			return ReleaseAsset{}, err
		}
		return ReleaseAsset{}, fmt.Errorf("%w: release asset %d", ErrNotFound, id)
	}
	if _, err := r.Release(ctx, v, repoID, rows[0].a.ReleaseID); err != nil {
		return ReleaseAsset{}, err
	}
	return e.releaseAsset(ctx, rows[0])
}

// ReleaseAssetNamed is the asset of a name of a repository's published
// release, by the release's tag, or of its latest release for "": what a
// download's address on github.com names.
func (r *Reader) ReleaseAssetNamed(ctx context.Context, v Viewer, repoID int64, tag, name string) (ReleaseAsset, error) {
	rel, err := r.LatestRelease(ctx, v, repoID)
	if tag != "" {
		rel, err = r.ReleaseByTag(ctx, v, repoID, tag)
	}
	if err != nil {
		return ReleaseAsset{}, err
	}
	e, err := r.env(ctx, v)
	if err != nil {
		return ReleaseAsset{}, err
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (releaseAssetRow, error) { return scanReleaseAssetRow(rows.Scan) },
		`SELECT `+releaseAssetColumns+` FROM release_assets a WHERE a.release_id = ? AND a.name = ?`, rel.ID, name)
	if err != nil {
		return ReleaseAsset{}, err
	}
	if len(rows) == 0 {
		return ReleaseAsset{}, fmt.Errorf("%w: asset %q of release %d", ErrNotFound, name, rel.ID)
	}
	return e.releaseAsset(ctx, rows[0])
}

// ReleaseAssetFile is what a link to an asset leads to: its digest, its name
// and its repository, or ErrNotFound. It asks nobody who is reading: whoever
// has the link was let have the asset, and an operation asks ReleaseAsset
// first.
type ReleaseAssetFile struct {
	Repo   string
	Name   string
	Digest digest.Digest
}

// ReleaseAssetFile is the file of an asset by its ID.
func (r *Reader) ReleaseAssetFile(ctx context.Context, id int64) (ReleaseAssetFile, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return ReleaseAssetFile{}, fmt.Errorf("read release assets: %w", err)
	}
	var f ReleaseAssetFile
	var d string
	err = db.QueryRowContext(ctx, `SELECT o.login || '/' || rp.name, a.name, a.digest FROM release_assets a JOIN repos rp ON rp.id = a.repo_id
		JOIN actors o ON o.id = rp.owner_id WHERE a.id = ?`, id).Scan(&f.Repo, &f.Name, &d)
	if errors.Is(err, sql.ErrNoRows) {
		return ReleaseAssetFile{}, fmt.Errorf("%w: release asset %d", ErrNotFound, id)
	}
	if err != nil {
		return ReleaseAssetFile{}, fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	f.Digest = digest.Digest(d)
	return f, nil
}
