package graphql

import (
	"fmt"
	"testing"
)

// TestCommitHistory: a commit's history pages through every commit once,
// newest first from the commit, and filters by path and author.
func TestCommitHistory(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	_, last := twoCommits(t, f)
	history := func(args string) []string {
		r := f.ask("dana", fmt.Sprintf(`{ repository(owner: "acme", name: "api") { object(oid: %q) { ... on Commit { history(%s) { totalCount nodes { oid } } } } } }`, last, args))
		h := obj(obj(obj(obj(r.Data)["repository"])["object"])["history"])
		nodes := arr(h["nodes"])
		out := make([]string, 0, len(nodes))
		for _, n := range nodes {
			out = append(out, str(obj(n)["oid"]))
		}
		if total, _ := h["totalCount"].(float64); int(total) < len(out) {
			t.Errorf("history(%s): totalCount %v below %d nodes", args, h["totalCount"], len(out))
		}
		return out
	}
	all := history("first: 100")
	if len(all) < 2 || all[0] != last {
		t.Fatalf("history from %s: %v", last, all)
	}
	// Paged two at a time, the same commits.
	var paged []string
	after := ""
	for {
		cursor := ""
		if after != "" {
			cursor = fmt.Sprintf(", after: %q", after)
		}
		r := f.ask("dana", fmt.Sprintf(`{ repository(owner: "acme", name: "api") { object(oid: %q) { ... on Commit { history(first: 2%s) { nodes { oid } pageInfo { hasNextPage endCursor } } } } } }`, last, cursor))
		h := obj(obj(obj(obj(r.Data)["repository"])["object"])["history"])
		for _, n := range arr(h["nodes"]) {
			paged = append(paged, str(obj(n)["oid"]))
		}
		info := obj(h["pageInfo"])
		if info["hasNextPage"] != true {
			break
		}
		after = str(info["endCursor"])
	}
	if fmt.Sprint(paged) != fmt.Sprint(all) {
		t.Errorf("paged history %v, whole %v", paged, all)
	}
	if got := history(`first: 100, author: {emails: ["nobody@example.com"]}`); len(got) != 0 {
		t.Errorf("history by an address nobody committed with: %v", got)
	}
	if got := history(`first: 100, path: "no/such/path"`); len(got) != 0 {
		t.Errorf("history of a path no commit touched: %v", got)
	}
	f.ask("dana", fmt.Sprintf(`{ repository(owner: "acme", name: "api") { object(oid: %q) { ... on Commit { history(first: 1, since: "yesterday") { totalCount } } } } }`, last)).
		wantError(t, "NOT_IMPLEMENTED", `["repository","object","history"]`, "not implemented: Commit.history(since) not in ISO 8601 with a zone")
}

// TestRefCompare: a branch compared with itself, with a commit ahead of
// it, and with a name that is no commit.
func TestRefCompare(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	_, last := twoCommits(t, f)
	repo := str(obj(obj(f.ask("bob", `{ repository(owner: "acme", name: "api") { id } }`).Data)["repository"])["id"])
	f.ask("bob", fmt.Sprintf(`mutation { createRef(input: {repositoryId: %q, name: "refs/heads/gql/old", oid: %q}) { ref { id } } }`, repo, last))
	compare := func(base, head string) map[string]any {
		r := f.ask("dana", fmt.Sprintf(`{ repository(owner: "acme", name: "api") { ref(qualifiedName: %q) { compare(headRef: %q) {
			status aheadBy behindBy baseTarget { oid } headTarget { oid } commits(first: 100) { totalCount nodes { oid } } } } } }`, base, head))
		c := obj(obj(obj(r.Data)["repository"])["ref"])["compare"]
		if c == nil {
			return nil
		}
		return obj(c)
	}
	same := compare("main", "main")
	if same["status"] != "IDENTICAL" || same["aheadBy"] != float64(0) || same["behindBy"] != float64(0) ||
		obj(same["commits"])["totalCount"] != float64(0) {
		t.Errorf("main with main: %+v", same)
	}
	// main has moved on from the old commit: one way it is behind, the
	// other ahead, by the same commits, oldest first ending at main.
	behind := compare("main", "gql/old")
	if behind["status"] != "BEHIND" || behind["aheadBy"] != float64(0) || behind["behindBy"] == float64(0) {
		t.Errorf("main with %s: %+v", last, behind)
	}
	ahead := compare("gql/old", "main")
	nodes := arr(obj(ahead["commits"])["nodes"])
	if ahead["status"] != "AHEAD" || ahead["aheadBy"] != behind["behindBy"] || obj(ahead["commits"])["totalCount"] != ahead["aheadBy"] ||
		len(nodes) == 0 || str(obj(nodes[len(nodes)-1])["oid"]) != str(obj(behind["baseTarget"])["oid"]) {
		t.Errorf("%s with main: %+v", last, ahead)
	}
	if got := compare("main", "no-such-branch"); got != nil {
		t.Errorf("main with a missing branch: %+v", got)
	}
}
