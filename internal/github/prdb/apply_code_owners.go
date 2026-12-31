package prdb

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/codeowners"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Card 178: the reviews a pull request asks of the owners of the files it
// changes (docs/domain-branch-protection.md#codeowners), an effect of opening
// it, of marking a draft ready, and of what moves its head, changes its base or
// opens it again (card 194).

// runCodeOwners is the code_owners system.
func runCodeOwners(tx statedb.Tx, w write.Write) {
	pulls := pullsAskingOwners(tx, w)
	asker := ownerAsker{tx: tx, write: w}
	for _, pull := range pulls {
		asker.ask(pull)
	}
}

// pullsAskingOwners are the pull requests, by their numbers, whose owners the
// write may ask: open ones that aren't drafts, opened, marked ready, given a new
// base, opened again, or whose head the write moved.
func pullsAskingOwners(tx statedb.Tx, w write.Write) []int64 {
	const open = `SELECT id FROM pulls WHERE NOT is_draft AND ` + pullIsOpen + ` AND `
	named := func(id int64) []int64 { return statedb.All(tx.DB, statedb.Column[int64], open+`id = ?`, id) }
	switch p := w.Payload.(type) {
	case prdomain.PROpened:
		return named(w.Seq)
	case prdomain.PRReadyForReview:
		return named(pullIDOf(tx, p.Repo, p.Number))
	case prdomain.PRReopened:
		return named(pullIDOf(tx, p.Repo, p.Number))
	case prdomain.PREdited:
		if p.Base == nil {
			return nil
		}
		return named(pullIDOf(tx, p.Repo, p.Number))
	}
	id, branch, ok := landedOn(tx, w)
	if !ok {
		return nil
	}
	return statedb.All(tx.DB, statedb.Column[int64], open+`head_repo_id = ? AND head_branch = ? AND NOT head_deleted ORDER BY repo_id, number`, id, branch)
}

// ownerAsker asks the owners one write brings in, of every pull request it
// does. requests is how many it has made: they are the write's children, in
// order.
type ownerAsker struct {
	eventWriter

	requests int
}

func (a *ownerAsker) ask(pull int64) {
	pr := mergingPullBy(a.tx, `p.id = ?`, pull)
	owners := ownersToAsk(a.tx, pr)
	if len(owners) == 0 {
		return
	}
	issue := statedb.One[int64](a.tx.DB, `SELECT id FROM issues WHERE pull_id = ?`, pull)
	for _, o := range owners {
		row := issueEventRow{issueID: issue, kind: evReviewRequested}
		insert := `INSERT INTO pull_review_requests (pull_id, user_id, id, as_code_owner) VALUES (?, ?, ?, 1)`
		if o.Team {
			row.ref = o.ID
			insert = `INSERT INTO pull_team_review_requests (pull_id, team_id, id, as_code_owner) VALUES (?, ?, ?, 1)`
		} else {
			row.user = o.ID
			subscribeIssue(a.tx, issue, o.ID, a.write)
		}
		a.requests++
		a.tx.Exec(insert, pull, o.ID, ids.Child(a.write.Seq, a.requests))
		a.tx.ExecAll(`INSERT INTO pull_owners_asked (pull_id, owner_id, team) VALUES (?, ?, ?)`, pull, o.ID, b2i(o.Team))
		a.add(row)
	}
}

// ownersToAsk are the owners that a pull request asks as it is now. Its check, or that of what
// moved its head, has refused whatever of this isn't known.
func ownersToAsk(tx statedb.Tx, pr mergingPull) []prdomain.CodeOwner {
	paths := changedPaths(tx.DB, pr.id)
	return statedb.Must(ownersOf(tx.DB, pr, paths))
}

// ownersOf are the owners whom a pull request that changes these paths asks to review it, by the
// file at its base's tip: who aren't asked, never were as owners, whether or not somebody withdrew
// that, and haven't reviewed it, before they owned a file too (B19). It refuses by name where who
// owns one isn't known. A pull request about to be opened has no ID, and has asked nobody.
func ownersOf(db statedb.DB, pr mergingPull, paths []string) ([]prdomain.CodeOwner, error) {
	owners, err := codeOwnersOf(db, pr.repoID, pr.base)
	if err != nil || owners == nil {
		return nil, err
	}
	type asked struct {
		id   int64
		team bool
	}
	already := statedb.All(db, func(r *sql.Rows) (a asked, err error) { return a, r.Scan(&a.id, &a.team) },
		`SELECT owner_id, team FROM pull_owners_asked WHERE pull_id = ?1
		UNION SELECT user_id, 0 FROM pull_review_requests WHERE pull_id = ?1
		UNION SELECT author_id, 0 FROM reviews WHERE pull_id = ?1 AND submitted_seq IS NOT NULL
		UNION SELECT team_id, 1 FROM pull_team_review_requests WHERE pull_id = ?1`, pr.id)
	return owners.ToAsk(paths, pr.author, func(o prdomain.CodeOwner) bool { return slices.Contains(already, asked{o.ID, o.Team}) })
}

// changedPaths are the paths whose owners a pull request's files have, a renamed
// file's old one among them (prdomain.ChangedPaths).
func changedPaths(q statedb.DB, pull int64) []string {
	return statedb.All(q, statedb.Column[string], `SELECT path FROM pull_files WHERE pull_id = ?1
		UNION SELECT previous_path FROM pull_files WHERE pull_id = ?1 AND previous_path <> ''`, pull)
}

// codeOwnersOf reads the CODEOWNERS file at the tip of a branch: nil where it
// owns nothing (prdomain.LoadCodeOwners).
func codeOwnersOf(q statedb.DB, repo int64, branch string) (*prdomain.CodeOwners, error) {
	tip := &gitmodel.Commit{Files: map[string]string{}, Modes: map[string]gitmodel.Mode{}}
	places := codeowners.Paths()
	files := statedb.All(q, func(r *sql.Rows) ([3]string, error) {
		var f [3]string
		return f, r.Scan(&f[0], &f[1], &f[2])
	}, `SELECT f.path, b.content, f.mode FROM git_branches g JOIN git_files f ON f.repo_id = g.repo_id AND f.sha = g.tip_sha
		JOIN git_blobs b ON b.sha = f.blob_sha
		WHERE g.repo_id = ? AND g.name = ? AND f.path IN (?, ?, ?)`, repo, branch, places[0], places[1], places[2])
	if len(files) == 0 {
		return nil, nil //nolint:nilnil // no file, no owners
	}
	for _, f := range files {
		tip.Files[f[0]] = f[1]
		if m := gitmodel.Mode(f[2]); m != gitmodel.ModeFile {
			tip.Modes[f[0]] = m
		}
	}
	return prdomain.LoadCodeOwners(ownedRepo(q, repo), tip, ownerDirectory{q, repo})
}

// ownedRepo is what the plan's rule reads of a repository (prdomain.CheckPlan).
func ownedRepo(db statedb.DB, repo int64) orgdomain.RepoInfo {
	info := orgdomain.RepoInfo{ID: repo}
	db.Row(`SELECT a.login || '/' || r.name, r.visibility = 'private', o.actor_id IS NOT NULL, COALESCE(o.plan_name, '')
		FROM repos r JOIN actors a ON a.id = r.owner_id LEFT JOIN orgs o ON o.actor_id = r.owner_id WHERE r.id = ?`, []any{repo},
		&info.FullName, &info.Private, &info.OwnerIsOrg, &info.Plan)
	return info
}

// ownerDirectory is the state's tables as a prdomain.OwnerDirectory for
// one repository.
type ownerDirectory struct {
	db   statedb.DB
	repo int64
}

// OwnerByLogin implements prdomain.OwnerDirectory.
func (d ownerDirectory) OwnerByLogin(login string) (orgdomain.OwnerUser, bool) {
	return d.user(`a.login_key = ?2`, key(login))
}

// OwnerByEmail implements prdomain.OwnerDirectory.
func (d ownerDirectory) OwnerByEmail(email string) (orgdomain.OwnerUser, bool) {
	return d.user(`a.id IN (SELECT user_id FROM emails WHERE email_key = ?2 AND verified)`, key(email))
}

func (d ownerDirectory) user(where, arg string) (u orgdomain.OwnerUser, ok bool) {
	ok = d.db.Get(`SELECT a.id, a.login, COALESCE(rp.permission, 'none') FROM actors a
		LEFT JOIN repo_permissions rp ON rp.actor_id = a.id AND rp.repo_id = ?1
		WHERE a.kind = 'User' AND `+where+` ORDER BY a.id LIMIT 1`, []any{d.repo, arg}, &u.ID, &u.Login, &u.Permission)
	return u, ok
}

// OwnerTeam implements prdomain.OwnerDirectory.
func (d ownerDirectory) OwnerTeam(org, slug string) (t orgdomain.OwnerTeam, ok bool) {
	if ok = d.db.Get(`SELECT t.id, t.slug, t.privacy, t.review_enabled FROM teams t
		JOIN actors a ON a.id = t.org_id JOIN repos r ON r.owner_id = t.org_id
		WHERE r.id = ? AND a.login_key = ? AND t.slug_key = ?`, []any{d.repo, key(org), key(slug)}, &t.ID, &t.Slug, &t.Privacy, &t.Assigns); ok {
		t.Permission = teamRole(d.db, t.ID, d.repo)
	}
	return t, ok
}

// teamRole is the most that a team, or one above it, was given on a repository.
func teamRole(db statedb.DB, team, repo int64) orgdomain.Permission {
	most := orgdomain.None
	for _, p := range statedb.All(db, statedb.Column[orgdomain.Permission], `WITH RECURSIVE up (id, parent_id) AS (
			SELECT id, parent_id FROM teams WHERE id = ? UNION ALL SELECT t.id, t.parent_id FROM teams t JOIN up ON t.id = up.parent_id)
		SELECT tr.permission FROM team_repos tr JOIN up ON up.id = tr.team_id WHERE tr.repo_id = ?`, team, repo) {
		if p.AtLeast(most) {
			most = p
		}
	}
	return most
}

// OwnersAsked are the owners a write made pull requests ask, by the pull
// request's ID, each's in the order it asked them (runCodeOwners).
func (r *Reader) OwnersAsked(ctx context.Context, seq int64) map[int64][]prdomain.CodeOwner {
	db := r.p.Read(ctx)
	type request struct {
		pull, id int64
		owner    prdomain.CodeOwner
	}
	rows := statedb.All(db, func(r *sql.Rows) (request, error) {
		var q request
		return q, r.Scan(&q.pull, &q.owner.ID, &q.owner.Name, &q.owner.Team, &q.id)
	}, `SELECT rr.pull_id, a.id, a.login, 0, rr.id AS request FROM pull_review_requests rr JOIN actors a ON a.id = rr.user_id
			WHERE rr.as_code_owner AND rr.id BETWEEN ?1 AND ?2
		UNION ALL SELECT rr.pull_id, t.id, t.slug, 1, rr.id FROM pull_team_review_requests rr JOIN teams t ON t.id = rr.team_id
			WHERE rr.as_code_owner AND rr.id BETWEEN ?1 AND ?2
		ORDER BY request`, ids.Child(seq, 1), ids.Child(seq, ids.ChildrenPerSequence-1))
	out := map[int64][]prdomain.CodeOwner{}
	for _, q := range rows {
		out[q.pull] = append(out[q.pull], q.owner)
	}
	return out
}

// CodeOwners reads the CODEOWNERS file of a commit of the repository against
// who there is now: nil where the file owns nothing, and
// prdomain.ErrOwnersUnmodelled where that isn't known. The caller has checked
// that the viewer may read the repository's contents.
func (r *Reader) CodeOwners(ctx context.Context, repo int64, commit *gitmodel.Commit) (*prdomain.CodeOwners, error) {
	db := r.p.Read(ctx)
	info := ownedRepo(db, repo)
	owners, err := prdomain.LoadCodeOwners(info, commit, ownerDirectory{db, repo})
	if err != nil {
		return nil, fmt.Errorf("code owners: %w", err)
	}
	return owners, nil
}
