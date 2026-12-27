package pkgproj

import (
	"context"
	"crypto/md5" //nolint:gosec // G501: the form of a revision, and nothing rests on it
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// touch is a package having changed by an event: its _rev, its modified, and what is kept
// of it. It is the package's id.
func touch(ctx context.Context, tx *sql.Tx, ev eventlog.Event, name string) (int64, error) {
	var id, changes int64
	var rev string
	if err := tx.QueryRowContext(ctx, `SELECT id, rev, changes FROM packages WHERE name = ?`, name).Scan(&id, &rev, &changes); err != nil {
		return 0, fmt.Errorf("%w: a package: %w", projection.ErrDatabase, err)
	}
	changes++
	return id, exec(ctx, tx, `UPDATE packages SET modified_at = ?, rev = ?, changes = ?, changed = ? WHERE id = ?`,
		projection.FormatTime(ev.At), revision(rev, name, changes, ev), changes, ev.Seq, id)
}

// revision is the hash of a _rev, made from the one before it and the change. The event's
// sequence isn't in it: an event of another package's moves that.
func revision(before, name string, changes int64, ev eventlog.Event) string {
	sum := md5.Sum(fmt.Appendf(nil, "%s %s %d %s %s", before, name, changes, ev.Type(), projection.FormatTime(ev.At))) //nolint:gosec // G401: as above
	return hex.EncodeToString(sum[:])
}

func setTag(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p pkgdomain.DistTagSet) error {
	id, err := touch(ctx, tx, ev, p.Package)
	if err != nil {
		return err
	}
	return putTag(ctx, tx, id, p.Tag, p.Version)
}

func putTag(ctx context.Context, tx *sql.Tx, id int64, tag, version string) error {
	return exec(ctx, tx, `INSERT INTO dist_tags (package_id, name, version_id) SELECT package_id, ?, id FROM versions WHERE package_id = ? AND version = ?
		ON CONFLICT (package_id, name) DO UPDATE SET version_id = excluded.version_id`, tag, id, version)
}

func removeTag(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p pkgdomain.DistTagRemoved) error {
	id, err := touch(ctx, tx, ev, p.Package)
	if err != nil {
		return err
	}
	return exec(ctx, tx, `DELETE FROM dist_tags WHERE package_id = ? AND name = ?`, id, p.Tag)
}

// deprecate writes again the versions that are deprecated, or no longer are, in both forms.
func deprecate(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p pkgdomain.VersionsDeprecated) error {
	id, err := touch(ctx, tx, ev, p.Package)
	if err != nil {
		return err
	}
	for _, number := range slices.Sorted(maps.Keys(p.Versions)) {
		var text string
		if err := tx.QueryRowContext(ctx, `SELECT full_text FROM versions WHERE package_id = ? AND version = ?`, id, number).Scan(&text); err != nil {
			return fmt.Errorf("%w: a version: %w", projection.ErrDatabase, err)
		}
		manifest, err := npmdoc.ReadObject(json.RawMessage(text))
		if err != nil {
			return fmt.Errorf("version %s of %s: %w", number, p.Package, err)
		}
		full, short, err := pieces(saying(manifest, p.Versions[number]))
		if err != nil {
			return err
		}
		if err := exec(ctx, tx, `UPDATE versions SET changed = ?, full_text = ?, full_at = ?, short_text = ?, short_at = ? WHERE package_id = ? AND version = ?`,
			ev.Seq, full.Text, full.At, short.Text, short.At, id, number); err != nil {
			return err
		}
	}
	return nil
}
