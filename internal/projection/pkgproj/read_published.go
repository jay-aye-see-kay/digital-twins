package pkgproj

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Published is what the event that published a version did to its package.
type Published struct {
	// VersionID is the version's, and RepoID the package's linked repository, nil
	// for none.
	VersionID int64
	RepoID    *int64
	// New is whether the event made the version, and Tagged whether it put a tag
	// on it that wasn't there. With neither, it was published as it was already.
	New, Tagged bool
}

// Published is what the event with the sequence number did, as it published the
// version with the name, whoever can read it: for the twin's own bookkeeping,
// never to answer a viewer. It is of any kind of package, and is asked before a
// later event changes the version.
func (r *Reader) Published(ctx context.Context, n pkgdomain.Name, version string, seq int64) (Published, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return Published{}, fmt.Errorf("read what was published: %w", err)
	}
	found, err := projection.QueryAll(ctx, db, func(rows *sql.Rows) (Published, error) {
		var p Published
		return p, rows.Scan(&p.VersionID, &p.RepoID, &p.New, &p.Tagged)
	}, `SELECT pv.id, p.repo_id, pv.id = ?, EXISTS (SELECT 1 FROM package_tags t WHERE t.version_id = pv.id AND t.set_by = ?)
		FROM packages p JOIN actors o ON o.id = p.owner_id JOIN package_versions pv ON pv.package_id = p.id
		WHERE `+isPackage+` AND `+isLive+` AND pv.name = ?`, append(append([]any{seq, seq}, packageArgs(n)...), version)...)
	if err != nil {
		return Published{}, fmt.Errorf("read what was published: %w", err)
	}
	if len(found) == 0 {
		return Published{}, fmt.Errorf("%w: version %s of %s package %s", ErrNotFound, version, n.Kind, n)
	}
	return found[0], nil
}
