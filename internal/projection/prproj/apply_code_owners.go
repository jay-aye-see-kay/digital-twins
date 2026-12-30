package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/codeowners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Card 178: the reviews a pull request asks of the owners of the files it
// changes (docs/domain-branch-protection.md#codeowners), an effect of opening
// it, of marking a draft ready, and of what moves its head, changes its base or
// opens it again (card 194).

// runCodeOwners is the code_owners system.
func runCodeOwners(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
	pulls, err := pullsAskingOwners(ctx, tx, ev)
	if err != nil {
		return err
	}
	asker := ownerAsker{ctx: ctx, tx: tx, ev: ev}
	for _, pull := range pulls {
		if err := asker.ask(pull); err != nil { //nolint:contextcheck,nolintlint // contextcheck reads it here: the DB has the context
			return err
		}
	}
	return nil
}

// pullsAskingOwners are the pull requests, by their numbers, whose owners the
// event may ask: open ones that aren't drafts, opened, marked ready, given a new
// base, opened again, or whose head the event moved.
func pullsAskingOwners(ctx context.Context, tx projection.Tx, ev eventlog.Event) ([]int64, error) {
	const open = `SELECT id FROM pulls WHERE NOT is_draft AND ` + pullIsOpen + ` AND `
	named := func(repo string, number int) ([]int64, error) {
		id := ev.Seq // a new pull request's
		if number != 0 {
			var err error
			if id, err = pullIDOf(ctx, tx, repo, number); err != nil {
				return nil, err
			}
		}
		return queryAll(ctx, tx, scanOne[int64], open+`id = ?`, id)
	}
	var repo, branch string
	switch p := ev.Payload.(type) {
	case prdomain.PROpened:
		return named(p.Repo, 0)
	case prdomain.PRReadyForReview:
		return named(p.Repo, p.Number)
	case prdomain.PRReopened:
		return named(p.Repo, p.Number)
	case prdomain.PREdited:
		if p.Base == nil {
			return nil, nil
		}
		return named(p.Repo, p.Number)
	case prdomain.MergeGroupMerged:
		repo, branch = p.Repo, p.Branch
	case prdomain.PRMerged: // its base may be another's head
		var err error
		repo = p.Repo
		if branch, err = one[string](ctx, tx, `SELECT base_branch FROM pulls WHERE number = ? AND repo_id = (SELECT id FROM repos WHERE full_name_key = ?)`, p.Number, key(p.Repo)); err != nil {
			return nil, err
		}
	default:
		var ok bool
		if repo, branch, ok = prdomain.MovedBranchOf(p); !ok {
			return nil, nil
		}
	}
	id, err := repoIDOf(ctx, tx, repo)
	if err != nil {
		return nil, err
	}
	return queryAll(ctx, tx, scanOne[int64], open+`head_repo_id = ? AND head_branch = ? AND NOT head_deleted ORDER BY repo_id, number`, id, branch)
}

// ownerAsker asks the owners one event brings in, of every pull request it
// does. requests is how many it has made: they are the event's children, in
// order.
type ownerAsker struct {
	ctx      context.Context //nolint:containedctx // lives for one tick
	tx       projection.Tx
	ev       eventlog.Event
	requests int
	w        *eventWriter
}

func (a *ownerAsker) ask(pull int64) error {
	pr, err := mergingPullBy(a.tx, `p.id = ?`, pull)
	if err != nil {
		return err
	}
	owners, err := ownersToAsk(a.tx, pr)
	if err != nil || len(owners) == 0 {
		return err
	}
	issue, err := one[int64](a.ctx, a.tx, `SELECT id FROM issues WHERE pull_id = ?`, pull)
	if err != nil {
		return err
	}
	if a.w == nil { // their events follow those the cause wrote itself
		n, err := one[int](a.ctx, a.tx, `SELECT count(*) FROM issue_events WHERE seq = ?`, a.ev.Seq)
		if err != nil {
			return err
		}
		a.w = &eventWriter{ctx: a.ctx, tx: a.tx, ev: a.ev, n: n}
	}
	for _, o := range owners {
		row := issueEventRow{issueID: issue, kind: evReviewRequested}
		insert := `INSERT INTO pull_review_requests (pull_id, user_id, id, as_code_owner) VALUES (?, ?, ?, 1)`
		if o.Team {
			row.ref = o.ID
			insert = `INSERT INTO pull_team_review_requests (pull_id, team_id, id, as_code_owner) VALUES (?, ?, ?, 1)`
		} else {
			row.user = o.ID
			if err := subscribeIssue(a.ctx, a.tx, issue, o.ID, a.ev); err != nil {
				return err
			}
		}
		a.requests++
		if err := execOne(a.ctx, a.tx, insert, pull, o.ID, ids.Child(a.ev.Seq, a.requests)); err != nil {
			return err
		}
		if err := exec(a.ctx, a.tx, `INSERT INTO pull_owners_asked (pull_id, owner_id, team) VALUES (?, ?, ?)`, pull, o.ID, b2i(o.Team)); err != nil {
			return err
		}
		if err := a.w.add(row); err != nil {
			return err
		}
	}
	return nil
}

// ownersToAsk are the owners that a pull request asks as it is now. Its check, or that of what
// moved its head, has refused whatever of this isn't known.
func ownersToAsk(tx projection.Tx, pr mergingPull) ([]prdomain.CodeOwner, error) {
	paths, err := changedPaths(tx.Context(), tx, pr.id)
	if err != nil {
		return nil, err
	}
	ask, err := ownersOf(tx.DB, pr, paths)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", projection.ErrFault, err)
	}
	return ask, nil
}

// ownersOf are the owners whom a pull request that changes these paths asks to review it, by the
// file at its base's tip: who aren't asked, never were as owners, whether or not somebody withdrew
// that, and haven't reviewed it, before they owned a file too (B19). It refuses by name where who
// owns one isn't known. A pull request about to be opened has no ID, and has asked nobody.
func ownersOf(db projection.DB, pr mergingPull, paths []string) ([]prdomain.CodeOwner, error) {
	owners, err := codeOwnersOf(db.Context(), db, pr.repoID, pr.base)
	if err != nil || owners == nil {
		return nil, err
	}
	type asked struct {
		id   int64
		team bool
	}
	already := projection.All(db, func(r *sql.Rows) (a asked, err error) { return a, r.Scan(&a.id, &a.team) },
		`SELECT owner_id, team FROM pull_owners_asked WHERE pull_id = ?1
		UNION SELECT user_id, 0 FROM pull_review_requests WHERE pull_id = ?1
		UNION SELECT author_id, 0 FROM reviews WHERE pull_id = ?1 AND submitted_seq IS NOT NULL
		UNION SELECT team_id, 1 FROM pull_team_review_requests WHERE pull_id = ?1`, pr.id)
	return owners.ToAsk(paths, pr.author, func(o prdomain.CodeOwner) bool { return slices.Contains(already, asked{o.ID, o.Team}) })
}

// changedPaths are the paths whose owners a pull request's files have, a renamed
// file's old one among them, as the domain's filePaths.
func changedPaths(ctx context.Context, q projection.Querier, pull int64) ([]string, error) {
	return queryAll(ctx, q, scanOne[string], `SELECT path FROM pull_files WHERE pull_id = ?1
		UNION SELECT previous_path FROM pull_files WHERE pull_id = ?1 AND previous_path <> ''`, pull)
}

func scanOne[T any](r *sql.Rows) (T, error) {
	var v T
	return v, scanErr(r.Scan(&v))
}

// codeOwnersOf reads the CODEOWNERS file at the tip of a branch: nil where it
// owns nothing (prdomain.LoadCodeOwners).
func codeOwnersOf(ctx context.Context, q projection.Querier, repo int64, branch string) (*prdomain.CodeOwners, error) {
	tip := &gitmodel.Commit{Files: map[string]string{}, Modes: map[string]gitmodel.Mode{}}
	places := codeowners.Paths()
	files, err := queryAll(ctx, q, func(r *sql.Rows) ([3]string, error) {
		var f [3]string
		return f, scanErr(r.Scan(&f[0], &f[1], &f[2]))
	}, `SELECT f.path, b.content, f.mode FROM git_branches g JOIN git_files f ON f.repo_id = g.repo_id AND f.sha = g.tip_sha
		JOIN git_blobs b ON b.sha = f.blob_sha
		WHERE g.repo_id = ? AND g.name = ? AND f.path IN (?, ?, ?)`, repo, branch, places[0], places[1], places[2])
	if err != nil || len(files) == 0 {
		return nil, err
	}
	for _, f := range files {
		tip.Files[f[0]] = f[1]
		if m := gitmodel.Mode(f[2]); m != gitmodel.ModeFile {
			tip.Modes[f[0]] = m
		}
	}
	info, err := ownedRepo(ctx, q, repo)
	if err != nil {
		return nil, err
	}
	return prdomain.LoadCodeOwners(info, tip, ownerDirectory{ctx, q, repo})
}

// ownedRepo is what the plan's rule reads of a repository (prdomain.CheckPlan).
func ownedRepo(ctx context.Context, q projection.Querier, repo int64) (orgdomain.RepoInfo, error) {
	rows, err := queryAll(ctx, q, func(r *sql.Rows) (orgdomain.RepoInfo, error) {
		info := orgdomain.RepoInfo{ID: repo}
		return info, scanErr(r.Scan(&info.FullName, &info.Private, &info.OwnerIsOrg, &info.Plan))
	}, `SELECT a.login || '/' || r.name, r.visibility = 'private', o.actor_id IS NOT NULL, COALESCE(o.plan_name, '')
		FROM repos r JOIN actors a ON a.id = r.owner_id LEFT JOIN orgs o ON o.actor_id = r.owner_id WHERE r.id = ?`, repo)
	if err != nil {
		return orgdomain.RepoInfo{}, err
	}
	if len(rows) == 0 {
		return orgdomain.RepoInfo{}, fmt.Errorf("%w: repository %d", ErrInconsistent, repo)
	}
	return rows[0], nil
}

// ownerDirectory is the projection's tables as a prdomain.OwnerDirectory for
// one repository.
type ownerDirectory struct {
	ctx  context.Context //nolint:containedctx // a directory lives for one read
	q    projection.Querier
	repo int64
}

// OwnerByLogin implements prdomain.OwnerDirectory.
func (d ownerDirectory) OwnerByLogin(login string) (orgdomain.OwnerUser, bool, error) {
	return d.user(`a.login_key = ?2`, key(login))
}

// OwnerByEmail implements prdomain.OwnerDirectory.
func (d ownerDirectory) OwnerByEmail(email string) (orgdomain.OwnerUser, bool, error) {
	return d.user(`a.id IN (SELECT user_id FROM emails WHERE email_key = ?2 AND verified)`, key(email))
}

func (d ownerDirectory) user(where, arg string) (orgdomain.OwnerUser, bool, error) {
	return first(queryAll(d.ctx, d.q, func(r *sql.Rows) (orgdomain.OwnerUser, error) {
		var u orgdomain.OwnerUser
		return u, scanErr(r.Scan(&u.ID, &u.Login, &u.Permission))
	}, `SELECT a.id, a.login, COALESCE(rp.permission, 'none') FROM actors a
		LEFT JOIN repo_permissions rp ON rp.actor_id = a.id AND rp.repo_id = ?1
		WHERE a.kind = 'User' AND `+where+` ORDER BY a.id LIMIT 1`, d.repo, arg))
}

// OwnerTeam implements prdomain.OwnerDirectory.
func (d ownerDirectory) OwnerTeam(org, slug string) (orgdomain.OwnerTeam, bool, error) {
	t, ok, err := first(queryAll(d.ctx, d.q, func(r *sql.Rows) (orgdomain.OwnerTeam, error) {
		var t orgdomain.OwnerTeam
		return t, scanErr(r.Scan(&t.ID, &t.Slug, &t.Privacy, &t.Assigns))
	}, `SELECT t.id, t.slug, t.privacy, t.review_enabled FROM teams t
		JOIN actors a ON a.id = t.org_id JOIN repos r ON r.owner_id = t.org_id
		WHERE r.id = ? AND a.login_key = ? AND t.slug_key = ?`, d.repo, key(org), key(slug)))
	if err != nil || !ok {
		return t, false, err
	}
	t.Permission, err = teamRole(d.ctx, d.q, t.ID, d.repo)
	return t, err == nil, err
}

// teamRole is the most that a team, or one above it, was given on a repository.
func teamRole(ctx context.Context, q projection.Querier, team, repo int64) (orgdomain.Permission, error) {
	grants, err := queryAll(ctx, q, scanOne[orgdomain.Permission], `WITH RECURSIVE up (id, parent_id) AS (
			SELECT id, parent_id FROM teams WHERE id = ? UNION ALL SELECT t.id, t.parent_id FROM teams t JOIN up ON t.id = up.parent_id)
		SELECT tr.permission FROM team_repos tr JOIN up ON up.id = tr.team_id WHERE tr.repo_id = ?`, team, repo)
	most := orgdomain.None
	for _, p := range grants {
		if p.AtLeast(most) {
			most = p
		}
	}
	return most, err
}

// first is the first row of a query, false where it found none.
func first[T any](rows []T, err error) (T, bool, error) {
	if err != nil || len(rows) == 0 {
		var none T
		return none, false, err
	}
	return rows[0], true, nil
}

// OwnersAsked are the owners an event made pull requests ask, by the pull
// request's ID, each's in the order it asked them (runCodeOwners).
func (r *Reader) OwnersAsked(ctx context.Context, seq int64) (map[int64][]prdomain.CodeOwner, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("code owners asked: %w", err)
	}
	type request struct {
		pull, id int64
		owner    prdomain.CodeOwner
	}
	rows, err := queryAll(ctx, db, func(r *sql.Rows) (request, error) {
		var q request
		return q, scanErr(r.Scan(&q.pull, &q.owner.ID, &q.owner.Name, &q.owner.Team, &q.id))
	}, `SELECT rr.pull_id, a.id, a.login, 0, rr.id AS request FROM pull_review_requests rr JOIN actors a ON a.id = rr.user_id
			WHERE rr.as_code_owner AND rr.id BETWEEN ?1 AND ?2
		UNION ALL SELECT rr.pull_id, t.id, t.slug, 1, rr.id FROM pull_team_review_requests rr JOIN teams t ON t.id = rr.team_id
			WHERE rr.as_code_owner AND rr.id BETWEEN ?1 AND ?2
		ORDER BY request`, ids.Child(seq, 1), ids.Child(seq, ids.ChildrenPerSequence-1))
	if err != nil {
		return nil, err
	}
	out := map[int64][]prdomain.CodeOwner{}
	for _, q := range rows {
		out[q.pull] = append(out[q.pull], q.owner)
	}
	return out, nil
}

// CodeOwners reads the CODEOWNERS file of a commit of the repository against
// who there is now: nil where the file owns nothing, and
// prdomain.ErrOwnersUnmodelled where that isn't known. The caller has checked
// that the viewer may read the repository's contents.
func (r *Reader) CodeOwners(ctx context.Context, repo int64, commit *gitmodel.Commit) (*prdomain.CodeOwners, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("code owners: %w", err)
	}
	info, err := ownedRepo(ctx, db, repo)
	if err != nil {
		return nil, err
	}
	owners, err := prdomain.LoadCodeOwners(info, commit, ownerDirectory{ctx, db, repo})
	if err != nil {
		return nil, fmt.Errorf("code owners: %w", err)
	}
	return owners, nil
}
