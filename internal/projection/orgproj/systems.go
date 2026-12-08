package orgproj

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// runOrgCounts recomputes every organisation's repository counts, by
// visibility, and its filled seats. Brute force: one statement over all
// organisations.
//
// filled_seats counts members and pending invitations: the lab's 3 members
// and charlie's pending invitation filled 4 (captured 2026-12-01). Whether an
// outside collaborator takes one is open (docs/domain.md, plan).
//
// collaborators (card 066) counts the outside collaborators of its
// repositories: users with a direct grant on one who aren't active members
// (captured 2026-12-02, org-reads: 2, then 3 once charlie accepted an
// invitation to private-collab; believed: a pending invitation doesn't
// count, as no read fell between the invitation and its acceptance).
func runOrgCounts(ctx context.Context, tx *sql.Tx, _ eventlog.Event) error {
	return exec(ctx, tx, `UPDATE orgs SET
		public_repos = (SELECT COUNT(*) FROM repos WHERE owner_id = orgs.actor_id AND visibility = 'public'),
		private_repos = (SELECT COUNT(*) FROM repos WHERE owner_id = orgs.actor_id AND visibility = 'private'),
		filled_seats = (SELECT COUNT(*) FROM memberships WHERE org_id = orgs.actor_id AND state IN ('active', 'pending')),
		collaborators = (SELECT COUNT(DISTINCT c.user_id) FROM collaborations c JOIN repos r ON r.id = c.repo_id
			WHERE r.owner_id = orgs.actor_id AND NOT EXISTS (SELECT 1 FROM memberships m
				WHERE m.org_id = orgs.actor_id AND m.user_id = c.user_id AND m.state = 'active'))`)
}

type (
	repoRow struct {
		id, ownerID int64
		ownerIsOrg  bool
		public      bool
	}
	actingRow struct {
		id    int64
		isBot bool
	}
	pair struct{ a, b int64 }

	install struct {
		perms   map[string]string
		all     bool
		repoSet map[int64]bool
	}
	grants struct {
		base      map[int64]orgdomain.Permission // by org
		member    map[pair]bool                  // (org, user): active member
		owner     map[pair]bool                  // (org, user): active owner
		direct    map[pair]orgdomain.Permission  // (repo, user)
		installed map[pair]*install              // (org, app)
	}
)

// runPermissions recomputes every user's and bot's effective permission on
// every repository, with orgdomain's rule (orgdomain.Access.Permission), and
// stores the ones that are at least read. Brute force: it rebuilds the whole
// table from the rows each tick, which is fine at test scale and means no
// event type can forget to update it.
func runPermissions(ctx context.Context, tx *sql.Tx, _ eventlog.Event) error {
	repos, err := queryAll(ctx, tx, func(r *sql.Rows) (repoRow, error) {
		var x repoRow
		var kind, vis string
		err := r.Scan(&x.id, &x.ownerID, &kind, &vis)
		x.ownerIsOrg, x.public = kind == "Organization", vis == string(orgdomain.Public)
		return x, scanErr(err)
	}, `SELECT r.id, r.owner_id, o.kind, r.visibility FROM repos r JOIN actors o ON o.id = r.owner_id ORDER BY r.id`)
	if err != nil {
		return err
	}
	acting, err := queryAll(ctx, tx, func(r *sql.Rows) (actingRow, error) {
		var x actingRow
		var kind string
		err := r.Scan(&x.id, &kind)
		x.isBot = kind == "Bot"
		return x, scanErr(err)
	}, `SELECT id, kind FROM actors WHERE kind IN ('User', 'Bot') ORDER BY id`)
	if err != nil {
		return err
	}
	g, err := loadGrants(ctx, tx)
	if err != nil {
		return err
	}
	if err := exec(ctx, tx, `DELETE FROM repo_permissions`); err != nil {
		return err
	}
	return insertPermissions(ctx, tx, g, repos, acting)
}

func insertPermissions(ctx context.Context, tx *sql.Tx, g *grants, repos []repoRow, acting []actingRow) (err error) {
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO repo_permissions (actor_id, repo_id, permission, rank) VALUES (?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	defer func() {
		if cerr := stmt.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("%w: close statement: %w", projection.ErrDatabase, cerr))
		}
	}()
	for _, r := range repos {
		for _, a := range acting {
			p := g.access(r, a).Permission()
			if !p.AtLeast(orgdomain.Read) {
				continue
			}
			if _, err := stmt.ExecContext(ctx, a.id, r.id, string(p), p.Rank()); err != nil {
				return fmt.Errorf("%w: %w", projection.ErrDatabase, err)
			}
		}
	}
	return nil
}

// access is what the rule reads about one actor and one repository.
func (g *grants) access(r repoRow, a actingRow) orgdomain.Access {
	acc := orgdomain.Access{Public: r.public, Direct: g.direct[pair{r.id, a.id}]}
	if acc.Direct == "" {
		acc.Direct = orgdomain.None
	}
	if !r.ownerIsOrg {
		acc.UserOwner = a.id == r.ownerID
		return acc
	}
	org := pair{r.ownerID, a.id}
	acc.OrgMember, acc.OrgOwner, acc.Base = g.member[org], g.owner[org], g.base[r.ownerID]
	acc.Bot = orgdomain.None
	if a.isBot {
		if in := g.installed[org]; in != nil && (in.all || in.repoSet[r.id]) {
			acc.Bot = orgdomain.BotLevel(in.perms)
		}
	}
	return acc
}

// loadGrants reads the tables the permission rule depends on.
func loadGrants(ctx context.Context, tx *sql.Tx) (*grants, error) {
	g := &grants{
		base: map[int64]orgdomain.Permission{}, member: map[pair]bool{}, owner: map[pair]bool{},
		direct: map[pair]orgdomain.Permission{}, installed: map[pair]*install{},
	}
	type orgBase struct {
		id   int64
		base string
	}
	bases, err := queryAll(ctx, tx, func(r *sql.Rows) (orgBase, error) {
		var x orgBase
		return x, scanErr(r.Scan(&x.id, &x.base))
	}, `SELECT actor_id, base_permission FROM orgs`)
	if err != nil {
		return nil, err
	}
	for _, b := range bases {
		g.base[b.id] = orgdomain.Permission(b.base)
	}
	type memberRow struct {
		org, user int64
		role      string
	}
	members, err := queryAll(ctx, tx, func(r *sql.Rows) (memberRow, error) {
		var x memberRow
		return x, scanErr(r.Scan(&x.org, &x.user, &x.role))
	}, `SELECT org_id, user_id, role FROM memberships WHERE state = 'active'`)
	if err != nil {
		return nil, err
	}
	for _, m := range members {
		g.member[pair{m.org, m.user}] = true
		g.owner[pair{m.org, m.user}] = orgdomain.Role(m.role) == orgdomain.RoleAdmin
	}
	type collabRow struct {
		repo, user int64
		perm       string
	}
	collabs, err := queryAll(ctx, tx, func(r *sql.Rows) (collabRow, error) {
		var x collabRow
		return x, scanErr(r.Scan(&x.repo, &x.user, &x.perm))
	}, `SELECT repo_id, user_id, permission FROM collaborations`)
	if err != nil {
		return nil, err
	}
	for _, c := range collabs {
		g.direct[pair{c.repo, c.user}] = orgdomain.Permission(c.perm)
	}
	return g, loadInstallations(ctx, tx, g)
}

func loadInstallations(ctx context.Context, tx *sql.Tx, g *grants) error {
	type instRow struct {
		id, app, org int64
		selection    string
	}
	insts, err := queryAll(ctx, tx, func(r *sql.Rows) (instRow, error) {
		var x instRow
		return x, scanErr(r.Scan(&x.id, &x.app, &x.org, &x.selection))
	}, `SELECT id, app_id, org_id, selection FROM installations`)
	if err != nil {
		return err
	}
	byID := map[int64]*install{}
	for _, i := range insts {
		in := &install{perms: map[string]string{}, repoSet: map[int64]bool{}, all: orgdomain.Selection(i.selection) == orgdomain.SelectionAll}
		byID[i.id] = in
		g.installed[pair{i.org, i.app}] = in // a bot has its App's ID
	}
	type permRow struct {
		inst        int64
		name, level string
	}
	perms, err := queryAll(ctx, tx, func(r *sql.Rows) (permRow, error) {
		var x permRow
		return x, scanErr(r.Scan(&x.inst, &x.name, &x.level))
	}, `SELECT installation_id, name, level FROM installation_permissions`)
	if err != nil {
		return err
	}
	for _, p := range perms {
		byID[p.inst].perms[p.name] = p.level
	}
	type instRepo struct{ inst, repo int64 }
	covered, err := queryAll(ctx, tx, func(r *sql.Rows) (instRepo, error) {
		var x instRepo
		return x, scanErr(r.Scan(&x.inst, &x.repo))
	}, `SELECT installation_id, repo_id FROM installation_repos`)
	if err != nil {
		return err
	}
	for _, c := range covered {
		byID[c.inst].repoSet[c.repo] = true
	}
	return nil
}
