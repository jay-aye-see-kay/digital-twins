package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const (
	cannotForce  = "Cannot force-push to this branch"
	cannotDelete = "Cannot delete this branch"
)

// doors are the ways to change acme/api's branch steady, which heads the pull
// request pull, over both APIs.
type doors struct {
	owner, who lifecycleClient
	tw         *twin.Twin
	pull       string // its path
	node       string // its node ID
	old        string // a commit steady left behind
	n          int    // of the changes made
}

const doorsRepo = "/repos/acme/api"

func openDoors(t *testing.T, login string) *doors {
	t.Helper()
	c, tw := newLifecycleTwin(t)
	d := &doors{owner: c, who: c, tw: tw}
	d.owner.token, d.who.token = world.Token(world.Owner), world.Token(login)
	d.old = d.tip("main")
	c.pushBranch("steady")
	d.put(c, "steady", "kept.txt")
	made := c.object(c.do(http.MethodPost, doorsRepo+"/pulls", `{"title":"Steady","head":"steady","base":"main"}`), http.StatusCreated)
	d.pull, d.node = linkPath(c, made), fmt.Sprint(made["node_id"])
	return d
}

func (d *doors) tip(branch string) string {
	d.owner.t.Helper()
	got := d.owner.object(d.owner.do(http.MethodGet, doorsRepo+"/git/ref/heads/"+branch, ""), http.StatusOK)
	return fmt.Sprint(asObject(got["object"])["sha"])
}

func (d *doors) refID(branch string) string {
	d.owner.t.Helper()
	return fmt.Sprint(d.owner.object(d.owner.do(http.MethodGet, doorsRepo+"/git/ref/heads/"+branch, ""), http.StatusOK)["node_id"])
}

func (*doors) put(c lifecycleClient, branch, path string) {
	c.t.Helper()
	c.object(c.do(http.MethodPut, doorsRepo+"/contents/"+path, fmt.Sprintf(`{"message":"Write","content":"aGkK","branch":%q}`, branch)), http.StatusCreated)
}

// aside is a new branch a commit ahead of steady, and its tip.
func (d *doors) aside() (name, tip string) {
	d.owner.t.Helper()
	d.n++
	name = fmt.Sprintf("aside-%d", d.n)
	d.owner.object(d.owner.do(http.MethodPost, doorsRepo+"/git/refs", fmt.Sprintf(`{"ref":"refs/heads/%s","sha":%q}`, name, d.tip("steady"))), http.StatusCreated)
	d.put(d.owner, name, name+".txt")
	return name, d.tip(name)
}

// rest is a REST write's answer: "" when it is made, else its status and
// message, which cites the protected branches article unless it is the twin's
// own or a ruleset's, which cites the operation.
func (d *doors) rest(method, path, body string) string {
	d.who.t.Helper()
	r := d.who.do(method, path, body)
	if r.status < http.StatusMultipleChoices {
		return ""
	}
	var got struct {
		Message string `json:"message"`
		Docs    string `json:"documentation_url"`
	}
	if err := json.Unmarshal([]byte(r.body), &got); err != nil {
		d.who.t.Fatal(err)
	}
	article := got.Docs == "https://docs.github.com/articles/about-protected-branches"
	if r.status != http.StatusNotImplemented && article == strings.HasPrefix(got.Message, violations) {
		d.who.t.Errorf("%s %s cites %s", method, path, got.Docs)
	}
	return fmt.Sprintf("%d %s", r.status, got.Message)
}

// graph is a mutation's answer the same way, with its error's type.
func (d *doors) graph(field, input string) string {
	d.who.t.Helper()
	body, err := json.Marshal(map[string]string{"query": fmt.Sprintf(`mutation { %s(input: {%s}) { clientMutationId } }`, field, input)})
	if err != nil {
		d.who.t.Fatal(err)
	}
	var got struct {
		Errors []struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal([]byte(d.who.do(http.MethodPost, "/graphql", string(body)).body), &got); err != nil {
		d.who.t.Fatal(err)
	}
	if len(got.Errors) == 0 {
		return ""
	}
	return got.Errors[0].Type + " " + strings.TrimPrefix(strings.Replace(got.Errors[0].Message, "Mutation."+field+": ", "", 1), "Mutation."+field+" ")
}

// says is what a pull request field about the head answers the viewer: true,
// false or "?" for not implemented.
func (d *doors) says(field string) string {
	d.who.t.Helper()
	body := d.who.do(http.MethodPost, "/graphql", fmt.Sprintf(`{"query":"{ node(id: \"%s\") { ... on PullRequest { %s } } }"}`, d.node, field)).body
	switch {
	case strings.Contains(body, "NOT_IMPLEMENTED"):
		return "?"
	case strings.Contains(body, `"`+field+`":true`):
		return "true"
	case strings.Contains(body, `"`+field+`":false`):
		return "false"
	}
	return body
}

const unknownPassage = "not implemented: branch protection: getting past a rule by its bypass list with admins included (enforce_admins) (reviews)"

// heldAs is words as a door gives them, "" as they are: under a REST status or
// a GraphQL error type.
func heldAs(kind, prefix, words string) string {
	switch words {
	case "":
		return ""
	case unknownPassage:
		return byName(kind) + words
	}
	return kind + " " + prefix + words
}

// unnamedAs is the same where GitHub's status isn't known (B15).
func unnamedAs(kind, what, words string) string {
	if words == "" || words == unknownPassage {
		return heldAs(kind, "", words)
	}
	return byName(kind) + "not implemented: GitHub's answer to " + what + " its rule refuses (" + words + ")"
}

func byName(kind string) string {
	if kind == "UNPROCESSABLE" {
		return "NOT_IMPLEMENTED "
	}
	return "501 "
}

// moved is a commit steady could fast-forward to.
func (d *doors) moved() string {
	_, sha := d.aside()
	return sha
}

// behind puts steady behind main.
func (d *doors) behind() {
	d.owner.t.Helper()
	d.n++
	d.put(d.owner, "main", fmt.Sprintf("news-%d.txt", d.n))
}

// door is one way to change steady: what it answers, and the setting up,
// which gives the write.
type door struct {
	name string
	want string
	try  func() func() string
}

// all are the doors, for someone an update answers with these words ("" for
// one they may make) and a forced one with those.
func (d *doors) all(update, force string) []door { //nolint:funlen // a table, a row per door
	var gone string // the blob of a file to delete
	return []door{
		{"update-ref", heldAs("422", "", update), func() func() string {
			sha := d.moved()
			return func() string {
				return d.rest(http.MethodPatch, doorsRepo+"/git/refs/heads/steady", fmt.Sprintf(`{"sha":%q}`, sha))
			}
		}},
		{"update-ref, forced", heldAs("422", "", force), func() func() string {
			return func() string {
				return d.rest(http.MethodPatch, doorsRepo+"/git/refs/heads/steady", fmt.Sprintf(`{"sha":%q,"force":true}`, d.old))
			}
		}},
		{"delete-ref", "422 " + cannotDelete, func() func() string {
			return func() string { return d.rest(http.MethodDelete, doorsRepo+"/git/refs/heads/steady", "") }
		}},
		{"a file created", heldAs("409", "Could not create file: ", update), func() func() string {
			return func() string {
				return d.rest(http.MethodPut, doorsRepo+"/contents/made.txt", `{"message":"Make","content":"aGkK","branch":"steady"}`)
			}
		}},
		{"a file updated", heldAs("409", "Could not update file: ", update), func() func() string {
			got := d.owner.object(d.owner.do(http.MethodGet, doorsRepo+"/contents/kept.txt?ref=steady", ""), http.StatusOK)
			gone = fmt.Sprint(d.owner.object(d.owner.do(http.MethodGet, doorsRepo+"/contents/README.md?ref=steady", ""), http.StatusOK)["sha"])
			return func() string {
				return d.rest(http.MethodPut, doorsRepo+"/contents/kept.txt", fmt.Sprintf(`{"message":"Change","content":"aGV5Cg==","branch":"steady","sha":%q}`, got["sha"]))
			}
		}},
		{"a file deleted", heldAs("409", "Could not delete file: ", update), func() func() string {
			return func() string {
				return d.rest(http.MethodDelete, doorsRepo+"/contents/README.md", fmt.Sprintf(`{"message":"Drop","branch":"steady","sha":%q}`, gone))
			}
		}},
		{"merges", unnamedAs("422", "a merge into a branch", update), func() func() string {
			name, _ := d.aside()
			return func() string {
				return d.rest(http.MethodPost, doorsRepo+"/merges", fmt.Sprintf(`{"base":"steady","head":%q}`, name))
			}
		}},
		{"update-branch", unnamedAs("422", "updating a head branch", update), func() func() string {
			d.behind()
			return func() string { return d.rest(http.MethodPut, d.pull+"/update-branch", `{}`) }
		}},
		{"updateRef", heldAs("UNPROCESSABLE", "", update), func() func() string {
			id, sha := d.refID("steady"), d.moved()
			return func() string { return d.graph("updateRef", fmt.Sprintf(`refId: %q, oid: %q`, id, sha)) }
		}},
		{"updateRef, forced", heldAs("UNPROCESSABLE", "", force), func() func() string {
			id := d.refID("steady")
			return func() string { return d.graph("updateRef", fmt.Sprintf(`refId: %q, oid: %q, force: true`, id, d.old)) }
		}},
		{"updateRefs", heldAs("UNPROCESSABLE", "", update), func() func() string {
			sha := d.moved()
			repo := fmt.Sprint(d.owner.object(d.owner.do(http.MethodGet, doorsRepo, ""), http.StatusOK)["node_id"])
			return func() string {
				// The other ref doesn't move either.
				return d.graph("updateRefs", fmt.Sprintf(`repositoryId: %q, refUpdates: [{name: "refs/heads/free-%d", afterOid: %q}, {name: "refs/heads/steady", afterOid: %q}]`, repo, d.n, sha, sha))
			}
		}},
		{"deleteRef", "UNPROCESSABLE " + cannotDelete, func() func() string {
			id := d.refID("steady")
			return func() string { return d.graph("deleteRef", fmt.Sprintf(`refId: %q`, id)) }
		}},
		{"createCommitOnBranch", heldAs("UNPROCESSABLE", "", update), func() func() string {
			tip := d.tip("steady")
			return func() string {
				return d.graph("createCommitOnBranch", fmt.Sprintf(`branch: {repositoryNameWithOwner: "acme/api", branchName: "steady"}, expectedHeadOid: %q, message: {headline: "Commit"}, fileChanges: {additions: [{path: "graph.txt", contents: "aGkK"}]}`, tip))
			}
		}},
		{"mergeBranch", heldAs("UNPROCESSABLE", "", update), func() func() string {
			name, _ := d.aside()
			repo := fmt.Sprint(d.owner.object(d.owner.do(http.MethodGet, doorsRepo, ""), http.StatusOK)["node_id"])
			return func() string {
				return d.graph("mergeBranch", fmt.Sprintf(`repositoryId: %q, base: "steady", head: %q`, repo, name))
			}
		}},
		{"updatePullRequestBranch", unnamedAs("UNPROCESSABLE", "updating a head branch", update), func() func() string {
			d.behind()
			return func() string {
				return d.graph("updatePullRequestBranch", fmt.Sprintf(`pullRequestId: %q`, d.node))
			}
		}},
	}
}

// foretold checks that the fields on the pull request say what the mutations
// do.
func (d *doors) foretold(update string) {
	d.who.t.Helper()
	edit, set := "false", "?"
	switch update {
	case "":
		edit, set = "true", "true"
	case unknownPassage:
		edit = "?"
	}
	for field, want := range map[string]string{"viewerCanEditFiles": edit, "viewerCanUpdateBranch": set, "viewerCanDeleteHeadRef": "false"} {
		if got := d.says(field); got != want {
			d.who.t.Errorf("%s: %s, want %s", field, got, want)
		}
	}
}

// TestProtectedBranchDoors: every way to change a protected branch over the
// APIs, for a writer, an admin and someone on the bypass list, with and
// without enforce_admins: GitHub's status and words (captured for REST's refs
// and contents writes with one admin and one writer, git-rest 255 to 261; the
// rest believed), and nothing recorded by a refusal.
func TestProtectedBranchDoors(t *testing.T) {
	t.Parallel()
	for _, a := range []struct {
		name, login string
		enforced    bool
		update      string // "" for one they may make
		force       string
	}{
		{"a writer", world.Alice, false, mustUsePull, mustUsePull + " " + cannotForce},
		{"an admin", world.Owner, false, "", cannotForce},
		{"an admin, included", world.Owner, true, mustUsePull, mustUsePull + " " + cannotForce},
		{"a bypasser", world.Bob, false, "", cannotForce},
		{"a bypasser, admins included", world.Bob, true, unknownPassage, unknownPassage},
	} {
		t.Run(a.name, func(t *testing.T) {
			t.Parallel()
			d := openDoors(t, a.login)
			putReviewRule(d.owner, "steady", `{"required_approving_review_count":1,"bypass_pull_request_allowances":{"users":["bob"]}}`)
			if a.enforced {
				d.owner.object(d.owner.do(http.MethodPost, doorsRepo+"/branches/steady/protection/enforce_admins", ""), http.StatusOK)
			}
			d.behind()
			d.foretold(a.update)
			for _, door := range d.all(a.update, a.force) {
				write, before := door.try(), d.tip("steady")
				var got string
				if door.want == "" {
					got = write()
				} else {
					twintest.WantNothingAppended(t, d.tw, func() { got = write() })
				}
				if got != door.want {
					t.Errorf("%s: %q, want %q", door.name, got, door.want)
				}
				if movedIt := d.tip("steady") != before; movedIt != (door.want == "") {
					t.Errorf("%s: the branch moved: %t", door.name, movedIt)
				}
			}
		})
	}
}

// TestForcePushesAndDeletionsAllowed: a rule that allows them lets a writer
// force the branch back and delete it, over either API, and reads back so.
func TestForcePushesAndDeletionsAllowed(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(d *doors) (force, remove string){
		"rest": func(d *doors) (string, string) {
			const ref = doorsRepo + "/git/refs/heads/loose"
			return d.rest(http.MethodPatch, ref, fmt.Sprintf(`{"sha":%q,"force":true}`, d.old)), d.rest(http.MethodDelete, ref, "")
		},
		"graphql": func(d *doors) (string, string) {
			id := d.refID("loose")
			return d.graph("updateRef", fmt.Sprintf(`refId: %q, oid: %q, force: true`, id, d.old)), d.graph("deleteRef", fmt.Sprintf(`refId: %q`, id))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := openDoors(t, world.Alice)
			d.who.pushBranch("loose")
			d.put(d.who, "loose", "loose.txt")
			rule := func(allowed bool) {
				t.Helper()
				body := fmt.Sprintf(`{"required_status_checks":null,"enforce_admins":true,"required_pull_request_reviews":null,"restrictions":null,"allow_force_pushes":%[1]t,"allow_deletions":%[1]t}`, allowed)
				got := d.owner.object(d.owner.do(http.MethodPut, doorsRepo+"/branches/loose/protection", body), http.StatusOK)
				if asObject(got["allow_force_pushes"])["enabled"] != allowed || asObject(got["allow_deletions"])["enabled"] != allowed {
					t.Errorf("the rule reads %v", got)
				}
			}
			kind := map[string]string{"rest": "422 ", "graphql": "UNPROCESSABLE "}[name]
			rule(false)
			if force, remove := change(d); force != kind+cannotForce || remove != kind+cannotDelete {
				t.Errorf("not allowed: %q, %q", force, remove)
			}
			rule(true)
			if force, remove := change(d); force != "" || remove != "" {
				t.Errorf("allowed: %q, %q", force, remove)
			}
			if r := d.who.do(http.MethodGet, doorsRepo+"/git/ref/heads/loose", ""); r.status != http.StatusNotFound {
				t.Errorf("the branch is still there: %s", r.body)
			}
		})
	}
}
