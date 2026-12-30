package pkgproj

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"

	v1 "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// containerFeature is the packages, and what is pushed to the container registry.
func containerFeature(blobs blob.Source) projection.Feature[rule] {
	return projection.Feature[rule]{
		Name:   "containers",
		Tables: slices.Concat(packageTables(), containerTables()),
		Writes: map[eventlog.Type]projection.Write{
			pkgdomain.TypeContainerManifestPushed: projection.Unchecked(func(ctx context.Context, tx projection.Tx, ev eventlog.Event, p pkgdomain.ContainerManifestPushed) error {
				return applyManifestPushed(ctx, tx, ev, p, blobs)
			}),
		},
		Bumps: map[eventlog.Type]rule{
			pkgdomain.TypeContainerManifestPushed: {
				BumpRule: projection.BumpRule{
					Bumps:  "the package and the version, if the version or its tag is new; nothing if it was pushed as it is (K6)",
					Status: projection.Believed, Source: "docs/packages.md, What REST shows",
				},
				bump: bumpPublished,
			},
		},
	}
}

func applyManifestPushed(ctx context.Context, tx projection.Tx, ev eventlog.Event, p pkgdomain.ContainerManifestPushed, blobs blob.Source) error {
	contents, err := pkgdomain.Read(p, blobs)
	if err != nil {
		return fmt.Errorf("read the manifest: %w", err)
	}
	n, err := parseName(pkgdomain.Container, p.Package)
	if err != nil {
		return err
	}
	name := p.Manifest.Digest.String()
	created, err := insertVersion(ctx, tx, ev, n, name, contents.Labels[v1.AnnotationDescription], contents.Labels[v1.AnnotationLicenses])
	if err != nil {
		return err
	}
	if created {
		if err := insertManifest(ctx, tx, ev.Seq, p, contents); err != nil {
			return err
		}
	}
	if p.Tag != "" {
		if err := setTag(ctx, tx, ev, n, p.Tag, name); err != nil {
			return err
		}
	}
	// The domain has refused a repository the label may not link to.
	source, _ := contents.SourceRepo()
	return linkPublished(ctx, tx, ev, n, source)
}

// insertVersion adds a version that isn't there, and the package if it is the
// first, which is private unless a job published it (pkgdomain.NewVisibility). created is whether it wasn't.
func insertVersion(ctx context.Context, tx projection.Tx, ev eventlog.Event, n pkgdomain.Name, name, description, license string) (created bool, err error) {
	id := packageArgs(n)
	publisher := orgdomain.Fold(ev.Actor)
	repo, public, err := jobRepo(ctx, tx, ev)
	if err != nil {
		return false, err
	}
	visibility := string(pkgdomain.NewVisibility(repo != "", public))
	if _, err := exec(ctx, tx, `INSERT INTO packages (id, owner_id, type, name, publisher_id, visibility, created_at, updated_at)
		VALUES (?, (SELECT id FROM actors WHERE login_key = ?), ?, ?, (SELECT id FROM actors WHERE login_key = ?), ?, ?, ?)
		ON CONFLICT (owner_id, type, name) WHERE deleted_at IS NULL DO NOTHING`,
		ev.Seq, id[0], id[1], id[2], publisher, visibility, ts(ev), ts(ev)); err != nil {
		return false, err
	}
	rows, err := exec(ctx, tx, `INSERT INTO package_versions (id, package_id, name, description, license, publisher_id, created_at, updated_at)
		VALUES (?, `+packageIDOf+`, ?, NULLIF(?, ''), NULLIF(?, ''), (SELECT id FROM actors WHERE login_key = ?), ?, ?)
		ON CONFLICT (package_id, name) WHERE deleted_at IS NULL DO NOTHING`,
		slices.Concat([]any{ev.Seq}, id, []any{name, description, license, publisher, ts(ev), ts(ev)})...)
	return rows == 1, err
}

// setTag puts a tag on a version, and does nothing to one that is there already.
func setTag(ctx context.Context, tx projection.Tx, ev eventlog.Event, n pkgdomain.Name, tag, version string) error {
	_, err := exec(ctx, tx, `INSERT INTO package_tags (package_id, name, version_id, set_by)
		SELECT package_id, ?, id, ? FROM package_versions WHERE package_id = `+packageIDOf+` AND name = ? AND deleted_at IS NULL
		ON CONFLICT (package_id, name) DO UPDATE SET version_id = excluded.version_id, set_by = excluded.set_by
			WHERE version_id != excluded.version_id`,
		slices.Concat([]any{tag, ev.Seq}, packageArgs(n), []any{version})...)
	return err
}

// linkPublished links a package that never was to the repository its publish
// names, if that is there, and gives it that repository's access, unless its
// organisation turned that off or somebody has been given access already. What a job
// publishes is linked to its own repository, whatever it names.
func linkPublished(ctx context.Context, tx projection.Tx, ev eventlog.Event, n pkgdomain.Name, source string) error {
	own, _, err := jobRepo(ctx, tx, ev)
	if err != nil {
		return err
	}
	if source = cmp.Or(own, source); source == "" {
		return nil
	}
	settings, err := orgSettings(ctx, tx, n.Owner)
	if err != nil {
		return err
	}
	repo := orgdomain.Fold(source)
	_, err = exec(ctx, tx, `UPDATE packages SET linked = 1, repo_id = (SELECT id FROM repos WHERE full_name_key = ?), inherits = ?
			AND NOT EXISTS (SELECT 1 FROM package_user_grants g WHERE g.package_id = packages.id)
			AND NOT EXISTS (SELECT 1 FROM package_team_grants g WHERE g.package_id = packages.id)
		WHERE id = `+packageIDOf+` AND linked = 0 AND EXISTS (SELECT 1 FROM repos WHERE full_name_key = ?)`,
		slices.Concat([]any{repo, settings.InheritAccess}, packageArgs(n), []any{repo})...)
	return err
}

// jobRepo is the repository of the job whose token caused an event, and whether that is
// public; "" if none did.
func jobRepo(ctx context.Context, tx projection.Tx, ev eventlog.Event) (fullName string, public bool, err error) {
	if ev.Job == 0 {
		return "", false, nil
	}
	err = tx.QueryRowContext(ctx, `SELECT r.full_name_key, r.visibility = 'public' FROM installation_tokens it
		JOIN installation_token_repos tr ON tr.token = it.token JOIN repos r ON r.id = tr.repo_id WHERE it.job_id = ?`, ev.Job).Scan(&fullName, &public)
	if err != nil {
		return "", false, fmt.Errorf("%w: the repository of job %d: %w", projection.ErrDatabase, ev.Job, err)
	}
	return fullName, public, nil
}

func insertManifest(ctx context.Context, tx projection.Tx, version int64, p pkgdomain.ContainerManifestPushed, contents pkgdomain.Contents) error {
	var image *string
	if contents.Layers != nil {
		data, err := json.Marshal(Image{Config: contents.Names[0], Layers: contents.Layers, Labels: contents.Labels})
		if err != nil {
			return fmt.Errorf("image: %w", err)
		}
		s := string(data)
		image = &s
	}
	if _, err := exec(ctx, tx, `INSERT INTO container_manifests (version_id, media_type, size, image) VALUES (?, ?, ?, ?)`,
		version, p.MediaType, p.Manifest.Size, image); err != nil {
		return err
	}
	kind := "blob"
	if contents.Index {
		kind = "manifest"
	}
	for i, d := range contents.Names {
		if _, err := exec(ctx, tx, `INSERT INTO container_names (version_id, position, kind, digest, media_type, size) VALUES (?, ?, ?, ?, ?, ?)`,
			version, i, kind, d.Digest.String(), d.MediaType, d.Size); err != nil {
			return err
		}
	}
	return nil
}

// bumpPublished moves the version an event made or tagged, and its package. The
// version a tag leaves keeps its time (believed).
func bumpPublished(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
	const touched = `(SELECT id FROM package_versions WHERE id = ? UNION SELECT version_id FROM package_tags WHERE set_by = ?)`
	if _, err := exec(ctx, tx, `UPDATE package_versions SET updated_at = ? WHERE id IN `+touched, ts(ev), ev.Seq, ev.Seq); err != nil {
		return err
	}
	_, err := exec(ctx, tx, `UPDATE packages SET updated_at = ?
		WHERE id IN (SELECT package_id FROM package_versions WHERE id IN `+touched+`)`, ts(ev), ev.Seq, ev.Seq)
	return err
}
