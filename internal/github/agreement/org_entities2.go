package agreement

import (
	"cmp"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// dropFor removes the named facts from both sides' rows where when says so:
// a field one API doesn't have for this viewer.
func dropFor(reason string, when func(x situation, rest, gql *result) bool, names ...string) difference {
	return difference{reason: reason, reconcile: func(x situation, rest, gql *result) bool {
		if !when(x, rest, gql) {
			return false
		}
		fired := false
		for _, rows := range [][]fact{rest.rows, gql.rows} {
			for _, f := range rows {
				for _, n := range names {
					if _, ok := f[n]; ok {
						delete(f, n)
						fired = true
					}
				}
			}
		}
		return fired
	}}
}

// adminOrgScope: GraphQL refuses a field that needs admin:org to a token
// without it, before it resolves anything, so even for an organisation that
// doesn't exist (captured 2026-12-01, the scopes capture). REST checks no
// scope on these operations (captured: alpha's orgs/get answered), so what
// it says is moot: both read as the scope refusal.
var adminOrgScope = difference{
	reason: "GraphQL refuses a field needing admin:org to a token without it before running anything (INSUFFICIENT_SCOPES, captured); REST's answer to the same token is its usual one, so both read as the refusal. Only for a token without admin:org.",
	reconcile: func(x situation, rest, gql *result) bool {
		if x.hasScope("admin:org") || gql.outcome != scopeRefused {
			return false
		}
		*rest = result{outcome: scopeRefused, detail: rest.detail}
		return true
	},
}

// restHidesBelowPush: listing collaborators needs push. GitHub answers a
// reader of a private repository 404 (observed) where GraphQL says FORBIDDEN.
// The subject is the repository, or "repository|user".
var restHidesBelowPush = difference{
	reason: "REST answers a viewer below push on a private repository 404 (observed 2026-11-29 for a member with only base read, captured for an outside collaborator with read); GraphQL says FORBIDDEN, and the repository is still served. Only for a private repository the viewer can read, at a level below push.",
	reconcile: func(x situation, rest, gql *result) bool {
		repo, _, _ := strings.Cut(x.subject, "|")
		if a := x.access(repo); !a.private || a.level == "NONE" || !belowPush(a.level) {
			return false
		}
		if rest.outcome != notFound || gql.outcome != forbidden {
			return false
		}
		rest.outcome = forbidden
		return true
	},
}

func orgSettings() entity {
	cols := []column{
		{name: "two_factor_required", rest: "two_factor_requirement_enabled", gql: "requiresTwoFactorAuthentication"},
		{name: "members_can_fork_private_repositories", rest: "members_can_fork_private_repositories", gql: "membersCanForkPrivateRepositories"},
	}
	return entity{
		name: "organization settings", shard: shardOrg, ops: []string{"orgs/get"}, nodeType: "Organization", columns: cols,
		restOnly: []reasoned{{"*", "everything else is compared by the organization entity"}},
		subjects: orgs,
		rest:     func(c *client, v world.Viewer, s string, _ variant) result { return restOne(c, v, "/orgs/"+s, cols) },
		graphql:  func(c *client, v world.Viewer, s string, _ variant) result { return gqlOne(c, v, gqlOrg(s), cols) },
		differences: []difference{adminOrgScope, {
			reason: "GraphQL refuses the owner-only settings to everyone else (FORBIDDEN, which nulls the organisation, observed). REST gives a member `members_can_fork_private_repositories` and a null two-factor flag, and a non-member neither (observed); all of them read as FORBIDDEN here. Only for a viewer who isn't an owner, and with REST's fields as that viewer's tier has them.",
			reconcile: func(x situation, rest, gql *result) bool {
				role, ok := x.role(x.subject, x.viewer.Login)
				if !ok || role == roleOwner || gql.outcome != forbidden || rest.outcome != answered || len(rest.rows) != 1 {
					return false
				}
				r := rest.rows[0]
				twoFactor, hasTwoFactor := r["two_factor_required"]
				_, hasFork := r["members_can_fork_private_repositories"]
				if member := role == roleMember; hasTwoFactor != member || hasFork != member || twoFactor != nil {
					return false
				}
				*rest = result{outcome: forbidden, detail: rest.detail}
				return true
			},
		}},
	}
}

func orgPrivateRepos() entity {
	cols := []column{
		{name: "total_private_repos", rest: "total_private_repos", gql: "privateRepos:repositories(privacy: PRIVATE).totalCount"},
		{name: "web_commit_signoff_required", rest: "web_commit_signoff_required", gql: "webCommitSignoffRequired"},
		{name: "disk_usage", rest: "disk_usage", gql: "allRepos:repositories.totalDiskUsage"},
	}
	return entity{
		name: "organization private repositories", shard: shardOrg, ops: []string{"orgs/get"}, nodeType: "Organization", columns: cols,
		restOnly: []reasoned{{"*", "everything else is compared by the organization entity"}}, subjects: orgs,
		rest:    func(c *client, v world.Viewer, s string, _ variant) result { return restOne(c, v, "/orgs/"+s, cols) },
		graphql: func(c *client, v world.Viewer, s string, _ variant) result { return gqlOne(c, v, gqlOrg(s), cols) },
		differences: []difference{dropFor(
			"REST serves the count of private repositories and web_commit_signoff_required to members only (observed); GraphQL always counts the ones the viewer can read, and gives every viewer the setting (believed). Compared where REST serves them: dropped only for a viewer who is no member, where REST has neither key.",
			func(x situation, rest, _ *result) bool {
				if x.isMember(x.subject) || rest.outcome != answered || len(rest.rows) != 1 {
					return false
				}
				_, served := rest.rows[0]["total_private_repos"]
				_, signoff := rest.rows[0]["web_commit_signoff_required"]
				return !served && !signoff
			}, "total_private_repos", "web_commit_signoff_required", "disk_usage"),
			dropFor(
				"REST's disk_usage is an owner's alone, null to a member (captured); GraphQL's totalDiskUsage adds up the repositories any viewer can read. Compared for an owner, who reads them all: dropped only for a member who isn't one, where REST's is null.",
				func(x situation, rest, _ *result) bool {
					role, _ := x.role(x.subject, x.viewer.Login)
					if role != roleMember || rest.outcome != answered || len(rest.rows) != 1 {
						return false
					}
					v, served := rest.rows[0]["disk_usage"]
					return served && v == nil
				}, "disk_usage"),
			{
				reason:   "REST's total_private_repos counts every private repository of the organisation (believed; GitHub's docs), including ones the viewer can't read once the base permission is below read; GraphQL counts what the viewer can read. Compared where they are equal, and not when a member who isn't an owner can read fewer.",
				optional: true,
				reconcile: func(x situation, rest, gql *result) bool {
					if role, _ := x.role(x.subject, x.viewer.Login); role != roleMember {
						return false
					}
					if rest.outcome != answered || gql.outcome != answered || len(rest.rows) != 1 || len(gql.rows) != 1 {
						return false
					}
					r, g := num(rest.rows[0]["total_private_repos"]), num(gql.rows[0]["total_private_repos"])
					if r <= g {
						return false
					}
					delete(rest.rows[0], "total_private_repos")
					delete(gql.rows[0], "total_private_repos")
					return true
				},
			}},
	}
}

func viewerMembership() entity {
	cols := []column{{name: "member", gql: "viewerIsAMember"}, {name: "admin", gql: "viewerCanAdminister"}}
	return entity{
		name: "viewer's membership", shard: shardOrg, ops: []string{"orgs/get-membership-for-authenticated-user"}, nodeType: "Organization",
		gqlCovers: []string{"Organization.viewerIsAMember", "Organization.viewerCanAdminister"}, columns: cols,
		subjects: orgs, anonymous: mustAuthenticate,
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			r := c.get(v, "/user/memberships/orgs/"+s)
			out := restOutcome(c.t, r)
			if out != answered {
				return result{outcome: out, detail: r.raw}
			}
			b := obj(r.body)
			active := b["state"] == "active"
			return result{outcome: answered, detail: r.raw, rows: []fact{{"member": active, "admin": active && b["role"] == "admin"}}}
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result { return gqlOne(c, v, gqlOrg(s), cols) },
		differences: []difference{
			{
				reason: "REST answers 404 for a viewer with no active membership of an organisation that exists; GraphQL says viewerIsAMember is false. (A pending invitee has a `pending` membership over REST, read as not a member.) Only for a viewer the owner's lists don't name as a member.",
				reconcile: func(x situation, rest, gql *result) bool {
					if _, exists := x.roles(x.subject); !exists || x.isMember(x.subject) {
						return false
					}
					if rest.outcome != notFound || gql.outcome != answered || gql.rows[0]["member"] != false {
						return false
					}
					*rest = result{outcome: answered, rows: []fact{{"member": false, "admin": false}}, detail: rest.detail}
					return true
				},
			},
			{
				reason: "An App's bot is no user: REST refuses it every /user route (403), GraphQL still reads the organisation as the bot. Only for the bot.",
				reconcile: func(x situation, rest, gql *result) bool {
					if !isBot(x.viewer) || rest.outcome != forbidden || gql.outcome == forbidden {
						return false
					}
					*gql = result{outcome: forbidden, detail: gql.detail}
					return true
				},
			},
		},
	}
}

func repository() entity {
	return entity{
		name: "repository", shard: shardOrg, ops: []string{"repos/get"}, nodeType: "Repository",
		gqlCovers: []string{"Query.repository"},
		columns:   repoDetailCols, restOnly: repoOnlyREST, subjects: repos,
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			return restOne(c, v, "/repos/"+s, repoDetailCols)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			return gqlOne(c, v, gqlRepoRoot(s), repoDetailCols)
		},
		differences: append(viewerPermissionDifferences(), mergeSettingsBelowPush, anonymousCloneToken, emptyRepoDefaultBranch),
	}
}

// topicsCols are a repository's topic names, in order (card 074): REST's
// GET /repos/{owner}/{repo}/topics against repositoryTopics, which is at
// most 20 long, so one page.
var topicsCols = []column{
	{name: "names", rest: "names", gql: "names:repositoryTopics(first: 20).nodes.topic.name"},
}

// repositoryTopics compares GET /repos/{owner}/{repo}/topics. Every
// repository body's topics are compared by the repository entities' topics
// column.
func repositoryTopics() entity {
	return entity{
		name: "repository topics", shard: shardOrg, ops: []string{"repos/get-all-topics"}, nodeType: "Repository",
		columns: topicsCols, subjects: repos,
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			return restOne(c, v, "/repos/"+s+"/topics", topicsCols)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			return gqlOne(c, v, gqlRepoRoot(s), topicsCols)
		},
	}
}

// emptyRepoDefaultBranch: an empty repository (one created without
// auto_init, which the base world has none of; the writes tests make one)
// has no default branch ref for GraphQL to point at, so defaultBranchRef is
// null (captured: new-repos 013, isEmpty true), where REST names the branch
// it will have. Only where GraphQL's is null and GraphQL says the repository
// is empty; optional, since the base world never shows it.
var emptyRepoDefaultBranch = optional(dropFor("an empty repository has no defaultBranchRef on GraphQL (captured: new-repos 013), where REST names the branch it will have. Only where GraphQL's is null and the repository is empty.",
	func(x situation, rest, gql *result) bool {
		if rest.outcome != answered || gql.outcome != answered {
			return false
		}
		for _, f := range gql.rows {
			if f["default_branch"] != nil {
				return false
			}
		}
		g := x.cl.graphql(x.gqlViewer, `{ `+gqlRepoRoot(x.subject)+` { isEmpty } }`)
		return obj(g.data["repository"])["isEmpty"] == true
	}, "default_branch"))

// optional marks a difference that needs a change to the base world to show.
func optional(d difference) difference {
	d.optional = true
	return d
}

// mergeSettings are the merge methods and the other merge settings, which
// REST shows only to a viewer with push: every one of them, and nothing
// else, is what mergeSettingsBelowPush may hide.
var mergeSettings = []string{
	"allow_merge_commit", "allow_squash_merge", "allow_rebase_merge",
	"allow_auto_merge", "delete_branch_on_merge", "allow_update_branch",
	"merge_commit_title", "merge_commit_message", "squash_merge_commit_title", "squash_merge_commit_message",
}

// anonymousCloneToken: REST gives an anonymous caller a null
// temp_clone_token (captured: sandbox-a), and the non-member who stands in
// for it on GraphQL the empty string of a public repository.
var anonymousCloneToken = dropFor("REST's temp_clone_token is null for an anonymous caller (captured); the non-member that stands in for it on GraphQL gets a public repository's \"\". Only for anonymous, and where REST's is null.",
	func(x situation, rest, _ *result) bool {
		if x.viewer.Login != "" || rest.outcome != answered {
			return false
		}
		for _, f := range rest.rows {
			if f["temp_clone_token"] != nil {
				return false
			}
		}
		return true
	}, "temp_clone_token")

// mergeSettingsBelowPush: REST shows a repository's merge settings only to a
// viewer with push (captured: charlie, with read, and anonymous got none of
// them on sandbox-a), and GraphQL to every reader (believed: gh's repo clone
// reads the merge methods, and works for anyone who can read the repository).
var mergeSettingsBelowPush = difference{
	reason: "REST shows the merge settings only to a viewer with push (captured); GraphQL to every reader (believed). Only for a viewer below push, and only when REST lacks all of them and nothing else.",
	reconcile: func(x situation, rest, gql *result) bool {
		if rest.outcome != answered || gql.outcome != answered || !belowPush(x.access(x.subject).level) {
			return false
		}
		return eachRow(rest, gql, func(r, g fact) bool {
			for _, k := range mergeSettings {
				if _, ok := r[k]; ok {
					return false
				}
			}
			for _, k := range mergeSettings {
				delete(g, k)
			}
			return true
		})
	},
}

// viewerPermissionDifferences are the two ways `permissions` and
// viewerPermission differ for a viewer.
func viewerPermissionDifferences() []difference {
	return []difference{
		dropFor("An App's bot has REST `permissions`, but GraphQL's viewerPermission is null for an App (the schema says so). Only for the bot, and where GraphQL's is null.",
			func(x situation, _, gql *result) bool {
				if !isBot(x.viewer) {
					return false
				}
				for _, f := range gql.rows {
					if f["permission"] != nil {
						return false
					}
				}
				return true
			}, "permission"),
		dropFor("An anonymous caller gets no `permissions` key over REST (observed); the non-member that stands in for it on GraphQL is READ. Only for anonymous, and where REST has no `permissions`.",
			func(x situation, rest, _ *result) bool {
				if x.viewer.Login != "" {
					return false
				}
				for _, f := range rest.rows {
					if _, ok := f["permission"]; ok {
						return false
					}
				}
				return true
			}, "permission", "can_administer"),
	}
}

func orgRepositories() entity {
	return entity{
		name: "organization repositories", shard: shardOrg, ops: []string{"repos/list-for-org"}, nodeType: "Repository",
		gqlCovers: []string{"Organization.repositories"},
		columns:   repoCols, restOnly: repoOnlyREST, subjects: orgs,
		variants: []variant{
			{name: "default order"},
			{name: "created asc", rest: "sort=created&direction=asc", gql: "orderBy: {field: CREATED_AT, direction: ASC}"},
			{name: "created desc", rest: "sort=created", gql: "orderBy: {field: CREATED_AT, direction: DESC}"},
			{name: "updated desc", rest: "sort=updated", gql: "orderBy: {field: UPDATED_AT, direction: DESC}"},
			{name: "pushed desc", rest: "sort=pushed", gql: "orderBy: {field: PUSHED_AT, direction: DESC}"},
			{name: "name asc", rest: "sort=full_name", gql: "orderBy: {field: NAME, direction: ASC}"},
			{name: "name desc", rest: "sort=full_name&direction=desc", gql: "orderBy: {field: NAME, direction: DESC}"},
			{name: "public", rest: "type=public", gql: "privacy: PUBLIC"},
			{name: "private", rest: "type=private", gql: "privacy: PRIVATE"},
			// REST has no such sort: GraphQL's order against the counts REST
			// shows (card 270).
			{name: "stars desc", gql: "orderBy: {field: STARGAZERS, direction: DESC}", restOrder: func(a, b fact) int { return byStars(b, a) }},
			{name: "stars asc", gql: "orderBy: {field: STARGAZERS, direction: ASC}", restOrder: byStars},
		},
		rest: func(c *client, v world.Viewer, s string, vr variant) result {
			out := restMany(c, v, "/orgs/"+s+"/repos?"+vr.rest, repoCols)
			if vr.restOrder != nil {
				slices.SortFunc(out.rows, vr.restOrder)
			}
			return out
		},
		graphql: func(c *client, v world.Viewer, s string, vr variant) result {
			return gqlMany(c, v, connection{gqlOrg(s), "repositories", vr.gql}, repoCols)
		},
		// An organisation's list gives an anonymous caller pull (captured:
		// org-users 581), as GraphQL's stand-in non-member has READ, so
		// only the bot's difference applies.
		differences: viewerPermissionDifferences()[:1],
	}
}

// byStars orders repositories by their stars, then by ID.
func byStars(a, b fact) int {
	return cmp.Or(cmp.Compare(num(a["stargazers_count"]), num(b["stargazers_count"])), cmp.Compare(num(a["id"]), num(b["id"])))
}

func repositoryForks() entity {
	return entity{
		name: "repository forks", shard: shardOrg, ops: []string{"repos/list-forks"}, nodeType: "Repository",
		gqlCovers: []string{"Repository.forks"},
		columns:   repoCols, restOnly: repoOnlyREST, subjects: repos,
		variants: []variant{
			{name: "newest", rest: "sort=newest", gql: "orderBy: {field: CREATED_AT, direction: DESC}"},
			{name: "oldest", rest: "sort=oldest", gql: "orderBy: {field: CREATED_AT, direction: ASC}"},
		},
		rest: func(c *client, v world.Viewer, s string, vr variant) result {
			return restMany(c, v, "/repos/"+s+"/forks?"+vr.rest, repoCols)
		},
		graphql: func(c *client, v world.Viewer, s string, vr variant) result {
			return gqlMany(c, v, connection{gqlRepoRoot(s), "forks", vr.gql}, repoCols)
		},
		// The base world has no forks: TestAgreementUnderChange forks one.
		differences: optionalAll(viewerPermissionDifferences()),
	}
}

// optionalAll marks differences that need a change to the base world to show.
func optionalAll(ds []difference) []difference {
	for i := range ds {
		ds[i].optional = true
	}
	return ds
}

func userRepositories() entity {
	return entity{
		name: "user repositories", shard: shardOrg, ops: []string{"repos/list-for-user"}, nodeType: "Repository", gqlCovers: []string{"User.repositories"},
		columns: repoCols, restOnly: repoOnlyREST, subjects: users,
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			return restMany(c, v, "/users/"+s+"/repos", repoCols)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			return gqlMany(c, v, connection{fmt.Sprintf("user(login: %q)", s), "repositories", // REST lists public repositories only (the docs: "public repositories for the specified user"),
				// the user's own, in full_name order.
				"privacy: PUBLIC, ownerAffiliations: OWNER, orderBy: {field: NAME, direction: ASC}"}, repoCols)
		},
		differences: viewerPermissionDifferences(),
	}
}

func members() entity {
	cols := append(append([]column{}, simpleUserCols...), column{name: "_role", gql: "edge.role"})
	isRole := func(r string) func(fact) bool { return func(f fact) bool { return f["_role"] == r } }
	return entity{
		name: "members", shard: shardOrg, ops: []string{"orgs/list-members"}, nodeType: "User", gqlCovers: []string{"Organization.membersWithRole"},
		columns: cols, restOnly: userOnlyREST, subjects: orgs,
		variants: []variant{
			{name: "all"},
			{name: "owners", rest: "role=admin", gqlKeep: isRole("ADMIN")},
			{name: "members", rest: "role=member", gqlKeep: isRole("MEMBER")},
		},
		rest: func(c *client, v world.Viewer, s string, vr variant) result {
			return restMany(c, v, "/orgs/"+s+"/members?"+vr.rest, cols)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			return gqlMany(c, v, connection{gqlOrg(s), "membersWithRole", ""}, cols)
		},
	}
}

func publicMembers() entity {
	return entity{
		name: "public members", shard: shardOrg, ops: []string{"orgs/list-public-members"}, columns: simpleUserCols, restOnly: userOnlyREST, subjects: orgs, nodeType: "User",
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			return restMany(c, v, "/orgs/"+s+"/public_members", simpleUserCols)
		},
		// GraphQL has no public-only list. A non-member's membersWithRole is
		// exactly that, whoever is asking.
		graphql: func(c *client, _ world.Viewer, s string, _ variant) result {
			return gqlMany(c, viewerNamed(world.Erin), connection{gqlOrg(s), "membersWithRole", ""}, simpleUserCols)
		},
	}
}

func memberCheck() entity {
	cols := []column{{name: "login", rest: "login", gql: "login"}}
	return entity{
		name: "member check", shard: shardOrg, ops: []string{"orgs/check-membership-for-user", "orgs/check-public-membership-for-user"}, nodeType: "User",
		columns: cols, restOnly: []reasoned{{"*", "the check has no body"}}, subjects: orgUserPairs,
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			org, user, _ := strings.Cut(s, "/")
			r := c.get(v, "/orgs/"+org+"/members/"+user)
			if r.status == http.StatusFound {
				// A viewer who can't see concealed members is sent to the
				// public check.
				r = c.get(v, "/orgs/"+org+"/public_members/"+user)
			}
			rows := []fact{}
			switch r.status {
			case http.StatusNoContent:
				rows = append(rows, fact{"login": user})
			case http.StatusNotFound:
			default:
				c.t.Fatalf("member check answered %d: %s", r.status, r.raw)
			}
			return result{outcome: answered, rows: rows, detail: strconv.Itoa(r.status)}
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			org, user, _ := strings.Cut(s, "/")
			res := gqlMany(c, v, connection{gqlOrg(org), "membersWithRole", ""}, cols)
			rows := []fact{}
			for _, f := range res.rows {
				if f["login"] == user {
					rows = append(rows, f)
				}
			}
			res.rows = rows
			return res
		},
		differences: []difference{{
			reason: "REST's membership check answers 404 whether the organisation is missing or the user isn't in it; GraphQL's organization(...) is NOT_FOUND for a missing one. Read as: not a member. Only for an organisation that doesn't exist.",
			reconcile: func(x situation, rest, gql *result) bool {
				if org, _, _ := strings.Cut(x.subject, "/"); org != missingOrg || len(rest.rows) != 0 || gql.outcome != notFound {
					return false
				}
				*gql = result{outcome: answered, rows: []fact{}, detail: gql.detail}
				return true
			},
		}},
	}
}

func pendingMembers() entity {
	cols := []column{{name: "login", rest: "login", gql: "login"}}
	return entity{
		name: "pending members", shard: shardOrg, ops: []string{"orgs/list-pending-invitations"}, nodeType: "User", gqlCovers: []string{"Organization.pendingMembers"},
		columns: cols, subjects: orgs,
		restOnly: []reasoned{
			{"id", "the invitation's ID; GraphQL lists the invited users"}, {"email", "invitation"}, {"role", "invitation"},
			{"created_at", "invitation"}, {"failed_at", "invitation"}, {"failed_reason", "invitation"}, {"inviter", "invitation"},
			{"team_count", "invitation"}, {"node_id", "the invitation's node ID"}, {"invitation_teams_url", "invitation"}, {"invitation_source", "invitation"},
		},
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			return restMany(c, v, "/orgs/"+s+"/invitations", cols)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			return gqlMany(c, v, connection{gqlOrg(s), "pendingMembers", ""}, cols)
		},
		differences: []difference{adminOrgScope},
	}
}

// collaboratorCols are a collaborator: an account and its level on the
// repository, read both from REST's role_name and from its `permissions`
// flags, which GraphQL's edge permission must match.
var collaboratorCols = append(append([]column{}, simpleUserCols...),
	column{name: "permission", rest: "role_name", gql: "edge.permission", restMap: upper},
	column{name: "permission_flags", rest: "permissions", gql: "edge.permission", restMap: level},
)

func collaborators() entity {
	return entity{
		name: "collaborators", shard: shardOrg, ops: []string{"repos/list-collaborators"}, nodeType: "User", gqlCovers: []string{"Repository.collaborators"},
		columns: collaboratorCols, restOnly: userOnlyREST, subjects: repos,
		variants: []variant{
			{name: "all"},
			{name: "direct", rest: "affiliation=direct", gql: "affiliation: DIRECT"},
			{name: "outside", rest: "affiliation=outside", gql: "affiliation: OUTSIDE"},
		},
		rest: func(c *client, v world.Viewer, s string, vr variant) result {
			return restMany(c, v, "/repos/"+s+"/collaborators?"+vr.rest, collaboratorCols)
		},
		graphql: func(c *client, v world.Viewer, s string, vr variant) result {
			return gqlMany(c, v, connection{gqlRepoRoot(s), "collaborators", vr.gql}, collaboratorCols)
		},
		differences: []difference{restHidesBelowPush},
	}
}

func outsideCollaborators() entity {
	return entity{
		name: "outside collaborators", shard: shardOrg, ops: []string{"orgs/list-outside-collaborators"}, nodeType: "User",
		columns: simpleUserCols, restOnly: userOnlyREST, subjects: orgs,
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			return restMany(c, v, "/orgs/"+s+"/outside_collaborators", simpleUserCols)
		},
		// GraphQL has no such list: it is the union, over the organisation's
		// repositories, of their OUTSIDE collaborators. Only an owner may ask.
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			admin := gqlOne(c, v, gqlOrg(s), []column{{name: "admin", gql: "viewerCanAdminister"}})
			if admin.outcome != answered || admin.rows[0]["admin"] != true {
				if admin.outcome == answered {
					admin = result{outcome: forbidden, detail: admin.detail}
				}
				return admin
			}
			names := gqlMany(c, v, connection{gqlOrg(s), "repositories", ""}, []column{{name: "full_name", gql: "nameWithOwner"}})
			seen := map[any]bool{}
			out := result{outcome: answered, rows: []fact{}, detail: names.detail}
			for _, n := range names.rows {
				res := gqlMany(c, v, connection{gqlRepoRoot(str(n["full_name"])), "collaborators", "affiliation: OUTSIDE"}, simpleUserCols)
				for _, f := range res.rows {
					if !seen[f["id"]] {
						seen[f["id"]] = true
						out.rows = append(out.rows, f)
					}
				}
			}
			slices.SortFunc(out.rows, func(a, b fact) int { return int(num(a["id"]) - num(b["id"])) })
			return out
		},
	}
}

func collaboratorPermission() entity {
	cols := []column{{name: "permission", rest: "role_name", gql: "edge.permission", restMap: upper}}
	return entity{
		name: "collaborator permission", shard: shardOrg, ops: []string{"repos/get-collaborator-permission-level"},
		columns: cols,
		restOnly: []reasoned{
			{"permission", "the legacy level (read, write, admin): role_name is compared"}, {"user", "the account, compared by collaborators"},
		},
		subjects: func(c cast) []string {
			out := make([]string, 0, len(c.repos)*len(c.users))
			for _, r := range c.repos {
				for _, u := range c.users {
					out = append(out, r+"|"+u)
				}
			}
			return out
		},
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			repo, user, _ := strings.Cut(s, "|")
			return restOne(c, v, "/repos/"+repo+"/collaborators/"+user+"/permission", cols)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			repo, user, _ := strings.Cut(s, "|")
			return gqlMany(c, v, connection{gqlRepoRoot(repo), "collaborators", fmt.Sprintf("login: %q", user)}, cols)
		},
		differences: []difference{
			restHidesBelowPush,
			{
				reason: "REST answers for any account that exists with its effective permission: READ on a public repository, or an empty role_name for none. GraphQL's collaborators(login:) lists collaborators only (public read isn't collaboration), so it is empty. Only for READ on a public repository, or none.",
				reconcile: func(x situation, rest, gql *result) bool {
					if rest.outcome != answered || gql.outcome != answered || len(gql.rows) != 0 || len(rest.rows) != 1 {
						return false
					}
					repo, _, _ := strings.Cut(x.subject, "|")
					switch rest.rows[0]["permission"] {
					case "":
					case "READ":
						if x.accessOf(viewerNamed(world.Owner), repo).private {
							return false
						}
					default:
						return false
					}
					rest.rows = []fact{}
					return true
				},
			},
			{
				reason: "REST 404s an account that doesn't exist; GraphQL's collaborators(login:) for it is simply empty. Only for the account that doesn't exist.",
				reconcile: func(x situation, rest, gql *result) bool {
					if _, user, _ := strings.Cut(x.subject, "|"); user != missingUser || rest.outcome != notFound || gql.outcome != answered {
						return false
					}
					*rest = result{outcome: answered, rows: []fact{}, detail: rest.detail}
					return true
				},
			},
		},
	}
}

func viewerOrganisations() entity {
	return entity{
		name: "viewer's organisations", shard: shardOrg, ops: []string{"orgs/list-for-authenticated-user"}, nodeType: "Organization", gqlCovers: []string{"User.organizations"},
		columns: orgSimpleCols, restOnly: orgSimpleOnlyREST, subjects: none, anonymous: mustAuthenticate,
		rest: func(c *client, v world.Viewer, _ string, _ variant) result {
			return restMany(c, v, "/user/orgs", orgSimpleCols)
		},
		graphql: func(c *client, v world.Viewer, _ string, _ variant) result {
			return gqlMany(c, v, connection{"viewer", "organizations", ""}, orgSimpleCols)
		},
	}
}

func viewerMemberships() entity {
	cols := []column{
		{name: "id", rest: "organization.id", gql: "databaseId"},
		{name: "login", rest: "organization.login", gql: "login"},
		{name: "_state", rest: "state"},
	}
	return entity{
		name: "viewer's memberships", shard: shardOrg, ops: []string{"orgs/list-memberships-for-authenticated-user"}, columns: cols, nodeType: "Organization",
		restOnly: []reasoned{{"url", "API URL"}, {"state", "compared"}, {"role", "REST-only here (see members)"}, {"direct_membership", "REST-only"},
			{"enterprise_teams_providing_indirect_membership", "REST-only"}, {"organization_url", "API URL"}, {"user", "the viewer"}},
		subjects: none, anonymous: mustAuthenticate,
		rest: func(c *client, v world.Viewer, _ string, _ variant) result {
			return restMany(c, v, "/user/memberships/orgs", cols)
		},
		graphql: func(c *client, v world.Viewer, _ string, _ variant) result {
			return gqlMany(c, v, connection{"viewer", "organizations", ""}, cols)
		},
		differences: []difference{{
			reason: "REST lists a pending invitation as a `pending` membership (observed); GraphQL's viewer.organizations lists active memberships only. Only for an organisation the viewer is invited to and not yet in.",
			reconcile: func(x situation, rest, _ *result) bool {
				kept := []fact{}
				for _, f := range rest.rows {
					if role, _ := x.role(str(f["login"]), x.viewer.Login); f["_state"] != "pending" || role != rolePending {
						kept = append(kept, f)
					}
				}
				fired := len(kept) != len(rest.rows)
				rest.rows = kept
				return fired
			},
		}},
	}
}

func installationRepositories() entity {
	return entity{
		name: "installation repositories", shard: shardOrg, ops: []string{"apps/list-repos-accessible-to-installation"}, nodeType: "Repository",
		columns: repoCols, restOnly: repoOnlyREST, subjects: acmeOnly,
		viewers: isBot,
		// GraphQL has no installation endpoint. An installation on every
		// repository of an organisation sees exactly what the bot sees there.
		rest: func(c *client, v world.Viewer, _ string, _ variant) result {
			return restList(c, v, "/installation/repositories", "repositories", repoCols)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			return gqlMany(c, v, connection{gqlOrg(s), "repositories", ""}, repoCols)
		},
		differences: viewerPermissionDifferences()[:1],
	}
}

func viewerRepositories() entity {
	return entity{
		// On /user/repos the listed user is the viewer, so REST's one
		// `affiliation` is both of GraphQL's: how the viewer relates to the
		// repositories and how the listed user does.
		name: "viewer repositories", shard: shardOrg, ops: []string{"repos/list-for-authenticated-user"}, nodeType: "Repository",
		gqlCovers: []string{"User.repositories"}, columns: repoCols, restOnly: repoOnlyREST, subjects: none, anonymous: mustAuthenticate,
		variants: []variant{
			{name: "owned and collaborated", rest: "affiliation=owner,collaborator", gql: "affiliations: [OWNER, COLLABORATOR], ownerAffiliations: [OWNER, COLLABORATOR]"},
			{name: "owned", rest: "affiliation=owner", gql: "affiliations: [OWNER], ownerAffiliations: [OWNER]"},
			{name: "everything", rest: "affiliation=owner,collaborator,organization_member", gql: "affiliations: [OWNER, COLLABORATOR, ORGANIZATION_MEMBER], ownerAffiliations: [OWNER, COLLABORATOR, ORGANIZATION_MEMBER]"},
		},
		rest: func(c *client, v world.Viewer, _ string, vr variant) result {
			return restMany(c, v, "/user/repos?sort=full_name&"+vr.rest, repoCols)
		},
		graphql: func(c *client, v world.Viewer, _ string, vr variant) result {
			return gqlMany(c, v, connection{"viewer", "repositories", vr.gql + ", orderBy: {field: NAME, direction: ASC}"}, repoCols)
		},
		differences: []difference{{
			reason: "REST's full_name order is by owner/name; GraphQL's NAME order is by repository name alone, so across owners they differ. Compared in full_name order. Only when GraphQL's rows are in name order.",
			reconcile: func(_ situation, _, gql *result) bool {
				if !slices.IsSortedFunc(gql.rows, func(a, b fact) int { return strings.Compare(str(a["name"]), str(b["name"])) }) {
					return false
				}
				before := show(gql.rows)
				slices.SortStableFunc(gql.rows, func(a, b fact) int { return strings.Compare(str(a["full_name"]), str(b["full_name"])) })
				return show(gql.rows) != before
			},
		}},
	}
}

func membershipRole() entity {
	cols := []column{{name: "login", rest: "user.login", gql: "login"}, {name: "role", rest: "role", gql: "edge.role", restMap: upper}}
	return entity{
		name: "membership role", shard: shardOrg, ops: []string{"orgs/get-membership-for-user"}, nodeType: "User", columns: cols,
		restOnly: []reasoned{{"url", "API URL"}, {"state", "read below"}, {"direct_membership", "REST-only"},
			{"enterprise_teams_providing_indirect_membership", "REST-only"}, {"organization_url", "API URL"}, {"organization", "the organisation"}, {"user", "mapped by login"}},
		subjects: orgUserPairs, anonymous: mustAuthenticate,
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			org, user, _ := strings.Cut(s, "/")
			res := restOne(c, v, "/orgs/"+org+"/memberships/"+user, cols)
			if res.outcome == answered && obj(obj(c.get(v, "/orgs/"+org+"/memberships/"+user).body))["state"] != "active" {
				res.rows = []fact{} // a pending invitation is not in membersWithRole
			}
			return res
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			org, user, _ := strings.Cut(s, "/")
			res := gqlMany(c, v, connection{gqlOrg(org), "membersWithRole", ""}, cols)
			rows := []fact{}
			for _, f := range res.rows {
				if f["login"] == user {
					rows = append(rows, f)
				}
			}
			res.rows = rows
			return res
		},
		differences: []difference{membershipNotFound, membershipRefused},
	}
}

// membershipNotFound: when REST 404s a membership that GraphQL just leaves
// out of the members it lists.
var membershipNotFound = difference{
	reason: "REST answers 404 for a missing organisation, for a user who doesn't exist, to a viewer who may read memberships (a member, the App with the members permission) for a user who isn't a member, and to a user for their own membership when they have none (believed; a pending invitee reads theirs, captured); GraphQL lists the members the viewer can see, so the user is just absent (and a missing organisation is NOT_FOUND). Only in those cases: anyone else is refused (403, below) for a user who exists.",
	reconcile: func(x situation, rest, gql *result) bool {
		org, user, _ := strings.Cut(x.subject, "/")
		roles, exists := x.roles(org)
		switch {
		case rest.outcome != notFound:
			return false
		case !exists:
			if gql.outcome != notFound {
				return false
			}
			*rest, *gql = result{outcome: answered, rows: []fact{}}, result{outcome: answered, rows: []fact{}}
			return true
		case gql.outcome != answered || len(gql.rows) != 0:
			return false
		case user == missingUser, (x.mayReadMemberships(org) || strings.EqualFold(user, x.viewer.Login)) && roles[user] != roleOwner && roles[user] != roleMember:
			*rest = result{outcome: answered, rows: []fact{}, detail: rest.detail}
			return true
		}
		return false
	},
}

// membershipRefused: REST refuses a non-member the membership of a user who
// exists.
var membershipRefused = difference{
	reason: "REST refuses the membership of a user who exists to a viewer who is no member of the organisation (403, observed); GraphQL still lists the public members to them. Only for such a viewer (not the App, which has the members permission) and another user: anyone may read their own (captured, card 065).",
	reconcile: func(x situation, rest, gql *result) bool {
		org, user, _ := strings.Cut(x.subject, "/")
		if _, exists := x.roles(org); !exists || x.mayReadMemberships(org) || user == missingUser || strings.EqualFold(user, x.viewer.Login) ||
			rest.outcome != forbidden || gql.outcome != answered {
			return false
		}
		*gql = result{outcome: forbidden, detail: gql.detail}
		return true
	},
}
