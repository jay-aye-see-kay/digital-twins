package pkgproj

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// npmFeature is what is published to npm's registry, and its dist-tags.
func npmFeature() projection.Feature[rule] {
	believed := func(bumps string, bump func(ctx context.Context, tx projection.Tx, ev eventlog.Event) error) rule {
		return rule{
			Bumps: bumps, Status: projection.Believed, Source: "docs/packages.md, npm's model",
			bump: bump,
		}
	}
	return projection.Feature[rule]{
		Name:   "npm",
		Tables: npmTables(),
		Writes: map[eventlog.Type]projection.Write{
			pkgdomain.TypeNPMVersionPublished: projection.Unchecked(applyNPMPublished),
			pkgdomain.TypeNPMTagSet: projection.Unchecked(func(ctx context.Context, tx projection.Tx, ev eventlog.Event, p pkgdomain.NPMTagSet) error {
				n, err := parseName(pkgdomain.NPM, p.Package)
				if err != nil {
					return err
				}
				return setTag(ctx, tx, ev, n, p.Tag, p.Version)
			}),
			pkgdomain.TypeNPMTagRemoved: projection.Unchecked(func(ctx context.Context, tx projection.Tx, _ eventlog.Event, p pkgdomain.NPMTagRemoved) error {
				n, err := parseName(pkgdomain.NPM, p.Package)
				if err != nil {
					return err
				}
				return changeOne(ctx, tx, n, `DELETE FROM package_tags WHERE package_id = `+packageIDOf+` AND name = ?`, append(packageArgs(n), p.Tag)...)
			}),
		},
		Bumps: map[eventlog.Type]rule{
			pkgdomain.TypeNPMVersionPublished: believed("the package and the version", bumpPublished),
			pkgdomain.TypeNPMTagSet:           believed("the package and the version, if the tag moved; nothing if it was there (K6)", bumpPublished),
			pkgdomain.TypeNPMTagRemoved: believed("the package", func(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
				p := ev.Payload.(pkgdomain.NPMTagRemoved) //nolint:forcetypeassert // it is the type's rule
				return updatePackage(ctx, tx, pkgdomain.NPM, p.Package, `updated_at = ?`, ts(ev))
			}),
		},
	}
}

func applyNPMPublished(ctx context.Context, tx projection.Tx, ev eventlog.Event, p pkgdomain.NPMVersionPublished) error {
	contents, err := pkgdomain.ReadNPM(p.Package, p.Version, p.Manifest)
	if err != nil {
		return fmt.Errorf("read the manifest: %w", err)
	}
	n, err := parseName(pkgdomain.NPM, p.Package)
	if err != nil {
		return err
	}
	if _, err := insertVersion(ctx, tx, ev, n, p.Version, contents.Description, contents.License); err != nil {
		return err
	}
	// As the log saves it, so that a replay of the saved log has the same bytes.
	manifest, err := json.Marshal(p.Manifest)
	if err != nil {
		return fmt.Errorf("npm manifest: %w", err)
	}
	if _, err := exec(ctx, tx, `INSERT INTO npm_versions (version_id, manifest, digest, size, shasum, integrity) VALUES (?, ?, ?, ?, ?, ?)`,
		ev.Seq, string(manifest), p.Tarball.Digest.String(), p.Tarball.Size, contents.Dist.Shasum, contents.Dist.Integrity); err != nil {
		return err
	}
	var first bool
	if err := tx.QueryRowContext(ctx, `SELECT id = ? FROM packages WHERE id = `+packageIDOf, append([]any{ev.Seq}, packageArgs(n)...)...).Scan(&first); err != nil {
		return fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	for _, tag := range p.PublishTags(first) {
		if err := setTag(ctx, tx, ev, n, tag, p.Version); err != nil {
			return err
		}
	}
	// The domain has refused a repository the field may not link to.
	source, _ := contents.SourceRepo()
	return linkPublished(ctx, tx, ev, n, source)
}
