package graphql

import (
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// TestGitExtrasReads: card 113's fields on a history with a submodule, an
// edited file and an organisation trailer: blame, a file, submodules, the
// derived commit fields, a git actor's avatar and a comparison's authors.
func TestGitExtrasReads(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	lib := strings.Repeat("a", 40)
	f.append(eventlog.By("owen", prdomain.CommitsPushed{Repo: "acme/api", Branch: "main", Commits: []prdomain.PushedCommit{{Message: "Add notes", Author: &prdomain.Person{Name: "alice", Email: "4+alice@users.noreply.github.com"}, Files: []prdomain.File{{Path: "notes.txt", Content: "one\ntwo\nthree\n"}, {Path: ".gitmodules", Content: "[submodule \"lib\"]\n\tpath = vendor/lib\n\turl = https://github.com/acme/lib.git\n\tbranch = main\n[submodule \"gone\"]\n\tpath = vendor/gone\n\turl = ../gone.git\n"}, {Path: "vendor/lib", Content: lib, Mode: "160000"}}}}}),
		eventlog.By("owen", prdomain.CommitsPushed{Repo: "acme/api", Branch: "main", Commits: []prdomain.PushedCommit{{Message: "Shout two\n\non-behalf-of: @acme <ops@acme.example>", Author: &prdomain.Person{Name: "alice", Email: "4+alice@users.noreply.github.com"}, Files: []prdomain.File{{Path: "notes.txt", Content: "one\nTWO\nthree\nfour\n"}}}}}),
		eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "side", From: "main", Commits: []prdomain.PushedCommit{{Message: "One\n\nCo-authored-by: Sam <sam@example.com>", Files: []prdomain.File{{Path: "a.txt", Content: "a\n"}}}, {Message: "Two", Files: []prdomain.File{{Path: "b.txt", Content: "b\n"}}}}}))
	const repo = `repository(owner: "acme", name: "api")`
	hist := arr(obj(obj(obj(obj(f.ask("dana", `{ `+repo+` { object(expression: "main") { ... on Commit { history(first: 2) { nodes { oid } } } } } }`).Data)["repository"])["object"])["history"])["nodes"])
	b, a := str(obj(hist[0])["oid"]), str(obj(hist[1])["oid"])

	resp := f.ask("dana", `{ `+repo+` { object(expression: "main") { ... on Commit {
		repository { nameWithOwner } commitUrl commitResourcePath treeUrl treeResourcePath authoredByCommitter committedViaWeb
		onBehalfOf { login } author { avatarUrl(size: 32) }
		blame(path: "notes.txt") { ranges { startingLine endingLine commit { oid } } }
		file(path: "notes.txt") { name path extension size lineCount submodule { name } }
		dir: file(path: "vendor") { type size lineCount extension }
		missing: file(path: "nope/x") { name }
		submodules(first: 5) { totalCount nodes { name nameRaw path gitUrl branch subprojectCommitOid } } } } } }`)
	want := `{"repository":{"nameWithOwner":"acme/api"},` +
		`"commitUrl":"https://github.com/acme/api/commit/` + b + `","commitResourcePath":"/acme/api/commit/` + b + `",` +
		`"treeUrl":"https://github.com/acme/api/tree/` + b + `","treeResourcePath":"/acme/api/tree/` + b + `",` +
		`"authoredByCommitter":true,"committedViaWeb":false,"onBehalfOf":{"login":"acme"},` +
		`"author":{"avatarUrl":"https://avatars.githubusercontent.com/u/4?s=32&v=4"},` +
		`"blame":{"ranges":[{"startingLine":1,"endingLine":1,"commit":{"oid":"` + a + `"}},{"startingLine":2,"endingLine":2,"commit":{"oid":"` + b + `"}},` +
		`{"startingLine":3,"endingLine":3,"commit":{"oid":"` + a + `"}},{"startingLine":4,"endingLine":4,"commit":{"oid":"` + b + `"}}]},` +
		`"file":{"name":"notes.txt","path":"notes.txt","extension":".txt","size":19,"lineCount":4,"submodule":null},` +
		`"dir":{"type":"tree","size":0,"lineCount":null,"extension":null},"missing":null,` +
		`"submodules":{"totalCount":2,"nodes":[` +
		`{"name":"lib","nameRaw":"bGli","path":"vendor/lib","gitUrl":"https://github.com/acme/lib.git","branch":"main","subprojectCommitOid":"` + lib + `"},` +
		`{"name":"gone","nameRaw":"Z29uZQ==","path":"vendor/gone","gitUrl":"../gone.git","branch":null,"subprojectCommitOid":null}]}}`
	resp.wantData(t, `{"repository":{"object":`+want+`}}`)

	// The repository's submodules are the default branch's.
	f.ask("dana", `{ `+repo+` { submodules(last: 1) { nodes { name } } } }`).
		want(t, `{"repository":{"submodules":{"nodes":[{"name":"gone"}]}}}`)
	// Two authors wrote side's commits: alice, and Sam as co-author.
	f.ask("dana", `{ `+repo+` { ref(qualifiedName: "main") { compare(headRef: "side") { commits { authorCount totalCount } } } } }`).
		want(t, `{"repository":{"ref":{"compare":{"commits":{"authorCount":2,"totalCount":2}}}}}`)

	for q, msg := range map[string]string{
		`file(path: "vendor/lib") { submodule { name } }`: "TreeEntry.submodule of a submodule",
		`blame(path: "vendor/lib") { ranges { age } }`:    "Commit.blame of a path that isn't a file",
		`blame(path: "nope") { ranges { age } }`:          "Commit.blame of a path that isn't a file",
	} {
		resp := f.ask("dana", `{ `+repo+` { object(expression: "main") { ... on Commit { `+q+` } } } }`)
		if len(resp.Errors) == 0 || !strings.Contains(jsonString(t, resp.Errors), "not implemented: "+msg) {
			t.Errorf("%s: %+v", q, resp.Errors)
		}
	}
}
