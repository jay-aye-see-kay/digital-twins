package agreement

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// cast is who and what exists in the world, read from the event log over
// GET /_twin/events (so a world that changes is re-read), plus a name of each
// kind that doesn't exist, so "not found" is compared too.
type cast struct {
	users, orgs, repos []string
	// teams are "org/slug", every slug a team has had, with a missing one
	// (card 070).
	teams []string
	// pulls are "owner/name#number", with one missing number in a real
	// repository and one in a missing repository.
	pulls []string
	// issues are the plain issues, "owner/name#number" (card 089), a
	// transferred one at its new number too (card 092): the issue entities
	// compare them.
	issues []string
	// milestones are "owner/name#number", each milestone made (card 095), a
	// deleted one too: it reads as missing.
	milestones []string
	// checkRuns are "owner/name#id", one per creation event plus missing runs.
	checkRuns []string
	// checkSuites are "owner/name@ref#id", from fixture writes and Actions
	// suite events, even when the viewer cannot read the ref's runs.
	checkSuites []string
	// workflowRuns, jobs and workflows are GitHub Actions', "owner/name#id" (card 300):
	// each run and job made, and each workflow that a run named first, with one missing
	// of each.
	workflowRuns, jobs, workflows []string
	// rulesets are "owner/name#id", each ruleset made (card 231), a deleted one
	// too, which reads as missing, with one missing number.
	rulesets []string
	// deployments are "owner/name#id", each deployment made (card 370), with
	// one missing, and deploymentStatuses "owner/name#deployment/status".
	deployments, deploymentStatuses []string
	// environments are "owner/name#environment", each that was configured or
	// that a deployment named (card 375), with one missing.
	environments []string
	// releases are "owner/name#id", each release made (card 360), with one
	// missing, and releaseAssets "owner/name#release/asset".
	releases, releaseAssets []string
}

// missingCheckID is outside the IDs assigned by the agreement fixtures, a
// ruleset's too.
const (
	missingCheckID        = "999999999"
	missingCheckRun       = world.RepoAPI + "#" + missingCheckID
	checkRunInMissingRepo = missingRepo + "#" + missingCheckID
)

// missingPulls are pull requests that don't exist: a number past the last in
// a real repository, and one in a repository that doesn't exist.
var missingPulls = []string{world.RepoAPI + "#999", "acme/missing#1"}

// environment notes an environment that an event names, once whatever its case.
func (c *cast) environment(repo, name string) {
	s := repo + "#" + strings.ToLower(name)
	if name != "" && !slices.Contains(c.environments, s) {
		c.environments = append(c.environments, s)
	}
}

func readCast(e *env) cast { //nolint:funlen // a case for each kind of subject
	e.t.Helper()
	c := cast{users: []string{missingUser}, orgs: []string{missingOrg}, repos: []string{missingRepo},
		teams: []string{missingTeam}, pulls: append([]string{}, missingPulls...),
		checkRuns: []string{missingCheckRun, checkRunInMissingRepo}, checkSuites: e.checks.suiteSubjects(),
		workflowRuns: []string{missingCheckRun, checkRunInMissingRepo}, jobs: []string{missingCheckRun, checkRunInMissingRepo},
		workflows:   []string{missingCheckRun, checkRunInMissingRepo},
		rulesets:    []string{world.RepoAPI + "#" + missingCheckID},
		deployments: []string{missingCheckRun, checkRunInMissingRepo}, deploymentStatuses: []string{missingCheckRun + "/" + missingCheckID},
		environments: []string{world.RepoAPI + "#nowhere", missingRepo + "#nowhere"},
		releases:     []string{missingCheckRun, checkRunInMissingRepo}, releaseAssets: []string{missingCheckRun + "/" + missingCheckID}}
	named := map[string]bool{}     // the workflow files that have run
	numbers := map[string]int{}    // the last number of each repository: plain issues and pull requests share it
	milestones := map[string]int{} // the last milestone number of each repository
	for line := range strings.SplitSeq(e.control("GET", "/_twin/events", "").raw, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var ev struct {
			Seq     int64  `json:"seq"`
			Type    string `json:"type"`
			Actor   string `json:"actor"`
			Payload struct {
				Login string `json:"login"`
				Owner string `json:"owner"`
				Name  string `json:"name"`
				Repo  string `json:"repo"`
				Org   string `json:"org"` // a team's; Name is its (new) name
				To    string `json:"to"`  // a transferred issue's repository
				SHA   string `json:"sha"`
				Path  string `json:"path"` // a workflow's
				// Deployment is the deployment a status is of.
				Deployment int64 `json:"deployment"`
				// Release is the release an asset is of.
				Release int64 `json:"release"`
				// Environment is a deployment's, or a status's that renames it.
				Environment string `json:"environment"`
			} `json:"payload"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			e.t.Fatal(err)
		}
		switch ev.Type {
		case "user_created":
			c.users = append(c.users, ev.Payload.Login)
		case "org_created":
			c.orgs = append(c.orgs, ev.Payload.Login)
		case "repo_created", "repo_forked":
			c.repos = append(c.repos, ev.Payload.Owner+"/"+ev.Payload.Name)
		case "team_created", "team_changed":
			if p := ev.Payload; p.Name != "" {
				c.teams = append(c.teams, p.Org+"/"+orgdomain.TeamSlug(p.Name))
			}
		case "pr_opened":
			numbers[ev.Payload.Repo]++
			c.pulls = append(c.pulls, fmt.Sprintf("%s#%d", ev.Payload.Repo, numbers[ev.Payload.Repo]))
		case "issue_opened":
			numbers[ev.Payload.Repo]++
			c.issues = append(c.issues, fmt.Sprintf("%s#%d", ev.Payload.Repo, numbers[ev.Payload.Repo]))
		case "milestone_created":
			milestones[ev.Payload.Repo]++
			c.milestones = append(c.milestones, fmt.Sprintf("%s#%d", ev.Payload.Repo, milestones[ev.Payload.Repo]))
		case "release_created":
			c.releases = append(c.releases, fmt.Sprintf("%s#%d", ev.Payload.Repo, ev.Seq))
		case "release_asset_uploaded":
			c.releaseAssets = append(c.releaseAssets, fmt.Sprintf("%s#%d/%d", ev.Payload.Repo, ev.Payload.Release, ev.Seq))
		case "deployment_created":
			c.deployments = append(c.deployments, fmt.Sprintf("%s#%d", ev.Payload.Repo, ev.Seq))
			c.environment(ev.Payload.Repo, ev.Payload.Environment)
		case "deployment_status_created":
			c.deploymentStatuses = append(c.deploymentStatuses, fmt.Sprintf("%s#%d/%d", ev.Payload.Repo, ev.Payload.Deployment, ev.Seq))
			c.environment(ev.Payload.Repo, ev.Payload.Environment)
		case "environment_configured":
			c.environment(ev.Payload.Repo, ev.Payload.Name)
		case "check_run_created":
			c.checkRuns = append(c.checkRuns, fmt.Sprintf("%s#%d", ev.Payload.Repo, ids.Database(ev.Seq)))
			if orgdomain.IsActions(ev.Actor) {
				c.jobs = append(c.jobs, fmt.Sprintf("%s#%d", ev.Payload.Repo, ids.Database(ev.Seq)))
			}
		case "workflow_run_requested":
			c.workflowRuns = append(c.workflowRuns, fmt.Sprintf("%s#%d", ev.Payload.Repo, ids.Child(ev.Seq, 2)))
			if file := ev.Payload.Repo + "/" + ev.Payload.Path; !named[file] {
				named[file] = true
				c.workflows = append(c.workflows, fmt.Sprintf("%s#%d", ev.Payload.Repo, ids.Child(ev.Seq, 3)))
			}
			// A suite belongs to the triggering commit, even if its branch moves.
			c.checkSuites = append(c.checkSuites, fmt.Sprintf("%s@%s#%d", ev.Payload.Repo, ev.Payload.SHA, ids.Child(ev.Seq, 1)))
		case "repository_ruleset_created":
			c.rulesets = append(c.rulesets, fmt.Sprintf("%s#%d", ev.Payload.Repo, ids.Database(ev.Seq)))
		case "issue_transferred":
			numbers[ev.Payload.To]++
			c.issues = append(c.issues, fmt.Sprintf("%s#%d", ev.Payload.To, numbers[ev.Payload.To]))
		}
	}
	return c
}

// viewerNamed finds a base-world viewer by login.
func viewerNamed(login string) world.Viewer {
	for _, v := range world.Viewers() {
		if v.Login == login {
			return v
		}
	}
	panic("no such viewer " + login)
}

func isBot(v world.Viewer) bool { return v.Login == world.AppBot }

// A variant is one way of asking for the same list: REST's query and the
// matching GraphQL arguments (and a filter for what GraphQL can't ask).
type variant struct {
	name, rest, gql string
	gqlKeep         func(fact) bool
	// restOrder puts REST's rows in an order GraphQL has and REST doesn't.
	restOrder func(a, b fact) int
}

// anonymousMode says how a caller with no token is compared. GraphQL refuses
// such a caller outright (a 403 before the query is read), so the comparison
// has to be made against a stand-in.
type anonymousMode int

const (
	// The zero value compares REST for the anonymous caller with GraphQL for
	// a non-member: the world as the public sees it.
	_ anonymousMode = iota
	// mustAuthenticate expects REST to ask for credentials (401) and compares
	// nothing.
	mustAuthenticate
)

// entity is one kind of thing the APIs serve, and how to compare its reads.
type entity struct {
	name string
	// shard is the test package that compares it, whole (shards.go).
	shard shard
	// ops are the REST operations (optable) this compares.
	ops []string
	// nodeType and gqlCovers say which GraphQL fields it compares, besides the
	// roots of its columns, for the coverage check.
	nodeType  string
	gqlCovers []string
	columns   []column
	// restOnly says which REST keys have no GraphQL counterpart (globs).
	restOnly  []reasoned
	subjects  func(cast) []string
	variants  []variant
	viewers   func(world.Viewer) bool
	anonymous anonymousMode
	// rest is nil while the REST side is still to come: restPending names
	// the card that adds it, and until then the GraphQL side is checked alone
	// against its repository (checkGraphQLAlone).
	rest        func(c *client, v world.Viewer, subject string, vr variant) result
	restPending string
	graphql     func(c *client, v world.Viewer, subject string, vr variant) result
	// restWant is an independent REST outcome oracle. Without a GraphQL
	// reader, only this oracle, the reader's invariants and version agreement run.
	restWant func(c *client, v world.Viewer, subject string) outcome
	// restRaw keeps the reader's full rows for REST version and internal
	// invariants, projecting columns only for the cross-API comparison.
	restRaw bool
	// differences are this entity's declared differences. The global ones
	// (below) apply to every entity.
	differences []difference
}

// globalDifferences hold for every entity.
var globalDifferences = []difference{{
	reason: "REST asks an anonymous caller to authenticate (401) before it looks the thing up, where an authenticated non-member is told it is forbidden (403) or that it doesn't exist (404); the stand-in for anonymous on GraphQL is a non-member.",
	reconcile: func(x situation, rest, gql *result) bool {
		if x.viewer.Login != "" || rest.outcome != unauthenticated || (gql.outcome != forbidden && gql.outcome != notFound) {
			return false
		}
		rest.outcome = gql.outcome
		return true
	},
}}

// pageSizes are the page sizes every list is read with: one page, and a page
// per row, so the cursors and Link headers are exercised on every list.
var pageSizes = []int{100, 1}

// outcomeReport is what a run of an entity found.
type outcomeReport struct {
	fired    map[int]int
	restKeys map[string]bool
	compared int
}

// A part is one page size and one variant of an entity's comparison.
type part struct {
	size    int
	variant variant
	// verify is whether mise run verify compares it, for the cell recorder:
	// with -agreement.exhaustive, more is compared after a change.
	verify bool
	// checks is whether it is a part check compares after a change, if it
	// compares the state at all.
	checks bool
}

func (p part) same(q part) bool { return p.size == q.size && p.variant.name == q.variant.name }

// parts are what is compared of the entity: with all (the base world), every
// variant in every page size; otherwise (after each change) the first variant
// in pages of 100. The base world has compared every order, filter and page
// size, and a change is about what each viewer sees, which the first variant
// shows. Every variant on every step made the suite take minutes.
func (e entity) parts(all bool) []part {
	variants, sizes := e.variants, pageSizes
	if len(variants) == 0 {
		variants = []variant{{}}
	}
	if !all {
		variants, sizes = variants[:1], pageSizes[:1]
	}
	out := make([]part, 0, len(variants)*len(sizes))
	for _, size := range sizes {
		for _, vr := range variants {
			out = append(out, part{size: size, variant: vr})
		}
	}
	return out
}

// check compares the entity's parts over both APIs on one twin, for every
// viewer and subject, and fails on any difference that isn't declared
// (verdict). With -agreement.exhaustive (the
// mutation harness) every part is compared after a change too. inVerify
// says whether verify compares the twin's state at all (not after a thenOnly
// step), for the cell recorder. ch is the entity's read-trace records
// through a change test (traces.go), or nil for none.
func (e entity) check(t *testing.T, en *env, c cast, all bool, inVerify bool, ch *chain) {
	t.Helper()
	parts := e.parts(all || *exhaustive)
	verified, checked := e.parts(all), e.parts(false)
	reps := make([]outcomeReport, 0, len(parts))
	for _, p := range parts {
		p.verify = inVerify && slices.ContainsFunc(verified, p.same)
		p.checks = slices.ContainsFunc(checked, p.same)
		reps = append(reps, e.compare(t, en, c, p, ch))
	}
	e.verdictCell(t, reps, all)
}

// compare compares one part of the entity as every viewer and for every
// subject, failing on each difference that isn't declared, and reports what
// it found.
func (e entity) compare(t *testing.T, en *env, c cast, p part, ch *chain) outcomeReport {
	t.Helper()
	rep := outcomeReport{fired: map[int]int{}, restKeys: map[string]bool{}}
	cl := en.client(t, "", p.size)
	for _, v := range world.Viewers() {
		if e.viewers != nil && !e.viewers(v) {
			continue
		}
		for _, s := range e.subjects(c) {
			e.compareCell(t, cl, c, v, s, p, &rep, ch)
		}
	}
	return rep
}

// record compares the part check compares after a change (the first
// variant in pages of 100) as every viewer and for every subject, as
// compare does, and keeps what each cell asked in ch: the records the first
// change step's read traces are verified from (traces.go).
func (e entity) record(t *testing.T, en *env, c cast, ch *chain) {
	t.Helper()
	p := e.parts(false)[0]
	rep := outcomeReport{fired: map[int]int{}, restKeys: map[string]bool{}}
	cl := en.client(t, "", p.size)
	for _, v := range world.Viewers() {
		if e.viewers != nil && !e.viewers(v) {
			continue
		}
		for _, s := range e.subjects(c) {
			now := &cellTrace{}
			cl.cell = now
			e.compareOne(t, cl, c, v, s, p.variant, &rep)
			cl.cell = nil
			ch.records[cellID{viewer: v.Login, subject: s, variant: p.variant.name, size: p.size}] = now
		}
	}
}

// recordBeyond is record for the parts that only the exhaustive matrix compares
// after a change. The base world's own test has reported how each comes out
// here, so a failure is only noted, in a subtest named as a cell's is.
func (e entity) recordBeyond(t *testing.T, en *env, c cast, ch *chain) {
	t.Helper()
	checked := e.parts(false)
	for _, p := range e.parts(true) {
		if slices.ContainsFunc(checked, p.same) {
			continue
		}
		rep := outcomeReport{fired: map[int]int{}, restKeys: map[string]bool{}}
		cl := en.client(t, "", p.size)
		for _, v := range world.Viewers() {
			if e.viewers != nil && !e.viewers(v) {
				continue
			}
			for _, s := range e.subjects(c) {
				x := traced{ch: ch, beyond: true, id: cellID{viewer: v.Login, subject: s, variant: p.variant.name, size: p.size}}
				e.runCell(t, cl, c, v, s, p, &rep, x)
			}
		}
	}
}

// verdict fails if the parts compared nothing and, with requireUsed (the base
// world, where every part is compared), on a declared difference that never
// applied or a REST key nothing maps.
func (e entity) verdict(t *testing.T, reps []outcomeReport, requireUsed bool) {
	t.Helper()
	all := outcomeReport{fired: map[int]int{}, restKeys: map[string]bool{}}
	for _, r := range reps {
		all.compared += r.compared
		for i, n := range r.fired {
			all.fired[i] += n
		}
		maps.Copy(all.restKeys, r.restKeys)
	}
	if all.compared == 0 {
		t.Errorf("%s: nothing was compared", e.name)
	}
	if requireUsed {
		for i, d := range e.differences {
			if all.fired[i] == 0 && !d.optional {
				t.Errorf("%s: declared difference never applies, so remove it: %s", e.name, d.reason)
			}
		}
		e.checkRestKeys(t, all.restKeys)
	}
}

// label names a cell in a failure.
func (e entity) label(v world.Viewer, s string, vr variant) string {
	label := e.name + " as " + v.Kind + " (" + v.Login + ") of " + s
	if vr.name != "" {
		label += " [" + vr.name + "]"
	}
	return label
}

func (e entity) compareOne(t *testing.T, cl *client, c cast, v world.Viewer, s string, vr variant, rep *outcomeReport) {
	t.Helper()
	label := e.label(v, s, vr)
	if e.rest == nil {
		e.checkGraphQLAlone(t, cl, v, s, vr, label)
		rep.compared++
		return
	}
	rest := e.readREST(cl, v, s, vr, rep)
	if e.restWant != nil && e.graphql == nil {
		rep.compared++
		return
	}
	if v.Login == "" && e.anonymous == mustAuthenticate {
		if rest.outcome != unauthenticated {
			t.Errorf("%s: anonymous REST is %s, want unauthenticated", label, rest.outcome)
		}
		rep.compared++
		return
	}
	gv := v
	if v.Login == "" {
		gv = viewerNamed(world.Erin)
	}
	gql := e.graphql(cl, gv, s, vr)
	if vr.gqlKeep != nil {
		kept := []fact{}
		for _, f := range gql.rows {
			if vr.gqlKeep(f) {
				kept = append(kept, f)
			}
		}
		gql.rows = kept
	}
	x := situation{viewer: v, gqlViewer: gv, subject: s, cast: c, cl: cl}
	for i, d := range e.differences {
		if d.reconcile(x, &rest, &gql) {
			rep.fired[i]++
		}
	}
	for _, d := range globalDifferences {
		d.reconcile(x, &rest, &gql)
	}
	stripPrivate(rest.rows)
	stripPrivate(gql.rows)
	rep.compared++
	if d := diffResults(rest, gql); d != "" {
		t.Errorf("%s, page size %d: %s\n  REST    %s\n  GraphQL %s", label, cl.pageSize, d, trim(rest.detail), trim(gql.detail))
	}
}

// readREST validates independent REST outcomes and prepares the cross-API
// facts. compareVersions calls the original reader to keep the full rows.
func (e entity) readREST(cl *client, v world.Viewer, s string, vr variant, rep *outcomeReport) result {
	cl.t.Helper()
	rest := e.rest(cl, v, s, vr)
	for _, k := range rest.keys {
		rep.restKeys[k] = true
	}
	if e.restWant != nil {
		if rest.outcome == notImplemented {
			cl.t.Errorf("%s: REST isn't implemented: %s", e.label(v, s, vr), trim(rest.detail))
		} else if want := e.restWant(cl, v, s); rest.outcome != want {
			cl.t.Errorf("%s: REST %s, want %s based on repository access and fixture state\n  %s", e.label(v, s, vr), rest.outcome, want, trim(rest.detail))
		}
	}
	if e.restRaw {
		for i, row := range rest.rows {
			rest.rows[i] = restFact(e.columns, row)
		}
	}
	return rest
}

func trim(s string) string {
	if len(s) > 600 {
		return s[:600] + "..."
	}
	return s
}

// checkRestKeys fails if REST served a key the columns don't map and the
// entity doesn't declare REST-only.
func (e entity) checkRestKeys(t *testing.T, seen map[string]bool) {
	t.Helper()
	mapped := map[string]bool{}
	for _, r := range restRoots(e.columns) {
		mapped[r] = true
	}
	for k := range seen {
		if mapped[k] {
			continue
		}
		matched := false
		for _, r := range e.restOnly {
			if match(r.name, k) {
				matched = true
			}
		}
		if !matched {
			t.Errorf("%s: REST serves %q, which the comparison neither maps nor declares REST-only", e.name, k)
		}
	}
}

// stripPrivate removes the facts a column keeps for a difference or a filter
// to use (names starting "_"): they are not part of the comparison.
func stripPrivate(rows []fact) {
	for _, f := range rows {
		for k := range f {
			if strings.HasPrefix(k, "_") {
				delete(f, k)
			}
		}
	}
}

// checkGraphQLAlone is the check of an entity whose REST side is still to
// come: every column resolves (an unserved field is a failure, not a
// difference), and the thing is visible exactly when its repository is,
// except a pull request that doesn't exist.
func (e entity) checkGraphQLAlone(t *testing.T, cl *client, v world.Viewer, s string, vr variant, label string) {
	t.Helper()
	if v.Login == "" {
		v = viewerNamed(world.Erin) // GraphQL refuses an anonymous caller: the public's stand-in
	}
	repo, _, _ := strings.Cut(s, "#")
	want := gqlOne(cl, v, gqlRepoRoot(repo), []column{{name: "id", gql: "id"}}).outcome
	if want == answered && slices.Contains(missingPulls, s) {
		want = notFound
	}
	if got := e.graphql(cl, v, s, vr); got.outcome != want {
		t.Errorf("%s: GraphQL %s, want %s as for its repository (REST side: card %s)\n  %s", label, got.outcome, want, e.restPending, trim(got.detail))
	}
}
