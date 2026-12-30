package prproj

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Card 357: releases (docs/domain-releases.md). A row is one release; which
// commit it is of, its created_at (that commit's date) and which release is
// the repository's latest are worked out as its writes are applied, by the
// domain's own rules (prdomain.ReleaseCommit, prdomain.LatestRelease).

func releaseTables() []string {
	return []string{
		`CREATE TABLE releases (
		-- id is the sequence of the release_created
		id INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		tag_name TEXT NOT NULL,
		-- as given, or the default branch's name as it was for none given
		target_commitish TEXT NOT NULL,
		-- whether target_commitish was given: an edit of a draft reads it again
		target_given INTEGER NOT NULL,
		name TEXT,
		body TEXT,
		draft INTEGER NOT NULL,
		prerelease INTEGER NOT NULL,
		-- derived: prdomain.LatestRelease
		is_latest INTEGER NOT NULL DEFAULT 0,
		-- derived: the commit it is of (prdomain.ReleaseCommit), whose date created_at is
		commit_sha TEXT NOT NULL,
		author_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		created_at TEXT NOT NULL,
		published_at TEXT,
		updated_at TEXT NOT NULL
	) STRICT`,
		`CREATE INDEX releases_by_repo ON releases (repo_id, created_at, id)`,
	}
}

// releaseFeature is card 357's: releases.
func releaseFeature() feature {
	return feature{
		Name:   "releases",
		Tables: releaseTables(),
		Writes: map[eventlog.Type]projection.Write{
			prdomain.TypeReleaseCreated:   projection.Checked(checkReleaseCreated, applyReleaseCreated),
			prdomain.TypeReleaseEdited:    projection.Checked(checkReleaseEdited, applyReleaseEdited),
			prdomain.TypeReleasePublished: projection.Checked(checkReleasePublished, applyReleasePublished),
			prdomain.TypeReleaseDeleted:   projection.Checked(checkReleaseDeleted, applyReleaseDeleted),
		},
		Bumps: map[eventlog.Type]rule{
			prdomain.TypeReleaseCreated:   none(projection.Believed, releaseBumps),
			prdomain.TypeReleaseEdited:    none(projection.Believed, releaseBumps),
			prdomain.TypeReleasePublished: none(projection.Believed, releaseBumps),
			prdomain.TypeReleaseDeleted:   none(projection.Believed, releaseBumps),
		},
	}
}

const releaseBumps = "domain-releases.md: a release is no pull request's, and the tag it makes is no branch"

func applyReleaseCreated(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.ReleaseCreated) error {
	repoID, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	author, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	target := p.TargetCommitish
	if target == "" {
		if target, err = one[string](ctx, tx, `SELECT default_branch FROM repos WHERE id = ?`, repoID); err != nil {
			return err
		}
	}
	var published *string
	if !p.Draft {
		at := ts(ev)
		published = &at
	}
	if err := execOne(ctx, tx, `INSERT INTO releases (id, repo_id, tag_name, target_commitish, target_given, name, body, draft, prerelease, commit_sha, author_id, created_at, published_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, '', ?, ?)`,
		ev.Seq, repoID, p.TagName, target, p.TargetCommitish != "", p.Name, p.Body, p.Draft, p.Prerelease, author, published, ts(ev)); err != nil {
		return err
	}
	return settleRelease(ctx, tx, ev, p.Repo, repoID, ev.Seq, p.MakeLatest, !p.Draft)
}

func applyReleaseEdited(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.ReleaseEdited) error {
	repoID, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	if err := execOne(ctx, tx, `UPDATE releases SET
		tag_name = coalesce(?1, tag_name),
		target_commitish = coalesce(?2, target_commitish), target_given = target_given OR ?2 IS NOT NULL,
		name = coalesce(?3, name), body = coalesce(?4, body), prerelease = coalesce(?5, prerelease), updated_at = ?6
		WHERE repo_id = ?7 AND id = ?8`, p.TagName, p.TargetCommitish, p.Name, p.Body, p.Prerelease, ts(ev), repoID, p.Release); err != nil {
		return err
	}
	return settleRelease(ctx, tx, ev, p.Repo, repoID, p.Release, p.MakeLatest, false)
}

func applyReleasePublished(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.ReleasePublished) error {
	repoID, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	if err := execOne(ctx, tx, `UPDATE releases SET draft = 0, published_at = ?1, updated_at = ?1 WHERE repo_id = ? AND id = ? AND draft`, ts(ev), repoID, p.Release); err != nil {
		return err
	}
	return settleRelease(ctx, tx, ev, p.Repo, repoID, p.Release, p.MakeLatest, true)
}

func applyReleaseDeleted(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.ReleaseDeleted) error {
	repoID, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	if err := execOne(ctx, tx, `DELETE FROM releases WHERE repo_id = ? AND id = ?`, repoID, p.Release); err != nil {
		return err
	}
	return settleLatest(ctx, tx, repoID, 0)
}

// settleRelease puts a written release on its commit, makes its tag if it is
// published and has none, and works out the repository's latest release.
func settleRelease(ctx context.Context, tx projection.Tx, ev eventlog.Event, repo string, repoID, id int64, asked prdomain.ReleaseLatest, publishes bool) error {
	var tag, target, branch string
	var given, draft, prerelease bool
	if err := tx.QueryRowContext(ctx, `SELECT r.tag_name, r.target_commitish, r.target_given, r.draft, r.prerelease, rp.default_branch
		FROM releases r JOIN repos rp ON rp.id = r.repo_id WHERE r.id = ?`, id).
		Scan(&tag, &target, &given, &draft, &prerelease, &branch); err != nil {
		return fmt.Errorf("%w: release %d: %w", projection.ErrDatabase, id, err)
	}
	if !given {
		target = ""
	}
	// Only a draft moves: a published release stays on the commit it was
	// published at, whatever becomes of its tag.
	if draft || publishes {
		if err := placeRelease(ctx, tx, ev, repo, repoID, id, branch, tag, target, draft); err != nil {
			return err
		}
	}
	// One that says "true", or says nothing as it is published ("Defaults to true for
	// newly published releases"), and is no draft or prerelease.
	var explicit int64
	if !draft && !prerelease && (asked == prdomain.LatestTrue || asked == prdomain.LatestUnset && publishes) {
		explicit = id
	}
	return settleLatest(ctx, tx, repoID, explicit)
}

// placeRelease puts a release on the commit it is of, and makes its tag if it
// is published and the repository hasn't got it.
func placeRelease(ctx context.Context, tx projection.Tx, ev eventlog.Event, repo string, repoID, id int64, branch, tag, target string, draft bool) error {
	store, err := loadStore(ctx, tx, repoID)
	if err != nil {
		return err
	}
	c, tagged, err := prdomain.ReleaseCommit(store, branch, tag, target)
	if err != nil {
		return fmt.Errorf("%w: release %d: %w", projection.ErrFault, id, err)
	}
	if err := execOne(ctx, tx, `UPDATE releases SET commit_sha = ?, created_at = ? WHERE id = ?`, c.SHA, projection.FormatTime(c.Committer.When), id); err != nil {
		return err
	}
	if draft || tagged {
		return nil
	}
	return setRef(ctx, tx, ev, repo, gitmodel.TagsPrefix+tag, c.SHA)
}

// settleLatest marks the repository's latest release after a write that named
// one (explicit) or none (0).
func settleLatest(ctx context.Context, tx projection.Tx, repoID, explicit int64) error {
	current := explicit
	all, err := queryAll(ctx, tx, func(rows *sql.Rows) (prdomain.ReleaseStanding, error) {
		var s prdomain.ReleaseStanding
		var at string
		var latest bool
		if err := rows.Scan(&s.ID, &s.Draft, &s.Prerelease, &at, &latest); err != nil {
			return s, scanErr(err)
		}
		if latest && current == 0 {
			current = s.ID
		}
		var err error
		s.CreatedAt, err = parseTime(at, "release created_at", s.ID)
		return s, err
	}, `SELECT id, draft, prerelease, created_at, is_latest FROM releases WHERE repo_id = ? ORDER BY id`, repoID)
	if err != nil {
		return err
	}
	return exec(ctx, tx, `UPDATE releases SET is_latest = (id = ?1) WHERE repo_id = ?2 AND is_latest <> (id = ?1)`, prdomain.LatestRelease(current, all), repoID)
}

// Release is one release of a repository.
type Release struct {
	ID     int64
	RepoID int64
	// TagName is its tag's name, which is a tag of the repository once the
	// release is published.
	TagName         string
	TargetCommitish string
	// Name and Body are nil when it was made without them.
	Name, Body        *string
	Draft, Prerelease bool
	// Latest is whether it is the repository's latest release.
	Latest bool
	// CommitSHA is the commit it is of.
	CommitSHA string
	Author    orgproj.Account
	// CreatedAt is its commit's date. PublishedAt is nil for a draft.
	CreatedAt   time.Time
	PublishedAt *time.Time
	UpdatedAt   time.Time
}

// PageName is the last part of the release's page on github.com, and of its
// assets' download addresses: its tag, or for a draft, which has none yet,
// "untagged-" and twenty hex digits (believed: remembered of GitHub's drafts;
// the digits are the twin's own, of the release's ID).
func (r Release) PageName() string {
	if !r.Draft {
		return r.TagName
	}
	sum := sha256.Sum256([]byte("release " + strconv.FormatInt(r.ID, 10)))
	return "untagged-" + hex.EncodeToString(sum[:10])
}

// NodeID is the release's node ID (ids.Release).
func (r Release) NodeID() string { return ids.NodeInRepo(ids.Release, r.RepoID, r.ID) }

const releaseColumns = `r.id, r.tag_name, r.target_commitish, r.name, r.body, r.draft, r.prerelease, r.is_latest, r.commit_sha, r.author_id, r.created_at, r.published_at, r.updated_at`

type releaseRow struct {
	r                Release
	name, body       sql.NullString
	author           int64
	created, updated string
	published        sql.NullString
}

func scanReleaseRow(scan func(dest ...any) error) (releaseRow, error) {
	var x releaseRow
	r := &x.r
	err := scan(&r.ID, &r.TagName, &r.TargetCommitish, &x.name, &x.body, &r.Draft, &r.Prerelease, &r.Latest, &r.CommitSHA, &x.author, &x.created, &x.published, &x.updated)
	return x, scanErr(err)
}

func (e *env) release(ctx context.Context, repoID int64, x releaseRow) (Release, error) {
	r := x.r
	r.RepoID, r.Name, r.Body = repoID, optional(x.name), optional(x.body)
	var err error
	if r.CreatedAt, err = parseTime(x.created, "release created_at", r.ID); err != nil {
		return Release{}, err
	}
	if r.UpdatedAt, err = parseTime(x.updated, "release updated_at", r.ID); err != nil {
		return Release{}, err
	}
	if x.published.Valid {
		at, err := parseTime(x.published.String, "release published_at", r.ID)
		if err != nil {
			return Release{}, err
		}
		r.PublishedAt = &at
	}
	if r.Author, err = e.account(ctx, x.author); err != nil {
		return Release{}, err
	}
	return r, nil
}

// releaseEnv is checkEnv with whether the viewer sees the repository's
// drafts: "Only users with push access will receive listings for draft
// releases."
func (r *Reader) releaseEnv(ctx context.Context, v Viewer, repoID int64) (*env, bool, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, false, err
	}
	rp, err := e.repo(ctx, repoID)
	if err != nil {
		return nil, false, err
	}
	return e, rp.Permission.AtLeast(orgdomain.Write), nil
}

// ReleaseOrder is how a list of releases is ordered.
type ReleaseOrder int

// The orders: by created_at (the default) or by name, ties by ID.
const (
	ReleasesByCreated ReleaseOrder = iota
	ReleasesByName
)

// Releases lists the releases of a repository the viewer can see, drafts
// only to a viewer who can push: newest first by created_at unless ascending,
// ties by ID.
func (r *Reader) Releases(ctx context.Context, v Viewer, repoID int64, order ReleaseOrder, ascending bool, page projection.PageArgs) (projection.Paged[Release], error) {
	none := projection.Paged[Release]{}
	e, drafts, err := r.releaseEnv(ctx, v, repoID)
	if err != nil {
		return none, err
	}
	spec := projection.Spec[releaseRow]{
		Select: releaseColumns, From: `FROM releases r`, Where: []string{`r.repo_id = ?`}, Args: []any{repoID},
		Key: `r.created_at`, ID: `r.id`, CheckKey: isTimestamp, Descending: !ascending, Page: page, Scan: scanReleaseRow,
	}
	if order == ReleasesByName {
		spec.Key, spec.CheckKey = `coalesce(r.name, '')`, nil
	}
	if !drafts {
		spec.Where = append(spec.Where, `NOT r.draft`)
	}
	rows, err := projection.Paginate(ctx, e.db, spec)
	if err != nil {
		return none, fmt.Errorf("list releases: %w", err)
	}
	out := projection.Paged[Release]{Items: make([]Release, len(rows.Items)), Cursors: rows.Cursors, Total: rows.Total, PageInfo: rows.PageInfo}
	for i, x := range rows.Items {
		if out.Items[i], err = e.release(ctx, repoID, x); err != nil {
			return none, err
		}
	}
	return out, nil
}

// releaseWhere is the one release of a repository that a condition on r
// keeps, as the viewer sees it, or ErrNotFound: a draft is there only for a
// viewer who can push.
func (r *Reader) releaseWhere(ctx context.Context, v Viewer, repoID int64, cond string, args ...any) (Release, error) {
	e, drafts, err := r.releaseEnv(ctx, v, repoID)
	if err != nil {
		return Release{}, err
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (releaseRow, error) { return scanReleaseRow(rows.Scan) },
		`SELECT `+releaseColumns+` FROM releases r WHERE r.repo_id = ? AND `+cond+` ORDER BY r.draft, r.id LIMIT 1`, append([]any{repoID}, args...)...)
	if err != nil {
		return Release{}, err
	}
	if len(rows) == 0 || rows[0].r.Draft && !drafts {
		return Release{}, fmt.Errorf("%w: release of repository %d", ErrNotFound, repoID)
	}
	return e.release(ctx, repoID, rows[0])
}

// Release is the repository's release with the ID.
func (r *Reader) Release(ctx context.Context, v Viewer, repoID, id int64) (Release, error) {
	return r.releaseWhere(ctx, v, repoID, `r.id = ?`, id)
}

// ReleaseByTag is the repository's published release of the tag: "Get a
// published release with the specified tag". A draft isn't found by its tag,
// by anyone.
func (r *Reader) ReleaseByTag(ctx context.Context, v Viewer, repoID int64, tag string) (Release, error) {
	return r.releaseWhere(ctx, v, repoID, `NOT r.draft AND r.tag_name = ?`, tag)
}

// ReleaseNamed is the repository's release of a tag as GraphQL's
// Repository.release finds it: the published one, or else a draft that has
// the name for its tag, for a viewer who can push (gh finds a draft so).
func (r *Reader) ReleaseNamed(ctx context.Context, v Viewer, repoID int64, tag string) (Release, error) {
	return r.releaseWhere(ctx, v, repoID, `r.tag_name = ? AND (NOT r.draft OR ?)`, tag, r.seesDrafts(ctx, v, repoID))
}

// seesDrafts is whether the viewer sees the repository's drafts.
func (r *Reader) seesDrafts(ctx context.Context, v Viewer, repoID int64) bool {
	_, drafts, err := r.releaseEnv(ctx, v, repoID)
	return err == nil && drafts
}

// LatestRelease is the repository's latest release, or ErrNotFound for a
// repository with none.
func (r *Reader) LatestRelease(ctx context.Context, v Viewer, repoID int64) (Release, error) {
	return r.releaseWhere(ctx, v, repoID, `r.is_latest`)
}

// ReleaseAnywhere is the release with the ID, whichever repository's, as the
// viewer sees it: a node's lookup.
func (r *Reader) ReleaseAnywhere(ctx context.Context, v Viewer, id int64) (Release, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return Release{}, fmt.Errorf("read releases: %w", err)
	}
	var repoID int64
	if err := db.QueryRowContext(ctx, `SELECT repo_id FROM releases WHERE id = ?`, id).Scan(&repoID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Release{}, fmt.Errorf("%w: release %d", ErrNotFound, id)
		}
		return Release{}, fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	return r.Release(ctx, v, repoID, id)
}

// ReleaseState is the release with the ID as it is, draft or not, whoever
// asks: what an event did to it, for whoever tells of the event.
func (r *Reader) ReleaseState(ctx context.Context, id int64) (Release, error) {
	e, err := r.env(ctx, "")
	if err != nil {
		return Release{}, err
	}
	var repoID int64
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (releaseRow, error) {
		return scanReleaseRow(func(dest ...any) error { return rows.Scan(append(dest, &repoID)...) })
	}, `SELECT `+releaseColumns+`, r.repo_id FROM releases r WHERE r.id = ?`, id)
	if err != nil {
		return Release{}, err
	}
	if len(rows) == 0 {
		return Release{}, fmt.Errorf("%w: release %d", ErrNotFound, id)
	}
	return e.release(ctx, repoID, rows[0])
}
