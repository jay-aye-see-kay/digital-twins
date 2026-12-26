package pkgproj

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/opencontainers/go-digest"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// ErrNotFound means there is no such thing, or the viewer can't read its
// package: the two are the same answer. It is orgproj's.
var ErrNotFound = orgproj.ErrNotFound

// Visibility is a package's.
type Visibility = pkgdomain.Visibility

// Visibilities.
const (
	Public   = pkgdomain.Public
	Private  = pkgdomain.Private
	Internal = pkgdomain.Internal
)

// Package is a package as a viewer sees it.
type Package struct {
	ID         int64
	Kind       pkgdomain.Kind
	Owner      orgproj.Actor
	Name       string // without the owner
	Visibility Visibility
	// RepoID is the linked repository, nil for none. The viewer may not be able
	// to read it: orgproj.Reader.RepoByID says.
	RepoID *int64
	// Inherits is whether the package's access is that repository's.
	Inherits bool
	// Versions is how many it has, tagged or not.
	Versions int
	// Publisher published it first.
	Publisher            orgproj.Actor
	CreatedAt, UpdatedAt time.Time
}

// FullName is the package's identity, as the Reader's other methods take it.
func (p Package) FullName() pkgdomain.Name {
	return pkgdomain.Name{Kind: p.Kind, Owner: p.Owner.Login, Name: p.Name}
}

// Version is one version of a package.
type Version struct {
	ID        int64
	PackageID int64
	// Name is a container's digest, or npm's version.
	Name string
	// Description and License are what it was published with, nil for none.
	Description, License *string
	// Tags point at it now, or did when it was deleted, in byte order.
	Tags []string
	// DeletedAt is nil unless it is deleted, and Restorable whether it can still
	// be restored then.
	DeletedAt  *time.Time
	Restorable bool
	// Publisher published it first.
	Publisher            orgproj.Actor
	CreatedAt, UpdatedAt time.Time
	// Container is a container version's manifest, and NPM an npm version's
	// tarball: one of them.
	Container *Manifest
	NPM       *Tarball
}

// Manifest is a container version's: its bytes are in the blob store
// (twin.Twin.Blobs), under Digest.
type Manifest struct {
	Digest    digest.Digest
	MediaType string
	Size      int64
}

// Tarball is an npm version's: its bytes are in the blob store, under Digest.
type Tarball struct {
	Digest digest.Digest
	Size   int64
	// Shasum and Integrity are npm's own names for the bytes.
	Shasum, Integrity string
}

// nullTarball scans a tarball that may not be there.
type nullTarball struct {
	digest, shasum, integrity *string
	size                      *int64
}

func (t *nullTarball) dest() []any { return []any{&t.digest, &t.size, &t.shasum, &t.integrity} }

func (t *nullTarball) tarball() *Tarball {
	if t.digest == nil || t.size == nil || t.shasum == nil || t.integrity == nil {
		return nil
	}
	return &Tarball{Digest: digest.Digest(*t.digest), Size: *t.size, Shasum: *t.shasum, Integrity: *t.integrity}
}

// Tag is a tag, and the name of the version it points at.
type Tag struct{ Name, Version string }

// Blob is one an image names. Its bytes are in the blob store.
type Blob struct {
	Digest digest.Digest
	// MediaType is what the manifest says, of the newest version that names it.
	MediaType string
	Size      int64
}

// Reader reads the packages. Every method takes the viewer and answers for a
// package they can't read as for one that doesn't exist, ErrNotFound: see
// readable. A read made as the caller, with their credential in the context,
// needs its scope or permission too (ErrScope, ErrIntegration), and what an
// installation may read that nothing documents is pkgdomain.ErrDeclined. A
// request asks Authorise first, which has the other actions.
type Reader struct{ p *projection.Projection }

// NewReader returns a reader of p, which must be bound to its log.
func NewReader(p *projection.Projection) *Reader { return &Reader{p: p} }

// packagesFrom is the packages p with their owners o and the viewer, one bind
// argument: orgproj.AccessKey. readable keeps those that aren't deleted and the viewer can read: a public
// one, one they have a role on, or for an installation's token one that inherits
// from a repository the token reaches (access.go).
const (
	packagesFrom = `FROM packages p JOIN actors o ON o.id = p.owner_id JOIN (SELECT ? AS key) viewer`
	readable     = `(p.deleted_at IS NULL AND (p.visibility = 'public' OR ` + userRole + ` IS NOT NULL OR (` + covered + ` AND (p.inherits OR ` + byJob + `))))`
	isNamed      = `o.login_key = ? AND p.type = ? AND p.name = ?` // deleted or not
	isPackage    = isNamed + ` AND p.deleted_at IS NULL`

	isLive = `pv.deleted_at IS NULL`
	// isRestorable is a deleted version that may still be restored: none is seen
	// after that.
	isRestorable = `pv.restorable_until >= ` + projection.ReadNow
)

// PackageQuery is one page of a listing of packages, each filter "" for all.
type PackageQuery struct {
	Kind       pkgdomain.Kind
	Visibility Visibility
	Page       projection.PageArgs
}

// Package is the package with the name.
func (r *Reader) Package(ctx context.Context, v orgproj.Viewer, n pkgdomain.Name) (Package, error) {
	page, err := r.packages(ctx, v, projection.PageArgs{Size: 1}, []string{isPackage}, packageArgs(n))
	if err != nil {
		return Package{}, err
	}
	if len(page.Items) == 0 {
		s, err := r.standing(ctx, v, n, isPackage)
		switch {
		case err != nil:
			return Package{}, err
		case s.undecided:
			return Package{}, unlinkedApp(n)
		}
		return Package{}, notFound(n)
	}
	return page.Items[0], nil
}

// Packages lists an account's packages that the viewer can read, in the order
// they were first published (believed: GitHub doesn't document one). An account
// that doesn't exist has none. An installation's token gets no list, as only REST
// has one and it takes none (ErrIntegration), but for a job's.
func (r *Reader) Packages(ctx context.Context, v orgproj.Viewer, owner string, q PackageQuery) (projection.Paged[Package], error) {
	if g := orgproj.CredentialFrom(ctx).Installation; isBot(v) && (g == nil || g.Job == 0) {
		return projection.Paged[Package]{}, ErrIntegration
	}
	conds, args := []string{`o.login_key = ?`}, []any{orgdomain.Fold(owner)}
	if q.Kind != "" {
		conds, args = append(conds, `p.type = ?`), append(args, string(q.Kind))
	}
	if q.Visibility != "" {
		conds, args = append(conds, `p.visibility = ?`), append(args, string(q.Visibility))
	}
	return r.packages(ctx, v, q.Page, conds, args)
}

func (r *Reader) packages(ctx context.Context, v orgproj.Viewer, page projection.PageArgs, conds []string, args []any) (projection.Paged[Package], error) {
	if err := mayRead(ctx, v); err != nil {
		return projection.Paged[Package]{}, err
	}
	return paginate(ctx, r, projection.Spec[Package]{
		Select: `p.id, p.type, p.name, p.visibility, p.repo_id, p.repo_id IS NOT NULL AND p.inherits, p.created_at, p.updated_at,
			(SELECT COUNT(*) FROM package_versions n WHERE n.package_id = p.id AND n.deleted_at IS NULL), ` + actorColumns("o") + `, ` + actorColumns("w"),
		From:  packagesFrom + ` JOIN actors w ON w.id = p.publisher_id`,
		Where: append([]string{readable}, conds...),
		Args:  append([]any{orgproj.AccessKey(ctx, v)}, args...),
		ID:    `p.id`, Page: page,
		Scan: func(scan func(...any) error) (Package, error) {
			var (
				p                Package
				created, updated string
				owner, publisher actor
			)
			if err := scan(slices.Concat([]any{&p.ID, &p.Kind, &p.Name, &p.Visibility, &p.RepoID, &p.Inherits, &created, &updated, &p.Versions}, owner.dest(), publisher.dest())...); err != nil {
				return p, err
			}
			p.Owner, p.Publisher = owner.actor(), publisher.actor()
			return p, parseTimes(created, updated, &p.CreatedAt, &p.UpdatedAt)
		},
	})
}

// Versions lists a package's versions, the newest first (believed).
func (r *Reader) Versions(ctx context.Context, v orgproj.Viewer, n pkgdomain.Name, page projection.PageArgs) (projection.Paged[Version], error) {
	if _, err := r.Package(ctx, v, n); err != nil {
		return projection.Paged[Version]{}, err
	}
	return r.versions(ctx, v, n, page, isLive, nil)
}

// DeletedVersions lists a package's versions that were deleted and can still be
// restored, the newest first (believed), each with the tags it had. Any reader of
// the package gets them here: who may see them is the caller's to ask (Role).
func (r *Reader) DeletedVersions(ctx context.Context, v orgproj.Viewer, n pkgdomain.Name, page projection.PageArgs) (projection.Paged[Version], error) {
	if _, err := r.Package(ctx, v, n); err != nil {
		return projection.Paged[Version]{}, err
	}
	return r.versions(ctx, v, n, page, isRestorable, nil)
}

// VersionByID is the package's version with the ID.
func (r *Reader) VersionByID(ctx context.Context, v orgproj.Viewer, n pkgdomain.Name, id int64) (Version, error) {
	return r.version(ctx, v, n, fmt.Sprintf("version %d", id), isLive+` AND pv.id = ?`, id)
}

// DeletedVersionByID is the package's deleted version with the ID, one too old
// to restore too.
func (r *Reader) DeletedVersionByID(ctx context.Context, v orgproj.Viewer, n pkgdomain.Name, id int64) (Version, error) {
	return r.version(ctx, v, n, fmt.Sprintf("deleted version %d", id), `pv.deleted_at IS NOT NULL AND pv.id = ?`, id)
}

// VersionByName is the package's version with the name: a container's digest, or npm's
// version.
func (r *Reader) VersionByName(ctx context.Context, v orgproj.Viewer, n pkgdomain.Name, name string) (Version, error) {
	return r.version(ctx, v, n, "version "+name, isLive+` AND pv.name = ?`, name)
}

// VersionByTag is the version the package's tag points at.
func (r *Reader) VersionByTag(ctx context.Context, v orgproj.Viewer, n pkgdomain.Name, tag string) (Version, error) {
	return r.version(ctx, v, n, "tag "+tag, isLive+` AND pv.id = (SELECT t.version_id FROM package_tags t WHERE t.package_id = p.id AND t.name = ?)`, tag)
}

func (r *Reader) version(ctx context.Context, v orgproj.Viewer, n pkgdomain.Name, what, cond string, arg any) (Version, error) {
	if _, err := r.Package(ctx, v, n); err != nil {
		return Version{}, err
	}
	page, err := r.versions(ctx, v, n, projection.PageArgs{Size: 1}, cond, []any{arg})
	if err != nil {
		return Version{}, err
	}
	if len(page.Items) == 0 {
		return Version{}, fmt.Errorf("%w: %s of %s package %s", ErrNotFound, what, n.Kind, n)
	}
	return page.Items[0], nil
}

func (r *Reader) versions(ctx context.Context, v orgproj.Viewer, n pkgdomain.Name, page projection.PageArgs, cond string, args []any) (projection.Paged[Version], error) {
	return paginate(ctx, r, projection.Spec[Version]{
		Select: `pv.id, pv.package_id, pv.name, pv.description, pv.license, pv.created_at, pv.updated_at,
			(SELECT json_group_array(name) FROM (SELECT t.name FROM package_tags t WHERE t.version_id = pv.id
				UNION SELECT t.name FROM deleted_package_tags t WHERE t.version_id = pv.id ORDER BY 1)),
			cm.media_type, cm.size, nv.digest, nv.size, nv.shasum, nv.integrity, pv.deleted_at, COALESCE(` + isRestorable + `, 0), ` + actorColumns("w"),
		From: packagesFrom + ` JOIN package_versions pv ON pv.package_id = p.id JOIN actors w ON w.id = pv.publisher_id
			LEFT JOIN container_manifests cm ON cm.version_id = pv.id LEFT JOIN npm_versions nv ON nv.version_id = pv.id`,
		Where: []string{readable, isPackage, cond},
		Args:  slices.Concat([]any{orgproj.AccessKey(ctx, v)}, packageArgs(n), args),
		ID:    `pv.id`, Descending: true, Page: page,
		Scan: func(scan func(...any) error) (Version, error) {
			var (
				pv                     Version
				created, updated, tags string
				mediaType, deleted     *string
				size                   *int64
				tarball                nullTarball
				publisher              actor
			)
			if err := scan(slices.Concat([]any{&pv.ID, &pv.PackageID, &pv.Name, &pv.Description, &pv.License, &created, &updated, &tags, &mediaType, &size}, tarball.dest(), []any{&deleted, &pv.Restorable}, publisher.dest())...); err != nil {
				return pv, err
			}
			if err := json.Unmarshal([]byte(tags), &pv.Tags); err != nil {
				return pv, fmt.Errorf("tags: %w", err)
			}
			if mediaType != nil && size != nil {
				pv.Container = &Manifest{Digest: digest.Digest(pv.Name), MediaType: *mediaType, Size: *size}
			}
			pv.NPM = tarball.tarball()
			if deleted != nil {
				at, err := projection.ParseTime(*deleted)
				if err != nil {
					return pv, fmt.Errorf("deleted_at: %w", err)
				}
				pv.DeletedAt = &at
			}
			pv.Publisher = publisher.actor()
			return pv, parseTimes(created, updated, &pv.CreatedAt, &pv.UpdatedAt)
		},
	})
}

// Image is what an image's manifest and config say of it, as they have it.
type Image struct {
	Config v1.Descriptor     `json:"config"`
	Layers []v1.Descriptor   `json:"layers"`
	Labels map[string]string `json:"labels"`
}

// Image is what a container's version is, nil if it isn't an image: an index, or a
// chart.
func (r *Reader) Image(ctx context.Context, v orgproj.Viewer, n pkgdomain.Name, id int64) (*Image, error) {
	raw, err := r.document(ctx, v, n, id, `SELECT image FROM container_manifests WHERE version_id = ?`)
	if err != nil || raw == nil {
		return nil, err
	}
	var image Image
	if err := json.Unmarshal([]byte(*raw), &image); err != nil {
		return nil, fmt.Errorf("image: %w", err)
	}
	return &image, nil
}

// NPMManifest is an npm version's manifest, as it was published.
func (r *Reader) NPMManifest(ctx context.Context, v orgproj.Viewer, n pkgdomain.Name, id int64) (json.RawMessage, error) {
	raw, err := r.document(ctx, v, n, id, `SELECT manifest FROM npm_versions WHERE version_id = ?`)
	if err != nil {
		return nil, err
	}
	if raw == nil {
		return nil, notFound(n)
	}
	return json.RawMessage(*raw), nil
}

// document is the one column of a version's row that the query selects, for a
// viewer who can read the version. nil is null, or no row.
func (r *Reader) document(ctx context.Context, v orgproj.Viewer, n pkgdomain.Name, id int64, query string) (*string, error) {
	pv, err := r.VersionByID(ctx, v, n, id)
	if err != nil {
		return nil, err
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read version: %w", err)
	}
	found, err := projection.QueryAll(ctx, db, func(rows *sql.Rows) (*string, error) {
		var s *string
		return s, rows.Scan(&s)
	}, query, pv.ID)
	if err != nil {
		return nil, fmt.Errorf("read version: %w", err)
	}
	if len(found) == 0 {
		return nil, nil //nolint:nilnil // no row is what the caller asks about
	}
	return found[0], nil
}

// NPMVersion is a version as a packument has it.
type NPMVersion struct {
	// Name is the version.
	Name string
	// Manifest is what it was published with, dist included, whose tarball is an
	// address that the client made up.
	Manifest    json.RawMessage
	Tarball     Tarball
	Publisher   orgproj.Actor
	PublishedAt time.Time
}

// Packument is all that npm's registry says of a package: the package, its
// dist-tags in byte order, and its versions in the order they were published.
type Packument struct {
	Package  Package
	Tags     []Tag
	Versions []NPMVersion
}

// Packument is an npm package with every version's manifest.
func (r *Reader) Packument(ctx context.Context, v orgproj.Viewer, n pkgdomain.Name) (Packument, error) {
	if n.Kind != pkgdomain.NPM {
		return Packument{}, notFound(n) // no other has one
	}
	p, err := r.Package(ctx, v, n)
	if err != nil {
		return Packument{}, err
	}
	out := Packument{Package: p}
	if out.Tags, _, err = r.Tags(ctx, v, n, "", -1); err != nil {
		return Packument{}, err
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return Packument{}, fmt.Errorf("read packument: %w", err)
	}
	out.Versions, err = projection.QueryAll(ctx, db, func(rows *sql.Rows) (NPMVersion, error) {
		var (
			nv                NPMVersion
			manifest, created string
			publisher         actor
		)
		if err := rows.Scan(slices.Concat([]any{&nv.Name, &created, &manifest, &nv.Tarball.Digest, &nv.Tarball.Size, &nv.Tarball.Shasum, &nv.Tarball.Integrity}, publisher.dest())...); err != nil {
			return nv, err //nolint:wrapcheck // QueryAll wraps it
		}
		nv.Manifest, nv.Publisher = json.RawMessage(manifest), publisher.actor()
		var err error
		if nv.PublishedAt, err = projection.ParseTime(created); err != nil {
			return nv, fmt.Errorf("created_at: %w", err)
		}
		return nv, nil
	}, `SELECT pv.name, pv.created_at, nv.manifest, nv.digest, nv.size, nv.shasum, nv.integrity, `+actorColumns("w")+`
		FROM package_versions pv JOIN npm_versions nv ON nv.version_id = pv.id JOIN actors w ON w.id = pv.publisher_id
		WHERE pv.package_id = ? AND `+isLive+` ORDER BY pv.id`, p.ID)
	if err != nil {
		return Packument{}, fmt.Errorf("read packument: %w", err)
	}
	return out, nil
}

// Tags lists a package's tags in byte order, those after the one named ("" for
// all), and limit of them at most (below 0 for no limit). more is whether others
// follow. after needn't be a tag of the package.
func (r *Reader) Tags(ctx context.Context, v orgproj.Viewer, n pkgdomain.Name, after string, limit int) (tags []Tag, more bool, err error) {
	p, err := r.Package(ctx, v, n)
	if err != nil {
		return nil, false, err
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("read tags: %w", err)
	}
	fetch := limit
	if limit >= 0 {
		fetch++ // one more says there is more
	}
	tags, err = projection.QueryAll(ctx, db, func(rows *sql.Rows) (Tag, error) {
		var t Tag
		return t, rows.Scan(&t.Name, &t.Version)
	}, `SELECT t.name, pv.name FROM package_tags t JOIN package_versions pv ON pv.id = t.version_id
		WHERE t.package_id = ? AND t.name > ? ORDER BY t.name LIMIT ?`, p.ID, after, fetch)
	if err != nil {
		return nil, false, fmt.Errorf("read tags: %w", err)
	}
	if limit >= 0 && len(tags) > limit {
		return tags[:limit], true, nil
	}
	return tags, false, nil
}

// Blob is the blob with the digest, if one of the package's images names it. A
// blob is only ever served through a package: to say it is in the store would tell
// who asks that somebody has it. A manifest is not a blob: see VersionByName.
func (r *Reader) Blob(ctx context.Context, v orgproj.Viewer, n pkgdomain.Name, d digest.Digest) (Blob, error) {
	p, err := r.Package(ctx, v, n)
	if err != nil {
		return Blob{}, err
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return Blob{}, fmt.Errorf("read blob: %w", err)
	}
	found, err := projection.QueryAll(ctx, db, func(rows *sql.Rows) (Blob, error) {
		b := Blob{Digest: d}
		return b, rows.Scan(&b.MediaType, &b.Size)
	}, `SELECT c.media_type, c.size FROM container_names c JOIN package_versions pv ON pv.id = c.version_id
		WHERE c.digest = ? AND c.kind = 'blob' AND pv.package_id = ? AND `+isLive+` ORDER BY pv.id DESC LIMIT 1`, d.String(), p.ID)
	if err != nil {
		return Blob{}, fmt.Errorf("read blob: %w", err)
	}
	if len(found) == 0 {
		return Blob{}, fmt.Errorf("%w: blob %s of %s package %s", ErrNotFound, d, n.Kind, n)
	}
	return found[0], nil
}

func paginate[T any](ctx context.Context, r *Reader, s projection.Spec[T]) (projection.Paged[T], error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return projection.Paged[T]{}, fmt.Errorf("read packages: %w", err)
	}
	page, err := projection.Paginate(ctx, db, s)
	if err != nil {
		return projection.Paged[T]{}, fmt.Errorf("read packages: %w", err)
	}
	return page, nil
}

// actorColumns are the columns an actor scans, of the accounts joined as alias.
func actorColumns(alias string) string {
	return alias + `.id, ` + alias + `.kind, ` + alias + `.login, ` + alias + `.created_at`
}

type actor struct {
	a       orgproj.Actor
	created string
}

func (a *actor) dest() []any { return []any{&a.a.ID, &a.a.Kind, &a.a.Login, &a.created} }

func (a *actor) actor() orgproj.Actor {
	a.a.Legacy = a.created < projection.FormatTime(orgproj.LegacyNodesBefore())
	return a.a
}

func parseTimes(created, updated string, createdAt, updatedAt *time.Time) error {
	var err error
	if *createdAt, err = projection.ParseTime(created); err != nil {
		return fmt.Errorf("created_at: %w", err)
	}
	if *updatedAt, err = projection.ParseTime(updated); err != nil {
		return fmt.Errorf("updated_at: %w", err)
	}
	return nil
}
