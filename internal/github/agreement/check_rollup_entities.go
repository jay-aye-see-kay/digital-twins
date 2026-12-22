package agreement

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const checkRollupMeta = `checkRunCount statusContextCount checkRunCountsByState { state count } statusContextCountsByState { state count }`

func checkRollupEntities() []entity {
	return []entity{
		{
			name: "commit check rollup", shard: shardChecks, subjects: checkRefs,
			gqlCovers: append([]string{"Commit.statusCheckRollup", "StatusCheckRollup.commit", "StatusCheckRollup.contexts", "StatusCheckRollup.state",
				"StatusCheckRollupContextConnection.checkRunCount", "StatusCheckRollupContextConnection.statusContextCount",
				"StatusCheckRollupContextConnection.checkRunCountsByState", "StatusCheckRollupContextConnection.statusContextCountsByState",
				"CheckRunStateCount.state", "CheckRunStateCount.count", "StatusContextStateCount.state", "StatusContextStateCount.count"},
				checkConnectionCovers("StatusCheckRollupContext")...),
			viewers: checkRollupViewer,
			rest:    restCheckRollup(false),
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				c.t.Helper()
				return gqlCheckRollup(c, v, checkCommitQuery(s, "statusCheckRollup"), "contexts", true)
			},
		},
		{
			name: "pull request check rollup", shard: shardChecks,
			subjects: func(cast) []string {
				// App and Actions checks, private, null rollup, missing PR.
				return []string{world.RepoAPI + "#3", actionsCheckPull, opsCheckPull, world.RepoAPI + "#1", missingPulls[0]}
			},
			gqlCovers: []string{"PullRequest.statusCheckRollup"}, viewers: checkRollupViewer,
			rest: restPullCheckRollup,
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				c.t.Helper()
				repo, n, _ := strings.Cut(s, "#")
				q := checkQuery{
					query: fmt.Sprintf(`{ %s { pullRequest(number: %s) { statusCheckRollup { %%s } } } }`, gqlRepoRoot(repo), n),
					path:  []string{"repository", "pullRequest", "statusCheckRollup"},
				}
				return gqlCheckRollup(c, v, q, "contexts", true)
			},
		},
		{
			name: "status combined contexts", shard: shardChecks, subjects: checkRefs,
			gqlCovers: []string{"Status.combinedContexts"}, viewers: checkRollupViewer,
			rest: restCheckRollup(true),
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				c.t.Helper()
				return gqlCheckRollup(c, v, checkCommitQuery(s, "status"), "combinedContexts", false)
			},
		},
	}
}

// The reader installation lacks checks:read. It cannot provide both REST
// inputs for a rollup oracle; the standalone checks entities still exercise
// its REST and GraphQL permissions. Anonymous uses the usual stand-in.
func checkRollupViewer(v world.Viewer) bool { return !isBot(v) }

func restPullCheckRollup(c *client, v world.Viewer, s string, vr variant) result {
	c.t.Helper()
	repo, n, _ := strings.Cut(s, "#")
	r := c.get(v, "/repos/"+repo+"/pulls/"+n)
	if out := restOutcome(c.t, r); out != answered {
		return result{outcome: out, detail: r.raw}
	}
	sha := str(obj(obj(r.body)["head"])["sha"])
	if !fullSHARE.MatchString(sha) {
		c.t.Fatalf("%s: REST pull has no head SHA: %s", s, r.raw)
	}
	return restCheckRollup(false)(c, v, repo+"@"+sha, vr)
}

// REST has no rollup resource. Its two latest-only lists independently
// supply the ordered contexts and counts. The combined status's state is
// deliberately not used: it ignores runs and folds ERROR into FAILURE.
func restCheckRollup(viaStatus bool) func(*client, world.Viewer, string, variant) result {
	return func(c *client, v world.Viewer, s string, _ variant) result {
		c.t.Helper()
		repo, ref, _ := strings.Cut(s, "@")
		sha, failed := restRev(c, v, repo, ref)
		if failed != nil {
			return *failed
		}
		statuses := restStatusContexts(c, v, repo+"@"+sha, variant{})
		if statuses.outcome != answered {
			return statuses
		}
		if viaStatus && len(statuses.rows) == 0 {
			return result{outcome: answered, detail: statuses.detail} // nothing under a null Status
		}
		runs := restCheckRunsForRef(c, v, s, variant{})
		if runs.outcome != answered {
			return runs
		}
		out := result{outcome: answered, detail: "statuses: " + trim(statuses.detail) + "\nruns: " + trim(runs.detail)}
		if len(runs.rows)+len(statuses.rows) == 0 {
			return out // null rollup, not an empty connection
		}
		for i, row := range runs.rows {
			runs.rows[i] = restFact(checkRunAgreementCols, row)
		}
		summary := restRollupSummary(statuses.rows, runs.rows)
		if !viaStatus {
			summary["sha"], summary["state"] = sha, rollupStateFromREST(statuses.rows, runs.rows)
		}
		out.rows = append(out.rows, summary)
		out.rows = append(out.rows, statuses.rows...)
		out.rows = append(out.rows, runs.rows...)
		return out
	}
}

func restRollupSummary(statuses, runs []fact) fact {
	statusStates, runStates := fact{}, fact{}
	for _, s := range statuses {
		bumpRollupCount(statusStates, str(s["state"]))
	}
	for _, r := range runs {
		state := str(r["status"])
		if state == "COMPLETED" {
			state = str(r["conclusion"])
		}
		bumpRollupCount(runStates, state)
	}
	return fact{"statusContextCount": float64(len(statuses)), "checkRunCount": float64(len(runs)),
		"statusContextCountsByState": statusStates, "checkRunCountsByState": runStates}
}

func bumpRollupCount(counts fact, state string) { counts[state] = num(counts[state]) + 1 }

// Believed rules from docs/domain-checks.md, not captured GitHub behavior.
// A deciding stale run or conflicting ERROR/FAILURE has no specified verdict.
func rollupStateFromREST(statuses, runs []fact) string {
	var failed, errored, pending, stale bool
	for _, s := range statuses {
		switch s["state"] {
		case "ERROR":
			errored = true
		case "FAILURE":
			failed = true
		case "PENDING":
			pending = true
		}
	}
	for _, r := range runs {
		if r["status"] != "COMPLETED" {
			pending = true
			continue
		}
		switch r["conclusion"] {
		case "FAILURE", "TIMED_OUT", "CANCELLED", "ACTION_REQUIRED", "STARTUP_FAILURE":
			failed = true
		case "STALE":
			stale = true
		}
	}
	switch {
	case errored && failed, stale && !failed:
		return string(notImplemented)
	case errored:
		return "ERROR"
	case failed:
		return "FAILURE"
	case pending:
		return "PENDING"
	default:
		return "SUCCESS"
	}
}

func gqlCheckRollup(c *client, v world.Viewer, q checkQuery, field string, withState bool) result {
	c.t.Helper()
	sel := "__typename ... on StatusContext { " + selection(statusContextCols, false) +
		" } ... on CheckRun { " + selection(checkRunAgreementCols, false) + " }"
	nodes, meta, out := gqlCheckPages(c, v, q, field, "", sel, checkRollupMeta, true)
	if meta == nil {
		return out
	}
	summary := fact{
		"checkRunCount": meta["checkRunCount"], "statusContextCount": meta["statusContextCount"],
		"checkRunCountsByState":      gqlRollupCounts(c, meta["checkRunCountsByState"]),
		"statusContextCountsByState": gqlRollupCounts(c, meta["statusContextCountsByState"]),
	}
	if withState {
		// State can be explicitly refused for an undecided context. Read it
		// separately, so a refusal cannot hide a mismatch in contexts/counts.
		commit, got := q.read(c, v, "commit { oid }", false)
		if got.outcome != answered {
			return got
		}
		summary["sha"] = obj(commit["commit"])["oid"]
		summary["state"] = gqlRollupState(c, v, q)
	}
	out.rows = append(out.rows, summary)
	for _, item := range nodes {
		n := obj(item)
		switch n["__typename"] {
		case "StatusContext":
			out.rows = append(out.rows, gqlFact(statusContextCols, n, nil))
		case "CheckRun":
			out.rows = append(out.rows, gqlFact(checkRunAgreementCols, n, nil))
		default:
			c.t.Fatalf("%s: unexpected rollup node: %v", field, n)
		}
	}
	return out
}

func gqlRollupState(c *client, v world.Viewer, q checkQuery) string {
	c.t.Helper()
	r := c.graphql(v, fmt.Sprintf(q.query, "state"))
	holder := r.data
	for _, key := range q.path {
		holder = obj(holder[key])
	}
	wantPath := make([]any, len(q.path)+1)
	for i, key := range q.path {
		wantPath[i] = key
	}
	wantPath[len(q.path)] = "state"
	if len(r.errors) == 1 && r.errors[0].Type == "NOT_IMPLEMENTED" && slices.Equal(r.errors[0].Path, wantPath) &&
		strings.Contains(r.errors[0].Message, "StatusCheckRollup.state:") {
		return string(notImplemented)
	}
	if gqlOutcome(c.t, r) != answered || str(holder["state"]) == "" {
		c.t.Fatalf("rollup state: %s", r.raw)
	}
	return str(holder["state"])
}

func gqlRollupCounts(c *client, counts any) fact {
	c.t.Helper()
	out := fact{}
	entries, ok := counts.([]any)
	if !ok {
		c.t.Fatalf("missing rollup counts array: %v", counts)
	}
	for _, value := range entries {
		entry := obj(value)
		state, count := str(entry["state"]), num(entry["count"])
		if _, repeated := out[state]; repeated || state == "" || count < 1 {
			c.t.Fatalf("invalid rollup count: %v (all counts %v)", value, counts)
		}
		out[state] = count
	}
	return out
}
