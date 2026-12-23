package graphql

import (
	"cmp"
	"errors"
	"fmt"
	"strings"
	"testing"

	gqlgen "github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// installed tells an App on every repository of acme with the permissions
// (JSON), and its token, "<slug>-token".
func installed(slug, permissions string) string {
	return fmt.Sprintf(`{"actor":"owen","type":"app_registered","payload":{"slug":%[1]q,"name":%[1]q,"owner":"acme","url":"https://acme.test/%[1]s","permissions":%[2]s}}
{"actor":"owen","type":"app_installed","payload":{"app":%[1]q,"org":"acme","repository_selection":"all","permissions":%[2]s}}
{"actor":"twin","type":"token_issued","payload":{"token":"%[1]s-token","login":"%[1]s[bot]"}}`, slug, permissions)
}

const (
	// mainMoves gives acme/shop's main a commit that acme/shop#1's branch
	// hasn't, so that there is something to update it with.
	mainMoves = `{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/shop","branch":"main","commits":[{"message":"Move on","files":[{"path":"NEWS.md","content":"news\n"}]}]}}`
	// forkPull is a pull request to acme/api from dave's fork of it.
	forkPull = `{"actor":"dave","type":"repo_forked","payload":{"source":"acme/api","owner":"dave","name":"api"}}
{"actor":"dave","type":"commits_pushed","payload":{"repo":"dave/api","branch":"fix","from":"main","commits":[{"message":"Fix","files":[{"path":"fix.txt","content":"fix\n"}]}]}}
{"actor":"dave","type":"pr_opened","payload":{"repo":"acme/api","title":"Fix","base":"main","head":"fix","head_repo":"dave/api"}}`

	merges, updates = "mergePullRequest", "updatePullRequestBranch"
	noGrantMessage  = "Resource not accessible by integration"
)

// TestAppMergeAccessGraphQL is the REST package's TestAppMergeAccess over
// mergePullRequest and updatePullRequestBranch (docs/app-writers.md#merges;
// believed), with the inputs the twin refuses of anyone: a grant or a reach
// that is missing is answered first.
func TestAppMergeAccessGraphQL(t *testing.T) { //nolint:tparallel // its subtests share a world, and each checks what was appended
	t.Parallel()
	f, apps := newAppWriters(t)
	f.append(strings.Join([]string{
		mainMoves, forkPull,
		installed("pusher", `{"contents":"write","metadata":"read"}`),
		installed("keeper", `{"administration":"write","contents":"read","pull_requests":"write","metadata":"read"}`),
		installed("roamer", `{"contents":"write","pull_requests":"write","metadata":"read"}`),
	}, "\n"))
	r := f.ask(world.Owner, `{ repository(owner: "acme", name: "api") { pullRequests(last: 1) { nodes { id isCrossRepository } } } }`)
	nodes, _ := obj(obj(obj(r.Data)["repository"])["pullRequests"])["nodes"].([]any)
	if len(nodes) != 1 || obj(nodes[0])["isCrossRepository"] != true {
		t.Fatalf("the fork's pull request: %s", r.Raw)
	}
	fork := str(obj(nodes[0])["id"])
	pull, api := f.subjectID(world.Owner, world.RepoShop, 1), f.subjectID(world.Owner, world.RepoAPI, 7)
	site, vault := f.subjectID(world.Owner, world.RepoSite, 1), f.subjectID(world.Owner, world.RepoVault, 1)
	token := func(slug string, ask apptest.Ask) string { return "token:" + apps.Token(slug, world.Org, ask).Token }
	mender := token(world.Mender, apptest.Ask{})
	narrowed := func(contents, pulls string) string {
		return token(world.Mender, apptest.Ask{Permissions: map[string]string{"contents": contents, "pull_requests": pulls}})
	}
	unmodelled := map[string]string{merges: `, authorEmail: "x@acme.test"`, updates: `, updateMethod: REBASE`}

	for _, c := range []struct{ name, token, id, only, typ, message string }{
		{"contents read", token(world.Gate, apptest.Ask{}), pull, "", typeForbidden, ""},
		{"narrowed to contents read", narrowed("read", "write"), pull, "", typeForbidden, ""},
		{"administration, and contents read", "token:keeper-token", pull, "", typeForbidden, ""},
		{"contents alone", "token:pusher-token", pull, updates, typeForbidden, ""},
		{"narrowed to pull_requests read", narrowed("write", "read"), pull, updates, typeForbidden, ""},
		{"public, narrowed away", token(world.Mender, apptest.Ask{Repositories: []string{"shop"}}), api, "", typeForbidden, ""},
		{"public, not selected", mender, site, "", typeForbidden, ""},
		{"private, not selected", mender, vault, "", typeNotFound, "Could not resolve to a node with the global id of '" + vault + "'."},
		{"a head in a fork", mender, fork, updates, typeForbidden, ""},
		{"a head in a fork, installed on all of acme", "token:roamer-token", fork, updates, typeForbidden, ""},
	} {
		for _, field := range []string{merges, updates} {
			if c.only != "" && c.only != field {
				continue
			}
			t.Run(c.name+" "+field, func(t *testing.T) {
				input := fmt.Sprintf(`pullRequestId: %q`, c.id)
				wantRefused(t, f, c.token, field, input, c.typ, cmp.Or(c.message, noGrantMessage))
				wantRefused(t, f, c.token, field, input+unmodelled[field], c.typ, cmp.Or(c.message, noGrantMessage))
			})
		}
	}
	for field, more := range unmodelled {
		wantRefused(t, f, mender, field, fmt.Sprintf(`pullRequestId: %q`, pull)+more, typeNotImplemented, "not implemented: Mutation."+field)
	}
	for _, field := range []string{"enablePullRequestAutoMerge", "revertPullRequest"} {
		wantRefused(t, f, mender, field, fmt.Sprintf(`pullRequestId: %q`, pull), typeNotImplemented, "not implemented: Mutation."+field+" by an App's installation token")
	}

	wantAppMerges(t, f, mender, pull)
}

// wantAppMerges has mender update a pull request's branch and merge it, in a
// locked conversation: a lock is on comments, not on a merge.
func wantAppMerges(t *testing.T, f *fixture, mender, pull string) {
	t.Helper()
	f.append(`{"actor":"owen","type":"issue_locked","payload":{"repo":"acme/shop","number":1}}`)
	twintest.WantAppended(t, f.tw, func() {
		mutate(f, mender, updates, fmt.Sprintf(`pullRequestId: %q`, pull), `pullRequest { number }`)
	}, twintest.Want{Actor: "mender[bot]", Payload: prdomain.BranchesMerged{
		Repo: world.RepoShop, Base: "bulk-discount", Head: "main", CommitMessage: "Merge branch 'main' into bulk-discount",
	}})
	twintest.WantAppended(t, f.tw, func() {
		got := mutate(f, mender, merges, fmt.Sprintf(`pullRequestId: %q`, pull),
			`actor { __typename login } pullRequest { merged mergedBy { __typename login } mergeCommit { author { name } committer { name } }
			timelineItems(last: 1, itemTypes: [MERGED_EVENT]) { nodes { ... on MergedEvent { actor { __typename login } } } } }`)
		const bot = `{"__typename":"Bot","login":"mender"}`
		want := `{"actor":` + bot + `,"pullRequest":{"mergeCommit":{"author":{"name":"mender[bot]"},"committer":{"name":"GitHub"}},"merged":true,"mergedBy":` + bot +
			`,"timelineItems":{"nodes":[{"actor":` + bot + `}]}}}`
		if jsonString(t, got) != want {
			t.Errorf("the merge answers %s\nwant %s", jsonString(t, got), want)
		}
	}, twintest.Want{Actor: "mender[bot]", Payload: prdomain.PRMerged{Repo: world.RepoShop, Number: 1, Method: gitmodel.MergeCommit}})
}

// TestAppMergeContentsAlone: contents:write merges, over GraphQL too, with no
// pull_requests; the pull request in the payload isn't the token's to read.
func TestAppMergeContentsAlone(t *testing.T) {
	t.Parallel()
	f, _ := newAppWriters(t)
	f.append(installed("pusher", `{"contents":"write","metadata":"read"}`))
	pull := f.subjectID(world.Owner, world.RepoShop, 1)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask("token:pusher-token", fmt.Sprintf(`mutation { mergePullRequest(input: {pullRequestId: %q}) { clientMutationId pullRequest { merged } } }`, pull))
	}, twintest.Want{Actor: "pusher[bot]", Payload: prdomain.PRMerged{Repo: world.RepoShop, Number: 1, Method: gitmodel.MergeCommit}})
	if len(r.Errors) != 1 || r.Errors[0]["type"] != typeForbidden || jsonString(t, r.Errors[0]["path"]) != `["mergePullRequest","pullRequest"]` {
		t.Errorf("the payload: %s", r.Raw)
	}
	r = f.ask(world.Owner, fmt.Sprintf(`{ node(id: %q) { ... on PullRequest { merged mergedBy { login } } } }`, pull))
	r.want(t, `{"node":{"merged":true,"mergedBy":{"login":"pusher"}}}`)
}

// TestAppPermissionInABatch: a write of several causes whose App the domain
// refuses is FORBIDDEN, as one of a single cause is (commandEvent). The gate
// refuses first in every mutation served, so this asks the appender itself.
func TestAppPermissionInABatch(t *testing.T) {
	t.Parallel()
	f, apps := newAppWriters(t)
	bearer := apps.Token(world.Gate, world.Org, apptest.Ask{}).Token
	cred, err := auth.New(f.tw.Reader(), f.tw.Clock()).Credential(t.Context(), bearer)
	if err != nil {
		t.Fatal(err)
	}
	r := &Resolver{reader: f.tw.Reader(), pulls: f.tw.Pulls(), writer: f.tw.Writer()}
	merge := prdomain.PRMerged{Repo: world.RepoShop, Number: 1, Method: gitmodel.MergeCommit}
	ctx := withReached(gqlgen.WithFieldContext(auth.WithCredential(t.Context(), cred), &gqlgen.FieldContext{
		Field: gqlgen.CollectedField{Field: &ast.Field{Name: merges}},
	}))
	reachedOf(ctx)[world.RepoShop] = true
	twintest.WantNothingAppended(t, f.tw, func() {
		_, _, err := r.appender(ctx, merges)(merge, prdomain.HeadRefDeleted{Repo: world.RepoShop, Number: 1})
		if !errors.Is(err, ErrForbidden) || !strings.Contains(fmt.Sprint(err), noGrantMessage) {
			t.Errorf("refused with %v", err)
		}
	})
}

// mergeAsk is one of the pull request's fields about the viewer's merge, as an
// App reads it, and the start of what it says ("yes", "no", or the refusal).
type mergeAsk struct{ field, want string }

// TestAppMergeViewerCan: what acme/shop#1 tells an App of its merge and its
// update is what each then does (believed).
func TestAppMergeViewerCan(t *testing.T) {
	t.Parallel()
	const reviews = `{"actor":"owen","type":"branch_protection_rule_created","payload":{"repo":"acme/shop","pattern":"main","rule":{"reviews":{"approvals":1}%s}}}`
	const asAdmin, update, headline, unmodelled = "viewerCanMergeAsAdmin", "viewerCanUpdateBranch", "viewerMergeHeadlineText(mergeType: MERGE)", "not implemented: PullRequest."
	for _, c := range []struct {
		name, permissions, then string
		asks                    []mergeAsk
	}{
		{"both grants", `{"contents":"write","pull_requests":"write"}`, "", []mergeAsk{{asAdmin, "no"}, {update, "yes"}, {headline, "yes"}}},
		{"both grants, under a rule", `{"contents":"write","pull_requests":"write"}`, fmt.Sprintf(reviews, ""), []mergeAsk{{asAdmin, "no"}, {update, "yes"}}},
		{"contents read", `{"contents":"read","pull_requests":"write"}`, "", []mergeAsk{{asAdmin, "no"}, {update, "no"}, {headline, unmodelled}}},
		{"pull_requests read", `{"contents":"write","pull_requests":"read"}`, "", []mergeAsk{{asAdmin, "no"}, {update, "no"}, {headline, "yes"}}},
		{"administration, and contents read", `{"administration":"write","contents":"read","pull_requests":"write"}`, fmt.Sprintf(reviews, ""), []mergeAsk{{asAdmin, "no"}, {update, "no"}}},
		{"administration", `{"administration":"write","contents":"write","pull_requests":"write"}`, fmt.Sprintf(reviews, ""), []mergeAsk{{asAdmin, unmodelled}, {update, "yes"}}},
		{"administration, included", `{"administration":"write","contents":"write","pull_requests":"write"}`, fmt.Sprintf(reviews, `,"enforce_admins":true`), []mergeAsk{{asAdmin, "no"}, {update, "yes"}}},
		{"locked", `{"contents":"write","pull_requests":"write"}`, `{"actor":"owen","type":"issue_locked","payload":{"repo":"acme/shop","number":1}}`, []mergeAsk{{asAdmin, "no"}, {update, "yes"}}},
		{"archived", `{"contents":"write","pull_requests":"write"}`, `{"actor":"owen","type":"repo_archived","payload":{"repo":"acme/shop"}}`, []mergeAsk{{asAdmin, "no"}, {update, "no"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f, _ := newAppWriters(t)
			f.append(mainMoves + "\n" + installed("asker", c.permissions))
			if c.then != "" {
				f.append(c.then)
			}
			pull := f.subjectID(world.Owner, world.RepoShop, 1)
			for _, a := range c.asks {
				r := f.ask("token:asker-token", fmt.Sprintf(`{ node(id: %q) { ... on PullRequest { %s } } }`, pull, a.field))
				name, _, _ := strings.Cut(a.field, "(")
				value := obj(obj(r.Data)["node"])[name]
				said := commentOutcome(t, r, value == true || value == "Merge pull request #1 from acme/bulk-discount")
				if !strings.HasPrefix(said, a.want) {
					t.Errorf("%s says %q, want %q: %s", a.field, said, a.want, r.Raw)
				}
				if a.field != update {
					continue
				}
				did := f.ask("token:asker-token", fmt.Sprintf(`mutation { updatePullRequestBranch(input: {pullRequestId: %q}) { clientMutationId } }`, pull))
				if done := len(did.Errors) == 0; done != (said == "yes") {
					t.Errorf("it says %q, and the update: %s", said, did.Raw)
				}
			}
		})
	}
}
