package prdb

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Card 358: a release's assets (docs/domain-releases.md#assets). A row is one
// asset; its bytes are the blob store's, by its digest.

func releaseAssetFeature() feature {
	quiet := none(statedb.Believed, "domain-releases.md: an asset is its release's, and no pull request's")
	return feature{
		tables: []string{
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
		writes: []change{
			{statedb.Checked(checkReleaseAssetUploaded, applyReleaseAssetUploaded), quiet},
			{statedb.Checked(checkReleaseAssetEdited, applyReleaseAssetEdited), quiet},
			{statedb.Checked(checkReleaseAssetDeleted, applyReleaseAssetDeleted), quiet},
			{statedb.Checked(checkReleaseAssetDownloaded, applyReleaseAssetDownloaded), quiet},
		},
	}
}

func applyReleaseAssetUploaded(tx statedb.Tx, w write.Write, p prdomain.ReleaseAssetUploaded) {
	repoID := repoIDOf(tx, p.Repo)
	uploader := actorIDOf(tx, w.Actor)
	tx.Exec(`INSERT INTO release_assets (id, repo_id, release_id, name, label, content_type, digest, size, uploader_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, nullif(?, ''), ?, ?, ?, ?, ?10, ?10)`,
		w.Seq, repoID, p.Release, p.Name, p.Label, p.ContentType, p.File.Digest.String(), p.File.Size, uploader, ts(w))
}

func applyReleaseAssetEdited(tx statedb.Tx, w write.Write, p prdomain.ReleaseAssetEdited) {
	tx.Exec(`UPDATE release_assets SET name = coalesce(?1, name),
		label = CASE WHEN ?2 IS NULL THEN label ELSE nullif(?2, '') END, updated_at = ?3 WHERE id = ?4`, p.Name, p.Label, ts(w), p.Asset)
}

func applyReleaseAssetDeleted(tx statedb.Tx, _ write.Write, p prdomain.ReleaseAssetDeleted) {
	tx.Exec(`DELETE FROM release_assets WHERE id = ?`, p.Asset)
}

func applyReleaseAssetDownloaded(tx statedb.Tx, _ write.Write, p prdomain.ReleaseAssetDownloaded) {
	tx.Exec(`UPDATE release_assets SET download_count = download_count + 1 WHERE id = ?`, p.Asset)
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
	Uploader      orgdb.Account
	// UpdatedAt is when it was last renamed or labelled, its upload at first.
	CreatedAt, UpdatedAt time.Time
}

// NodeID is the asset's node ID (ids.ReleaseAsset).
func (a ReleaseAsset) NodeID() string { return ids.NodeInRepo(ids.ReleaseAsset, a.RepoID, a.ID) }

const releaseAssetColumns = `a.id, a.repo_id, a.release_id, a.name, a.label, a.content_type, a.digest, a.size, a.download_count, a.uploader_id, a.created_at, a.updated_at`

type releaseAssetRow struct {
	a        ReleaseAsset
	uploader int64
}

func scanReleaseAssetRow(scan func(dest ...any) error) (releaseAssetRow, error) {
	var x releaseAssetRow
	a := &x.a
	err := scan(&a.ID, &a.RepoID, &a.ReleaseID, &a.Name, &a.Label, &a.ContentType, &a.Digest, &a.Size, &a.DownloadCount, &x.uploader, statedb.ScanTime(&a.CreatedAt), statedb.ScanTime(&a.UpdatedAt))
	return x, err
}

func (e *env) releaseAsset(ctx context.Context, x releaseAssetRow) ReleaseAsset {
	a := x.a
	a.Uploader = e.account(ctx, x.uploader)
	return a
}

// ReleaseAssets lists the assets of a release that the viewer can see, a
// draft's only to a viewer who can push, in the order they were uploaded
// (believed: by ID): all of them, or the one of a name.
func (r *Reader) ReleaseAssets(ctx context.Context, v Viewer, repoID, release int64, name *string, page statedb.PageArgs) (statedb.Paged[ReleaseAsset], error) {
	none := statedb.Paged[ReleaseAsset]{}
	if _, err := r.Release(ctx, v, repoID, release); err != nil {
		return none, err
	}
	e := r.env(ctx, v)
	spec := statedb.Spec[releaseAssetRow]{
		Select: releaseAssetColumns, From: `FROM release_assets a`, Where: []string{`a.release_id = ?`}, Args: []any{release},
		ID: `a.id`, Page: page, Scan: scanReleaseAssetRow,
	}
	if name != nil {
		spec.Where, spec.Args = append(spec.Where, `a.name = ?`), append(spec.Args, *name)
	}
	rows, err := statedb.Paginate(e.db, spec)
	if err != nil {
		return none, fmt.Errorf("list release assets: %w", err)
	}
	out := statedb.Paged[ReleaseAsset]{Items: make([]ReleaseAsset, len(rows.Items)), Cursors: rows.Cursors, Total: rows.Total, PageInfo: rows.PageInfo}
	for i, x := range rows.Items {
		out.Items[i] = e.releaseAsset(ctx, x)
	}
	return out, nil
}

// ReleaseAsset is the repository's asset with the ID, of a release the viewer
// can see, or ErrNotFound.
func (r *Reader) ReleaseAsset(ctx context.Context, v Viewer, repoID, id int64) (ReleaseAsset, error) {
	e := r.env(ctx, v)
	rows := statedb.All(e.db, func(rows *sql.Rows) (releaseAssetRow, error) { return scanReleaseAssetRow(rows.Scan) },
		`SELECT `+releaseAssetColumns+` FROM release_assets a WHERE a.repo_id = ? AND a.id = ?`, repoID, id)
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
	return e.releaseAsset(ctx, rows[0]), nil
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
	e := r.env(ctx, v)
	rows := statedb.All(e.db, func(rows *sql.Rows) (releaseAssetRow, error) { return scanReleaseAssetRow(rows.Scan) },
		`SELECT `+releaseAssetColumns+` FROM release_assets a WHERE a.release_id = ? AND a.name = ?`, rel.ID, name)
	if len(rows) == 0 {
		return ReleaseAsset{}, fmt.Errorf("%w: asset %q of release %d", ErrNotFound, name, rel.ID)
	}
	return e.releaseAsset(ctx, rows[0]), nil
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
	var f ReleaseAssetFile
	if !r.p.Read(ctx).Get(`SELECT o.login || '/' || rp.name, a.name, a.digest FROM release_assets a JOIN repos rp ON rp.id = a.repo_id
		JOIN actors o ON o.id = rp.owner_id WHERE a.id = ?`, []any{id}, &f.Repo, &f.Name, &f.Digest) {
		return ReleaseAssetFile{}, fmt.Errorf("%w: release asset %d", ErrNotFound, id)
	}
	return f, nil
}
