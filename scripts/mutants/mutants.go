package main

// A mutant is one deliberate bug in the twin: old replaced by new in file
// (from the repository's root), where old must occur exactly once. Each
// stands for a class of real bug (bug), the kind this project has had or
// could plausibly have: a field wrong for one viewer kind, wrong only after a
// change, wrong only on a later page, an order's tie-break, a count.
//
// class says where the bug is: rest and graphql are one API's rendering,
// proj-rest a projection read only REST uses, proj-shared one both APIs use
// (which agreement can't see when both APIs render it the same way), and
// adversarial a bug built to sit where a tier's selection is thin. The others
// are the realistic mutants the scores count.
//
// gap, when set, says why no agreement run can kill the mutant, the
// exhaustive matrix included: a known design gap (card 061 closes them). The
// gate fails when a listed mutant is killed (take it off the list) and when
// an unlisted one survives the exhaustive matrix (find out why).
type mutant struct {
	id, class, file, old, new string
	// bug is the class of real bug the mutant stands for, in a line.
	bug string
	gap string
	// shard, when set, is the shard of the agreement suite that catches the
	// mutant in every tier (the cheapest that does): the harness runs it alone,
	// and the other packages only if it no longer settles the mutant's scores.
	shard string
}

const (
	classREST        = "rest"
	classGraphQL     = "graphql"
	classProjREST    = "proj-rest"
	classProjShared  = "proj-shared"
	classAdversarial = "adversarial"
)

// The shards that settle mutants (internal/github/agreement/shards.go), the
// cheapest first.
const (
	shardTeams   = "teams"
	shardStars   = "stars"
	shardPull    = "pull"
	shardReviews = "reviews"
	shardOrg     = "org"
)

// The files the mutants change.
const (
	restRepo      = "internal/github/rest/rep_repo.go"
	restAccount   = "internal/github/rest/rep_account.go"
	restPR        = "internal/github/rest/rep_pr.go"
	restPage      = "internal/github/rest/page.go"
	restService   = "internal/github/rest/service.go"
	restRepos     = "internal/github/rest/service_repo.go"
	gqlConvert    = "internal/github/graphql/convert.go"
	gqlConvertPR  = "internal/github/graphql/convert_pr.go"
	gqlResolverPR = "internal/github/graphql/resolver_pr.go"
	gqlConnection = "internal/github/graphql/connection.go"
	projReadREST  = "internal/projection/orgproj/read_rest.go"
	projRead      = "internal/projection/orgproj/read.go"
	projPaginate  = "internal/projection/paginate.go"
)

// The design gaps no agreement run reaches (docs/agreement-scaling.md).
const (
	// Card 061 closed the others (declared differences conditioned on the
	// viewer, maintain and triage personas, every Link rel compared).
	gapSharedCode      = "projection code both APIs share: both are wrong the same way; killed outside agreement by orgproj's TestForksAreCountedAndKeepTheirSourcesVisibility (card 061)"
	gapAgreeingRefusal = "REST's 403 agrees with GraphQL's FORBIDDEN, so only the observed 404 rule shows it; killed outside agreement by rest's TestCollaborators, TestGhCLI and fidelity's TestReplay (before card 061 agreement caught it only because restHidesBelowPush went stale; backlog: required-differences)"
)

// mutants is the list, a table one mutant to an entry.
//
//nolint:funlen // a table
func mutants() []mutant {
	return []mutant{
		// REST renderings.
		{
			id: "rest-archived-false", class: classREST, shard: shardTeams, file: restRepo,
			old: `set("archived", r.Archived)`, new: `set("archived", false)`,
			bug: "a field hard-coded instead of read from the model, wrong only once a change sets it (card 055's mutant)",
		},
		{
			id: "rest-archived-readers", class: classREST, shard: shardTeams, file: restRepo,
			old: `set("archived", r.Archived)`, new: `set("archived", r.Archived && r.Permission.AtLeast(orgdomain.Write))`,
			bug: "a field gated by the wrong permission (copied from the merge settings), wrong for readers after a change",
		},
		{
			id: "rest-fork-false", class: classREST, shard: shardOrg, file: restRepo,
			old: `set("fork", r.Fork)`, new: `set("fork", false)`,
			bug: "a field hard-coded, wrong only for state one persona sees (alice's private fork)",
		},
		{
			id: "rest-merge-methods-admin", class: classREST, shard: shardOrg, file: restRepo,
			old: `if v != "" && r.Permission.AtLeast(orgdomain.Write) {`, new: `if v != "" && r.Permission.AtLeast(orgdomain.Admin) {`,
			bug: "a permission threshold one level too high: fields hidden from writers",
		},
		{
			id: "rest-permissions-maintain", class: classREST, shard: shardStars, file: restAccount,
			old: `set("maintain", p.AtLeast(orgdomain.Maintain))`, new: `set("maintain", p.AtLeast(orgdomain.Admin))`,
			bug: "a role mapped to the wrong level, for a role no persona holds",
		},
		{
			id: "rest-private-readers", class: classREST, shard: shardTeams, file: restRepo,
			old: `set("private", r.Private())`, new: `set("private", r.Private() && r.Permission != orgdomain.Read)`,
			bug: "a field that depends on the viewer when it shouldn't: wrong for one permission level",
		},
		{
			id: "rest-org-location", class: classREST, shard: shardOrg, file: restAccount,
			old: `set("location", optString(o.Location))`, new: `set("location", nil)`,
			bug: "a field dropped from a rendering, seen only once a change sets it",
		},
		{
			id: "rest-page-offset", class: classREST, shard: shardTeams, file: restPage,
			old: `offset = int((p.page - 1) * p.perPage)`, new: `offset = int((p.page-1)*p.perPage) - int(p.page/2)`,
			bug: "an off-by-one in offset pagination from page 2: a row repeats",
		},
		{
			id: "rest-link-last", class: classREST, shard: shardTeams, file: restPage,
			old: `add("last", last)`, new: `add("last", last+1)`,
			bug: "a pagination header off by one, in a part of the header the consumer under test doesn't follow",
		},
		{
			id: "rest-needs-push-readers", class: classREST, file: restService,
			old: `if r.Private() {`, new: `if r.Private() && r.Permission != "read" {`, // a literal: service.go doesn't import orgdomain
			bug: "the wrong refusal (403 for 404) for a viewer below a permission, leaking that a private repository exists",
			gap: gapAgreeingRefusal,
		},
		{
			id: "rest-pr-maintainer", class: classREST, shard: shardPull, file: restPR,
			old: `set("maintainer_can_modify", p.MaintainerCanModify)`, new: `set("maintainer_can_modify", false)`,
			bug: "a field hard-coded, true only on a cross-repository pull request one persona opens",
		},
		{
			id: "rest-review-association", class: classREST, shard: shardReviews, file: restPR,
			old: `set("author_association", string(r.AuthorAssociation))`,
			new: `set("author_association", strings.Replace(string(r.AuthorAssociation), "COLLABORATOR", "CONTRIBUTOR", 1))`,
			bug: "one value of an enum mapped wrong in one rendering",
		},
		{
			id: "rest-pr-updated", class: classREST, shard: shardPull, file: restPR,
			old: `set("updated_at", timestamp(p.UpdatedAt))`, new: `set("updated_at", timestamp(p.CreatedAt))`,
			bug: "the wrong timestamp rendered: a derived field read from its neighbour",
		},

		// GraphQL renderings.
		{
			id: "gql-archived-false", class: classGraphQL, shard: shardTeams, file: gqlConvert,
			old: `IsArchived: r.Archived`, new: `IsArchived: false`,
			bug: "a field hard-coded instead of read from the model, wrong only once a change sets it",
		},
		{
			id: "gql-archived-readers", class: classGraphQL, shard: shardTeams, file: gqlConvert,
			old: `IsArchived: r.Archived`, new: `IsArchived: r.Archived && r.Permission != orgdomain.Read`,
			bug: "a field that depends on the viewer when it shouldn't, wrong for readers after a change",
		},
		{
			id: "gql-fork-false", class: classGraphQL, shard: shardOrg, file: gqlConvert,
			old: `IsFork: r.Fork`, new: `IsFork: false`,
			bug: "a field hard-coded, wrong only for state one persona sees (alice's private fork)",
		},
		{
			id: "gql-permission-write-read", class: classGraphQL, shard: shardTeams, file: gqlConvert,
			old: `return model.RepositoryPermissionWrite, nil`, new: `return model.RepositoryPermissionRead, nil`,
			bug: "one value of an enum mapped to its neighbour",
		},
		{
			id: "gql-can-administer-write", class: classGraphQL, shard: shardTeams, file: gqlConvert,
			old: `ViewerCanAdminister: r.CanAdminister()`, new: `ViewerCanAdminister: r.Permission.AtLeast(orgdomain.Write)`,
			bug: "a permission threshold one level too low: a capability granted to writers",
		},
		{
			id: "gql-org-updated", class: classGraphQL, shard: shardOrg, file: gqlConvert,
			old: `CreatedAt: timestamp(o.CreatedAt), UpdatedAt: timestamp(o.UpdatedAt),`, new: `CreatedAt: timestamp(o.CreatedAt), UpdatedAt: timestamp(o.CreatedAt),`,
			bug: "the wrong timestamp rendered: a derived field read from its neighbour",
		},
		{
			id: "gql-cross-repo-private", class: classGraphQL, shard: shardPull, file: gqlConvertPR,
			old: `case p.IsCrossRepository:`, new: `case p.IsCrossRepository && !p.HeadRepository.Private():`,
			bug: "a relation resolved to the wrong object in a case only a private fork reaches",
		},
		{
			id: "gql-association", class: classGraphQL, shard: shardPull, file: gqlConvertPR,
			old: `return model.CommentAuthorAssociation(a) // the same strings, a type of their own`,
			new: "if a == \"COLLABORATOR\" {\n\t\treturn model.CommentAuthorAssociationContributor\n\t}\n\treturn model.CommentAuthorAssociation(a)",
			bug: "one value of an enum mapped wrong in one rendering",
		},
		{
			id: "gql-reactions-total-page", class: classGraphQL, shard: shardReviews, file: gqlResolverPR,
			old: `return &model.ReactionConnection{Nodes: nodes, Edges: edges, TotalCount: total, PageInfo: info, ViewerHasReacted: reacted}`,
			new: `return &model.ReactionConnection{Nodes: nodes, Edges: edges, TotalCount: len(nodes), PageInfo: info, ViewerHasReacted: reacted}`,
			bug: "a connection's totalCount counts the page, not the list",
		},
		{
			id: "gql-pageinfo-stop", class: classGraphQL, shard: shardTeams, file: gqlConnection,
			old: `HasNextPage: p.HasNext, HasPreviousPage`, new: `HasNextPage: p.HasNext && !p.HasPrevious, HasPreviousPage`,
			bug: "cursor pagination that stops early: hasNextPage false from page 2",
		},

		// Projection reads only REST uses.
		{
			id: "proj-viewer-repos-pending", class: classProjREST, shard: shardOrg, file: projReadREST,
			old: `AND vm.user_id = ` + "`+viewer+`" + ` AND vm.state = 'active')` + "`)", new: `AND vm.user_id = ` + "`+viewer+`" + `)` + "`)",
			bug: "a SQL filter that drops a state condition: a pending invitation counts as membership",
		},
		{
			id: "proj-check-member-pending", class: classProjREST, shard: shardOrg, file: projReadREST,
			old: "`m.org_id = ? AND m.user_id = ? AND m.state = 'active'`", new: "`m.org_id = ? AND m.user_id = ?`",
			bug: "a SQL filter that drops a state condition: a pending invitee is a member",
		},
		{
			id: "proj-installation-order", class: classProjREST, shard: shardOrg, file: projReadREST,
			old: `RepoQuery{Sort: SortID, Filter: f, Page: page}`, new: `RepoQuery{Sort: SortName, Filter: f, Page: page}`,
			bug: "a list in the wrong order",
		},
		{
			id: "proj-membership-self", class: classProjREST, shard: shardOrg, file: projReadREST,
			old: "if !sees && key(string(v)) != key(user) {\n\t\treturn Membership{}", new: "if !sees {\n\t\treturn Membership{}",
			bug: "a visibility rule that drops its exception: a pending invitee can't read their own membership (card 065 made the self-read the rule)",
		},

		// Shared projection code.
		{
			id: "proj-fork-count-public", class: classProjShared, file: projReadREST,
			old: "`SELECT count(*) FROM repos WHERE parent_id = ?`", new: "`SELECT count(*) FROM repos WHERE parent_id = ? AND visibility = 'public'`",
			bug: "a count with an extra filter, in a read both APIs use",
			gap: gapSharedCode,
		},
		{
			id: "proj-tiebreak-asc", class: classProjShared, shard: shardOrg, file: projPaginate,
			old: "for _, k := range slices.Concat(keys, []string{s.ID}) {\n\t\torderBy = append(orderBy, k+\" \"+dir)\n\t}",
			new: "for _, k := range slices.Clip(keys) {\n\t\torderBy = append(orderBy, k+\" \"+dir)\n\t}\n\torderBy = append(orderBy, s.ID+\" ASC\")",
			bug: "ties broken by ascending ID whatever the direction: keyset cursors skip or repeat tied rows, offsets don't",
		},
		{
			id: "proj-shared-private-fork", class: classProjShared, file: projRead,
			old: `func (r Repo) Private() bool { return r.Visibility != orgdomain.Public }`,
			new: `func (r Repo) Private() bool { return r.Visibility != orgdomain.Public && !r.Fork }`,
			bug: "a visibility rule wrong in the model both APIs render: a private fork reads as public (a control)",
			gap: gapSharedCode,
		},

		// Adversarial: a field wrong only for some viewers (not the owner) and
		// only after a change (the organisation has no location until "the
		// organisation's profile changes").
		{
			id: "adv-gql-location-members", class: classAdversarial, shard: shardOrg, file: gqlConvert,
			old: `Location: o.Location,`, new: `Location: func() *string {
			if o.ViewerIsMember {
				return o.Location
			}
			return nil
		}(),`,
			bug: "a field shown to members only, wrong for the other viewers after a change",
		},
		{
			id: "adv-rest-location-members", class: classAdversarial, shard: shardOrg, file: restAccount,
			old: `set("location", optString(o.Location))`, new: `set("location", func() any {
			if o.Member == nil {
				return nil
			}
			return optString(o.Location)
		}())`,
			bug: "a field shown to members only, wrong for the other viewers after a change",
		},
		// Adversarial: wrong in one variant only after a change, which
		// verify's slice (the first variant after each change) never compares.
		{
			id: "adv-rest-private-filter-archived", class: classAdversarial, file: restRepos,
			old: "case wordPrivate:\n\t\tf.Visibility = orgdomain.Private", new: "case wordPrivate:\n\t\tf.Visibility, f.IsArchived = orgdomain.Private, new(false)",
			bug: "a list filter wrong only in one variant and only once a change archives a repository",
		},
	}
}
