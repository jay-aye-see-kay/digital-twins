package orgdb

import (
	"database/sql"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// runOrgCounts recomputes every organisation's repository counts, by
// visibility, and its filled seats. Brute force: one statement over all
// organisations.
//
// filled_seats counts members and pending invitations: the lab's 3 members
// and charlie's pending invitation filled 4 (captured 2026-12-01). Whether an
// outside collaborator takes one is open (docs/domain.md, plan).
//
// collaborators (card 066) counts the users with a direct grant on any of its
// private repositories, members included (captured 2026-12-02, org-reads: 2,
// alpha's and bravo's grants on private-sandbox, then 3 once charlie accepted
// an invitation to private-collab; believed: GitHub's description calls it
// the collaborators on private repositories, and a pending invitation doesn't
// count, as no read fell between the invitation and its acceptance).
func runOrgCounts(tx statedb.Tx, _ write.Write) {
	tx.ExecAll(`UPDATE orgs SET
		public_repos = (SELECT COUNT(*) FROM repos WHERE owner_id = orgs.actor_id AND visibility = 'public'),
		private_repos = (SELECT COUNT(*) FROM repos WHERE owner_id = orgs.actor_id AND visibility = 'private'),
		filled_seats = (SELECT COUNT(*) FROM memberships WHERE org_id = orgs.actor_id AND state IN ('active', 'pending')),
		collaborators = (SELECT COUNT(DISTINCT c.user_id) FROM collaborations c JOIN repos r ON r.id = c.repo_id
			WHERE r.owner_id = orgs.actor_id AND r.visibility = 'private')`)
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
		org     int64
		perms   map[string]string
		all     bool
		repoSet map[int64]bool
	}
	// tokenGrant is an installation token's narrowing: perms and repos nil
	// when it wasn't narrowed to them.
	tokenGrant struct {
		id, inst int64
		perms    map[string]string
		repos    map[int64]bool
		// job says it is a GitHub Actions job's, of no installation.
		job bool
	}
	grants struct {
		base      map[int64]orgdomain.Permission // by org
		member    map[pair]bool                  // (org, user): active member
		owner     map[pair]bool                  // (org, user): active owner
		direct    map[pair]orgdomain.Permission  // (repo, user)
		installed map[pair]*install              // (org, app)
		byID      map[int64]*install             // installations by ID
		hooked    []tokenGrant                   // the installations of Apps with a webhook, by ID
		team      map[pair]orgdomain.Permission  // (repo, user): the best team grant (system_team.go)
	}
)

// runPermissions recomputes every user's and bot's effective permission on
// every repository, with orgdomain's rule (orgdomain.Access.Permission), and
// stores the ones that are at least read. Each live installation token has
// rows of its own too (tokenAccess), which a read made with the token joins
// instead of its bot's (AccessKey): the bot is one actor across its App's
// installations, but a token reaches one installation's repositories. Brute
// force: it computes every row from the tables, after each write of a type that
// can change one (writetypes), and writes only the ones that changed.
func runPermissions(tx statedb.Tx, _ write.Write) {
	repos := reposOf(tx.DB)
	acting := statedb.All(tx.DB, func(r *sql.Rows) (actingRow, error) {
		var x actingRow
		return x, r.Scan(&x.id, &x.isBot)
	}, `SELECT id, kind = 'Bot' FROM actors WHERE kind IN ('User', 'Bot') ORDER BY id`)
	g := loadGrants(tx)
	storePermissions(tx, g.permissions(repos, acting, slices.Concat(g.hooked, tokenGrants(tx.DB, `TRUE`))))
}

// addTokenAccess adds the rows of an installation token that a write made, whose ID that is.
// They are written with the token, and go with it (dropTokenAccess), so that the permissions
// system needn't run for either.
func addTokenAccess(tx statedb.Tx, id int64) {
	g := &grants{byID: map[int64]*install{}, installed: map[pair]*install{}}
	loadInstallations(tx, g)
	for _, x := range g.permissions(reposOf(tx.DB), nil, tokenGrants(tx.DB, `it.id = ?`, id)) {
		insertPermission(tx, x)
	}
}

// dropTokenAccess drops the rows of the installation tokens (it) that a condition holds for,
// which are good for nothing any more.
func dropTokenAccess(tx statedb.Tx, where string, arg any) {
	tx.ExecAll(`DELETE FROM repo_permissions WHERE actor_id IN (SELECT -it.id FROM installation_tokens it WHERE `+where+`)`, arg)
}

func reposOf(db statedb.DB) []repoRow {
	return statedb.All(db, func(r *sql.Rows) (repoRow, error) {
		var x repoRow
		return x, r.Scan(&x.id, &x.ownerID, &x.ownerIsOrg, &x.public)
	}, `SELECT r.id, r.owner_id, o.kind = 'Organization', r.visibility = 'public' FROM repos r JOIN actors o ON o.id = r.owner_id ORDER BY r.id`)
}

// permissionRow is a row of repo_permissions.
type permissionRow struct {
	actor, repo         int64
	permission, granted string
	rank                int
}

// permissions are the rows repo_permissions is to have of these on these repositories.
func (g *grants) permissions(repos []repoRow, acting []actingRow, tokens []tokenGrant) []permissionRow {
	var out []permissionRow
	for _, r := range repos {
		for _, a := range acting {
			acc := g.access(r, a)
			if p := acc.Permission(); p.AtLeast(orgdomain.Read) {
				out = append(out, permissionRow{actor: a.id, repo: r.id, permission: string(p), granted: string(acc.Granted()), rank: p.Rank()})
			}
		}
		// An installation token's own rows, and a hooked App's installation's,
		// under minus its ID (viewer_ids).
		for _, t := range tokens {
			if p := g.tokenAccess(r, t); p.AtLeast(orgdomain.Read) {
				out = append(out, permissionRow{actor: -t.id, repo: r.id, permission: string(p), granted: string(p), rank: p.Rank()})
			}
		}
	}
	return out
}

// storePermissions makes repo_permissions hold exactly the rows of want,
// writing only the ones that differ: few writes change any. The table has no
// rowid, so its rows lie in the order of their key however they came there. A
// row wanted twice fails on the key.
func storePermissions(tx statedb.Tx, want []permissionRow) {
	have := statedb.All(tx.DB, func(r *sql.Rows) (permissionRow, error) {
		var x permissionRow
		return x, r.Scan(&x.actor, &x.repo, &x.permission, &x.rank, &x.granted)
	}, `SELECT actor_id, repo_id, permission, rank, granted FROM repo_permissions ORDER BY actor_id, repo_id`)
	stale := make(map[permissionRow]bool, len(have))
	for _, x := range have {
		stale[x] = true
	}
	var missing []permissionRow
	for _, x := range want {
		if !stale[x] {
			missing = append(missing, x)
			continue
		}
		delete(stale, x)
	}
	for _, x := range have {
		if !stale[x] {
			continue
		}
		tx.Exec(`DELETE FROM repo_permissions WHERE actor_id = ? AND repo_id = ?`, x.actor, x.repo)
	}
	for _, x := range missing {
		insertPermission(tx, x)
	}
}

func insertPermission(tx statedb.Tx, x permissionRow) {
	tx.Exec(`INSERT INTO repo_permissions (actor_id, repo_id, permission, rank, granted) VALUES (?, ?, ?, ?, ?)`,
		x.actor, x.repo, x.permission, x.rank, x.granted)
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
	acc.Team = g.teamGrant(r.id, a.id)
	acc.Bot = orgdomain.None
	if a.isBot {
		if in := g.installed[org]; in != nil && (in.all || in.repoSet[r.id]) {
			acc.Bot = orgdomain.BotLevel(in.perms)
		}
	}
	return acc
}

// loadGrants reads the tables the permission rule depends on.
func loadGrants(tx statedb.Tx) *grants {
	g := &grants{
		base: map[int64]orgdomain.Permission{}, member: map[pair]bool{}, owner: map[pair]bool{},
		direct: map[pair]orgdomain.Permission{}, installed: map[pair]*install{}, byID: map[int64]*install{},
		team: map[pair]orgdomain.Permission{},
	}
	type orgBase struct {
		id   int64
		base string
	}
	bases := statedb.All(tx.DB, func(r *sql.Rows) (orgBase, error) {
		var x orgBase
		return x, r.Scan(&x.id, &x.base)
	}, `SELECT actor_id, base_permission FROM orgs`)
	for _, b := range bases {
		g.base[b.id] = orgdomain.Permission(b.base)
	}
	type memberRow struct {
		org, user int64
		role      string
	}
	members := statedb.All(tx.DB, func(r *sql.Rows) (memberRow, error) {
		var x memberRow
		return x, r.Scan(&x.org, &x.user, &x.role)
	}, `SELECT org_id, user_id, role FROM memberships WHERE state = 'active'`)
	for _, m := range members {
		g.member[pair{m.org, m.user}] = true
		g.owner[pair{m.org, m.user}] = orgdomain.Role(m.role) == orgdomain.RoleAdmin
	}
	type collabRow struct {
		repo, user int64
		perm       string
	}
	collabs := statedb.All(tx.DB, func(r *sql.Rows) (collabRow, error) {
		var x collabRow
		return x, r.Scan(&x.repo, &x.user, &x.perm)
	}, `SELECT repo_id, user_id, permission FROM collaborations`)
	for _, c := range collabs {
		g.direct[pair{c.repo, c.user}] = orgdomain.Permission(c.perm)
	}
	loadTeamGrants(tx, g)
	loadInstallations(tx, g)
	return g
}

func loadInstallations(tx statedb.Tx, g *grants) {
	type instRow struct {
		id, app, org int64
		selection    string
		hooked       bool
	}
	insts := statedb.All(tx.DB, func(r *sql.Rows) (instRow, error) {
		var x instRow
		return x, r.Scan(&x.id, &x.app, &x.org, &x.selection, &x.hooked)
	}, `SELECT id, app_id, org_id, selection, app_id IN (SELECT app_id FROM app_webhooks) FROM installations ORDER BY id`)
	byID := g.byID
	for _, i := range insts {
		in := &install{org: i.org, perms: map[string]string{}, repoSet: map[int64]bool{}, all: orgdomain.Selection(i.selection) == orgdomain.SelectionAll}
		byID[i.id] = in
		g.installed[pair{i.org, i.app}] = in // a bot has its App's ID
		if i.hooked {
			// What its webhook's payloads are read as (InstallationCredential):
			// a token that isn't narrowed.
			g.hooked = append(g.hooked, tokenGrant{id: i.id, inst: i.id})
		}
	}
	type permRow struct {
		inst        int64
		name, level string
	}
	perms := statedb.All(tx.DB, func(r *sql.Rows) (permRow, error) {
		var x permRow
		return x, r.Scan(&x.inst, &x.name, &x.level)
	}, `SELECT installation_id, name, level FROM installation_permissions`)
	for _, p := range perms {
		byID[p.inst].perms[p.name] = p.level
	}
	type instRepo struct{ inst, repo int64 }
	covered := statedb.All(tx.DB, func(r *sql.Rows) (instRepo, error) {
		var x instRepo
		return x, r.Scan(&x.inst, &x.repo)
	}, `SELECT installation_id, repo_id FROM installation_repos`)
	for _, c := range covered {
		byID[c.inst].repoSet[c.repo] = true
	}
}

// tokenGrants are the narrowings of the live installation tokens (it) that a condition holds
// for, by ID: not revoked, and of an installation still there, or of a job that isn't over.
func tokenGrants(db statedb.DB, where string, args ...any) []tokenGrant {
	of := ` FROM installation_tokens it WHERE (it.installation_id IN (SELECT id FROM installations) OR it.job_id IS NOT NULL AND it.ended = 0)
		AND NOT EXISTS (SELECT 1 FROM revoked_tokens rt WHERE rt.token = it.token) AND (` + where + `)`
	at := map[int64]*tokenGrant{}
	out := statedb.All(db, func(r *sql.Rows) (tokenGrant, error) {
		var x tokenGrant
		var perms, repos bool
		err := r.Scan(&x.id, &x.inst, &x.job, &perms, &repos)
		if perms {
			x.perms = map[string]string{}
		}
		if repos {
			x.repos = map[int64]bool{}
		}
		return x, err
	}, `SELECT it.id, COALESCE(it.installation_id, 0), it.job_id IS NOT NULL, it.permissions_told, it.repos_told`+of+` ORDER BY it.id`, args...)
	for i := range out {
		at[out[i].id] = &out[i]
	}
	statedb.All(db, func(r *sql.Rows) (any, error) {
		var id int64
		var name, level string
		err := r.Scan(&id, &name, &level)
		at[id].perms[name] = level
		return nil, err
	}, `SELECT t.id, p.name, p.level FROM installation_token_permissions p JOIN (SELECT it.id, it.token`+of+`) t ON t.token = p.token`, args...)
	statedb.All(db, func(r *sql.Rows) (any, error) {
		var id, repo int64
		err := r.Scan(&id, &repo)
		at[id].repos[repo] = true
		return nil, err
	}, `SELECT t.id, p.repo_id FROM installation_token_repos p JOIN (SELECT it.id, it.token`+of+`) t ON t.token = p.token`, args...)
	return out
}

// tokenAccess is an installation token's own permission on a repository
// (H2 and M1 of the security review): only its installation's
// organisation's repositories that the installation covers and the token
// was narrowed to, at the role its permissions as they hold now give
// (orgdomain.Capped, orgdomain.BotLevel). None for any other: a public one
// is read as anyone reads it, by RepoVisible.
func (g *grants) tokenAccess(r repoRow, t tokenGrant) orgdomain.Permission {
	if t.job {
		if !t.repos[r.id] {
			return orgdomain.None
		}
		return orgdomain.BotLevel(t.perms)
	}
	in := g.byID[t.inst]
	if in == nil || r.ownerID != in.org || (!in.all && !in.repoSet[r.id]) || (t.repos != nil && !t.repos[r.id]) {
		return orgdomain.None
	}
	perms := in.perms
	if t.perms != nil {
		perms = orgdomain.Capped(t.perms, in.perms)
	}
	return orgdomain.BotLevel(perms)
}
