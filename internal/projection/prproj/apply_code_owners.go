package prproj

import (
	"context"
	"database/sql"
	"fmt"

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
// it, or of marking a draft ready.

// runCodeOwners is the code_owners system.
func runCodeOwners(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
	var pull int64
	switch p := ev.Payload.(type) {
	case prdomain.PROpened:
		if p.Draft {
			return nil
		}
		pull = ev.Seq
	case prdomain.PRReadyForReview:
		var err error
		if pull, err = pullIDOf(ctx, tx, p.Repo, p.Number); err != nil {
			return err
		}
	default:
		return nil
	}
	owners, issue, err := ownersToAsk(ctx, tx, pull)
	if err != nil || len(owners) == 0 {
		return err
	}
	// Their events follow those the cause wrote itself.
	n, err := one[int](ctx, tx, `SELECT count(*) FROM issue_events WHERE seq = ?`, ev.Seq)
	if err != nil {
		return err
	}
	w := &eventWriter{ctx: ctx, tx: tx, ev: ev, n: n}
	for i, o := range owners {
		row := issueEventRow{issueID: issue, kind: evReviewRequested}
		insert := `INSERT INTO pull_review_requests (pull_id, user_id, id, as_code_owner) VALUES (?, ?, ?, 1)`
		if o.Team {
			row.ref = o.ID
			insert = `INSERT INTO pull_team_review_requests (pull_id, team_id, id, as_code_owner) VALUES (?, ?, ?, 1)`
		} else {
			row.user = o.ID
			if err := subscribeIssue(ctx, tx, issue, o.ID, ev); err != nil {
				return err
			}
		}
		if err := execOne(ctx, tx, insert, pull, o.ID, ids.Child(ev.Seq, i+1)); err != nil {
			return err
		}
		if err := w.add(row); err != nil {
			return err
		}
	}
	return nil
}

// ownersToAsk are the owners of the pull request's files who aren't asked, by
// the file at its base branch's tip, and the pull request's issue.
func ownersToAsk(ctx context.Context, tx *sql.Tx, pull int64) (ask []prdomain.CodeOwner, issue int64, err error) {
	var (
		repo, author int64
		base         string
	)
	if err := tx.QueryRowContext(ctx, `SELECT p.repo_id, p.base_branch, i.author_id, i.id FROM pulls p JOIN issues i ON i.pull_id = p.id WHERE p.id = ?`, pull).
		Scan(&repo, &base, &author, &issue); err != nil {
		return nil, 0, fmt.Errorf("%w: code owners: %w", projection.ErrSystem, err)
	}
	owners, err := codeOwnersOf(ctx, tx, repo, base)
	if err != nil || owners == nil {
		return nil, 0, err
	}
	paths, err := queryAll(ctx, tx, scanOne[string], `SELECT path FROM pull_files WHERE pull_id = ?`, pull)
	if err != nil {
		return nil, 0, err
	}
	type asked struct {
		id   int64
		team bool
	}
	already := map[asked]bool{}
	rows, err := queryAll(ctx, tx, func(r *sql.Rows) (asked, error) {
		var a asked
		return a, scanErr(r.Scan(&a.id, &a.team))
	}, `SELECT user_id, 0 FROM pull_review_requests WHERE pull_id = ?1 UNION ALL SELECT team_id, 1 FROM pull_team_review_requests WHERE pull_id = ?1`, pull)
	if err != nil {
		return nil, 0, err
	}
	for _, a := range rows {
		already[a] = true
	}
	ask, err = owners.ToAsk(paths, author, func(o prdomain.CodeOwner) bool { return already[asked{o.ID, o.Team}] })
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %w", projection.ErrSystem, err)
	}
	return ask, issue, nil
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
	owners, err := prdomain.LoadCodeOwners(info, tip, ownerDirectory{ctx, q, repo})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", projection.ErrSystem, err)
	}
	return owners, nil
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
		t := orgdomain.OwnerTeam{Permission: orgdomain.None}
		return t, scanErr(r.Scan(&t.ID, &t.Slug, &t.Privacy, &t.Assigns))
	}, `SELECT t.id, t.slug, t.privacy, t.review_enabled FROM teams t
		JOIN actors a ON a.id = t.org_id JOIN repos r ON r.owner_id = t.org_id
		WHERE r.id = ? AND a.login_key = ? AND t.slug_key = ?`, d.repo, key(org), key(slug)))
	if err != nil || !ok {
		return t, false, err
	}
	grants, err := queryAll(d.ctx, d.q, scanOne[orgdomain.Permission], `WITH RECURSIVE up (id, parent_id) AS (
			SELECT id, parent_id FROM teams WHERE id = ? UNION ALL SELECT t.id, t.parent_id FROM teams t JOIN up ON t.id = up.parent_id)
		SELECT tr.permission FROM team_repos tr JOIN up ON up.id = tr.team_id WHERE tr.repo_id = ?`, t.ID, d.repo)
	for _, p := range grants {
		if p.AtLeast(t.Permission) {
			t.Permission = p
		}
	}
	return t, err == nil, err
}

// first is the first row of a query, false where it found none.
func first[T any](rows []T, err error) (T, bool, error) {
	if err != nil || len(rows) == 0 {
		var none T
		return none, false, err
	}
	return rows[0], true, nil
}

// CodeOwnersAsked are the owners the event with the sequence made the pull
// request ask, in the order it asked them (runCodeOwners).
func (r *Reader) CodeOwnersAsked(ctx context.Context, pull, seq int64) ([]prdomain.CodeOwner, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("code owners asked: %w", err)
	}
	return queryAll(ctx, db, func(r *sql.Rows) (prdomain.CodeOwner, error) {
		var (
			o       prdomain.CodeOwner
			request int64
		)
		return o, scanErr(r.Scan(&o.ID, &o.Name, &o.Team, &request))
	}, `SELECT a.id, a.login, 0, rr.id AS request FROM pull_review_requests rr JOIN actors a ON a.id = rr.user_id
			WHERE rr.pull_id = ?1 AND rr.as_code_owner AND rr.id BETWEEN ?2 AND ?3
		UNION ALL SELECT t.id, t.slug, 1, rr.id FROM pull_team_review_requests rr JOIN teams t ON t.id = rr.team_id
			WHERE rr.pull_id = ?1 AND rr.as_code_owner AND rr.id BETWEEN ?2 AND ?3
		ORDER BY request`, pull, ids.Child(seq, 1), ids.Child(seq, ids.ChildrenPerSequence-1))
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
