package agreement

import (
	"maps"
	"net/http"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// A declared difference is real only under a condition: a viewer below
// push, a token without a scope, a user who isn't a member. One that fires
// on the output it explains (REST lacks the merge methods, so drop them)
// hides any bug that gives the same output, as two mutants did (card 061).
// So each difference checks its condition, and reads it from facts the
// comparison checks somewhere else, never from the fields it reconciles:
//
//   - the viewer's permission on a repository and its privacy, from REST's
//     GET /repos/{o}/{r} as the viewer, which the repository entity compares
//     with GraphQL's viewerPermission and isPrivate;
//   - who is in an organisation and how, from the owner's REST member and
//     invitation lists, which the members and pending members entities
//     compare with GraphQL's;
//   - what exists, from the cast: the names it makes up for "not found";
//   - the token's scopes, from the base world (world.Scopes).

// The names readCast adds of things that don't exist.
const (
	missingUser = "nobody"
	missingOrg  = "nobody-org"
	missingRepo = world.Org + "/missing"
	missingTeam = world.Org + "/no-such-team"
)

// A situation is what a difference may ask about the comparison it is
// reconciling: who the viewer is, what the subject is, and facts read from
// the twin as other entities compare them.
type situation struct {
	viewer world.Viewer
	// gqlViewer is who GraphQL was asked as: the viewer, or for anonymous
	// the non-member that stands in for it.
	gqlViewer world.Viewer
	subject   string
	cast      cast
	cl        *client
}

// access is what a viewer may do with a repository, as both APIs agree on
// it: the permission as GraphQL's RepositoryPermission ("NONE" for a
// repository the viewer can't see, or that doesn't exist), and whether it
// is private.
type access struct {
	level   string
	private bool
}

// permissionRank orders GraphQL's RepositoryPermission.
var permissionRank = map[string]int{"NONE": 0, "READ": 1, "TRIAGE": 2, "WRITE": 3, "MAINTAIN": 4, "ADMIN": 5}

// belowPush says whether a level is below write (push).
func belowPush(level string) bool { return permissionRank[level] < permissionRank["WRITE"] }

// access reads the viewer's access to a repository from REST's GET
// /repos/{o}/{r}: its `permissions` (compared with viewerPermission by the
// repository entity) and `private` (compared with isPrivate). An anonymous
// caller gets no `permissions` (observed) and can read only public
// repositories, so READ.
func (x situation) access(repo string) access { return x.accessOf(x.viewer, repo) }

func (x situation) accessOf(v world.Viewer, repo string) access {
	key := v.Login + " " + repo
	if f, ok := x.cl.facts.access[key]; ok {
		x.cl.cell.add(f.reqs...) // the cell depends on what the fact was read from (traces.go)
		return f.access
	}
	start := x.cl.cell.mark()
	a := access{level: "NONE"}
	if r := x.cl.get(v, "/repos/"+repo); r.status == http.StatusOK {
		b := obj(r.body)
		a.private = b["private"] == true
		a.level = "READ"
		// An installation token's flags are all false on every repository
		// it reads (captured: org-apps 010): it has permissions, not a
		// role, and the 200 says it reads.
		if l, ok := level(b["permissions"], b["permissions"] != nil); ok && l != "NONE" {
			a.level, _ = l.(string)
		}
	}
	if x.cl.facts.access == nil {
		x.cl.facts.access = map[string]accessFact{}
	}
	f := accessFact{access: a, reqs: x.cl.cell.since(start)}
	x.cl.facts.access[key] = f
	x.cl.cell.learnt().access[key] = f
	return a
}

// The ways a user can stand to an organisation, as its owner sees them.
const (
	roleOwner   = "admin"
	roleMember  = "member"
	rolePending = "pending"
	roleNone    = ""
)

// role is how a user stands to an organisation: owner, member, pending
// invitee or none. ok is false for an organisation that doesn't exist.
func (x situation) role(org, login string) (role string, ok bool) {
	roles, ok := x.roles(org)
	return roles[login], ok
}

// isMember says whether the viewer is an active member (an owner included).
func (x situation) isMember(org string) bool {
	r, _ := x.role(org, x.viewer.Login)
	return r == roleOwner || r == roleMember
}

// mayReadMemberships says whether the viewer may read others' memberships
// of an organisation: a member, or the base world's App, which is installed
// with the members permission (docs/base-world.md; believed: the matrix's
// "App, permitted" column).
func (x situation) mayReadMemberships(org string) bool {
	return x.isMember(org) || isBot(x.viewer)
}

// roles reads an organisation's members by role and its pending invitees
// over REST as the base world's owner (the members and pending members
// entities compare these lists with GraphQL's).
func (x situation) roles(org string) (map[string]string, bool) {
	if f, ok := x.cl.facts.roles[org]; ok {
		x.cl.cell.add(f.reqs...)
		return f.roles, f.roles != nil
	}
	start := x.cl.cell.mark()
	owner := viewerNamed(world.Owner)
	var roles map[string]string
	for _, l := range []struct{ path, role string }{
		{"/orgs/" + org + "/members?role=admin&per_page=100", roleOwner},
		{"/orgs/" + org + "/members?role=member&per_page=100", roleMember},
		{"/orgs/" + org + "/invitations?per_page=100", rolePending},
	} {
		r := x.cl.get(owner, l.path)
		if r.status != http.StatusOK {
			roles = nil
			break
		}
		if roles == nil {
			roles = map[string]string{}
		}
		for _, it := range list(r.body) {
			roles[str(obj(it)["login"])] = l.role
		}
	}
	if x.cl.facts.roles == nil {
		x.cl.facts.roles = map[string]rolesFact{}
	}
	f := rolesFact{roles: roles, reqs: x.cl.cell.since(start)}
	x.cl.facts.roles[org] = f
	x.cl.cell.learnt().roles[org] = f
	return roles, roles != nil
}

// hasScope says whether the token GraphQL was asked with has an OAuth
// scope. An App's installation token has none (it has permissions).
func (x situation) hasScope(scope string) bool {
	if isBot(x.gqlViewer) || x.gqlViewer.Token == "" {
		return false
	}
	return slices.Contains(world.Scopes(x.gqlViewer.Login), scope)
}

// isOrg says whether a name is an organisation in the log, as the cast
// has it, and records the question in the cell: a cell whose answer changes
// isn't skipped (traces.go).
func (x situation) isOrg(name string) bool {
	is := slices.Contains(x.cast.orgs, name)
	if c := x.cl.cell; c != nil {
		if c.orgs == nil {
			c.orgs = map[string]bool{}
		}
		c.orgs[name] = is
	}
	return is
}

// facts memoises what conditions read, for one client (one twin state),
// with the requests each was read from: a cell that reuses a fact depends
// on them as if it had asked them (traces.go).
type facts struct {
	access map[string]accessFact
	roles  map[string]rolesFact
}

// add takes in the facts that a cell whose record holds was the first to
// read: the cells after it reuse them, as they would if it had run.
func (f *facts) add(o facts) {
	if f.access == nil {
		f.access = map[string]accessFact{}
	}
	if f.roles == nil {
		f.roles = map[string]rolesFact{}
	}
	maps.Copy(f.access, o.access)
	maps.Copy(f.roles, o.roles)
}

type accessFact struct {
	access access
	reqs   []reqRecord
}

type rolesFact struct {
	roles map[string]string
	reqs  []reqRecord
}
