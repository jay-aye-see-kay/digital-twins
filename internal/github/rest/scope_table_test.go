package rest

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	gotoken "go/token"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/optable"
)

// scopeException is a set of writes whose scope check is not their rows'
// X-Accepted-OAuth-Scopes, and why.
type scopeException struct {
	why string
	ops []string
}

// writesScopedByHand are the writes that name the scopes they check
// (requireScope, scoped) instead of checking what their rows in the
// operations table accept (requireAccepted), each for what the header
// doesn't capture. The ones marked "disagrees" are findings of card 279, kept
// as they answered then: nothing recorded settles them, since every persona's
// token has repo and every refusal recorded is the viewer's role
// (tasks/backlog/scope-check-disagreements.md).
func writesScopedByHand() []scopeException {
	return []scopeException{
		{"the header names no scope (\"\"), and the twin still asks for repo, or public_repo on a public repository (believed)", []string{
			"checks/rerequest-suite", "checks/rerequest-run", "checks/set-suites-preferences",
			"repos/rename-branch", "repos/create-fork", "repos/update",
			"repos/update-branch-protection", "repos/delete-branch-protection",
			"repos/update-pull-request-review-protection", "repos/delete-pull-request-review-protection",
			"repos/update-status-check-protection", "repos/remove-status-check-protection",
			"repos/add-status-check-contexts", "repos/set-status-check-contexts", "repos/remove-status-check-contexts",
			"repos/set-admin-branch-protection", "repos/delete-admin-branch-protection",
			"repos/create-commit-signature-protection", "repos/delete-commit-signature-protection",
			"repos/delete-access-restrictions",
			"repos/add-user-access-restrictions", "repos/set-user-access-restrictions", "repos/remove-user-access-restrictions",
			"repos/add-team-access-restrictions", "repos/set-team-access-restrictions", "repos/remove-team-access-restrictions",
			"repos/add-app-access-restrictions", "repos/set-app-access-restrictions", "repos/remove-app-access-restrictions",
			"repos/create-repo-ruleset", "repos/update-repo-ruleset", "repos/delete-repo-ruleset",
		}},
		{"its page asks for repo only if the repository is private, so public_repo does for a public one, which the row can't say (documented)", []string{
			"actions/delete-workflow-run",
		}},
		{"GitHub sends no header at all (captured), and the twin asks for what setting a subscription accepts (believed)", []string{
			"activity/delete-repo-subscription",
		}},
		{"the header's public_repo is only for a public repository: a private one needs repo (believed)", []string{
			"repos/create-in-org", "repos/create-for-authenticated-user", "repos/create-using-template",
		}},
		{"disagrees: the header names repo alone, and the twin takes public_repo too on a public repository (believed, as a create)", []string{
			"repos/replace-all-topics",
		}},
		{"the header names repo alone (believed), and the twin takes public_repo too on a public repository, and asks for workflow where the release's commit changes a workflow file (documented)", []string{
			opCreateRelease, opUpdateRelease, opDeleteRelease,
			opUploadReleaseAsset, opUpdateReleaseAsset, opDeleteReleaseAsset, opGenerateReleaseNotes,
		}},
		{"the header is the rule, but it is checked beside admin, with admin's 403, and still asked on a private repository, whose header names nothing (captured)", []string{
			"repos/delete",
		}},
		{"disagrees: the header names admin:org and repo, and the twin takes admin:org alone (believed, from GitHub's docs)", []string{
			"orgs/update", "orgs/block-user", "orgs/unblock-user",
		}},
		{"disagrees: the header names admin:org and repo, and the twin takes the repository permission's five (admin:org, read:org, repo, user, write:org)", []string{
			"teams/add-or-update-membership-for-user-in-org", "teams/remove-membership-for-user-in-org", "teams/remove-repo-in-org",
		}},
		{"disagrees: the header names admin:org alone, and the twin takes write:org (which admin:org includes)", []string{
			"orgs/create-invitation", "orgs/cancel-invitation", "orgs/set-membership-for-user",
			"orgs/remove-membership-for-user", "orgs/remove-member",
		}},
		{"disagrees: the header names admin:org and repo, and the twin takes write:org (so not repo)", []string{
			"orgs/remove-outside-collaborator", "orgs/convert-member-to-outside-collaborator",
		}},
		{"disagrees: the header names admin:org, repo, user and write:org, and the twin takes write:org alone (so neither repo nor user)", []string{
			"orgs/set-public-membership-for-authenticated-user", "orgs/remove-public-membership-for-authenticated-user",
		}},
	}
}

// writesWithoutScopeCheck are the writes whose rows name scopes that no
// requireAccepted or requireScope checks.
func writesWithoutScopeCheck() []scopeException {
	return []scopeException{
		{"disagrees: the header names scopes and the twin checks none, as for the reads beside them (a finding of card 279; every recorded call's token had repo)", []string{
			"git/create-ref", "git/update-ref", "git/delete-ref",
			"issues/lock", "issues/unlock", "issues/add-blocked-by-dependency",
			"orgs/update-membership-for-authenticated-user",
			"pulls/submit-review", "pulls/delete-pending-review",
		}},
		{"the packages check their own: every scope the header names, not any one (pkgproj.Allows)", []string{
			"packages/delete-package-for-org", "packages/delete-package-for-user", "packages/delete-package-for-authenticated-user",
			"packages/delete-package-version-for-org", "packages/delete-package-version-for-user", "packages/delete-package-version-for-authenticated-user",
			"packages/restore-package-for-org", "packages/restore-package-for-user", "packages/restore-package-for-authenticated-user",
			"packages/restore-package-version-for-org", "packages/restore-package-version-for-user", "packages/restore-package-version-for-authenticated-user",
		}},
	}
}

// The functions that check a classic token's scopes (write.go).
const (
	fnRequireAccepted = "requireAccepted"
	fnRequireScope    = "requireScope"
)

// TestScopeChecksAgreeWithTheTable pins, for every write, that what it checks
// of a classic token's scopes is what its row in the operations table says
// GitHub accepts (X-Accepted-OAuth-Scopes), so the two can't drift (card
// 279). It reads the package's source: a write whose handler reaches
// requireAccepted checks its row's scopes and nothing else; one that reaches
// a requireScope names its own, and must be listed with its reason
// (writesScopedByHand); one that reaches neither must have a row that names
// no scope, or be listed (writesWithoutScopeCheck). The reads are left as
// they were: none takes its check from the table.
//
// A new write fails here if it forgets the check its row names, or names a
// scope where its row would do. "Reaches" is by name, through every function
// the handler mentions, so it can only err towards saying a write names its
// own scopes.
func TestScopeChecksAgreeWithTheTable(t *testing.T) {
	t.Parallel()
	table := optable.Must()
	mentions, handlers := packageMentions(t)
	byHand, unchecked := exceptionReasons(t, writesScopedByHand()), exceptionReasons(t, writesWithoutScopeCheck())
	derived := 0
	for _, id := range table.REST() {
		row := table[id]
		for _, name := range row.Scopes.Accepted() {
			if !orgdomain.Scope(name).Valid() {
				t.Errorf("%s: its row accepts %q, which is not one of GitHub's scopes (orgdomain)", id, name)
			}
		}
		handler, ok := handlers[strings.ToLower(strings.NewReplacer("/", "", "-", "", "_", "").Replace(id))]
		if !ok {
			t.Errorf("%s: no handler found for it in the package", id)
			continue
		}
		accepted, hand := scopeChecksReached(mentions, handler)
		if row.App == "" {
			if accepted {
				t.Errorf("%s: a read that takes its scope check from the table (requireAccepted): the reads name their own", id)
			}
			continue
		}
		_, listedByHand := byHand[id]
		_, listedUnchecked := unchecked[id]
		delete(byHand, id)
		delete(unchecked, id)
		if accepted && len(hand) == 0 {
			derived++
		}
		for _, wrong := range scopeCheckFaults(row, accepted, hand, listedByHand, listedUnchecked) {
			t.Errorf("%s: %s", id, wrong)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(byHand)) {
		t.Errorf("%s: listed in writesScopedByHand, and not a write in the operations table", id)
	}
	for _, id := range slices.Sorted(maps.Keys(unchecked)) {
		t.Errorf("%s: listed in writesWithoutScopeCheck, and not a write in the operations table", id)
	}
	if derived == 0 {
		t.Error("no write checks its row's scopes: the source wasn't read as it is written")
	}
}

// scopeCheckFaults is what is wrong with a write's scope check, given what its
// handler reaches and where it is listed: nothing, for one that agrees with
// its row or is listed as it stands.
func scopeCheckFaults(row optable.Row, accepted bool, hand []string, listedByHand, listedUnchecked bool) []string {
	named := len(row.Scopes.Accepted()) > 0
	var out []string
	fault := func(is bool, format string, args ...any) {
		if is {
			out = append(out, fmt.Sprintf(format, args...))
		}
	}
	switch {
	case accepted && len(hand) > 0:
		fault(true, "it reaches both requireAccepted and a scope named by hand (in %v): check one or the other", hand)
	case accepted:
		fault(!named, "it checks its row's scopes (requireAccepted), and its row names none")
		fault(listedByHand || listedUnchecked, "it checks its row's scopes (requireAccepted) and is listed as an exception: remove it from the list")
	case len(hand) > 0:
		fault(!listedByHand, "it names the scopes it checks (in %v) where its row accepts %q: check the row's (requireAccepted), or list it in writesScopedByHand with what the header doesn't capture", hand, row.Scopes.Value)
		fault(listedUnchecked, "it checks a scope (in %v) and is listed in writesWithoutScopeCheck", hand)
	default:
		fault(named && !listedUnchecked, "its row accepts %q and it checks no scope: check the row's (requireAccepted), or list it in writesWithoutScopeCheck with why", row.Scopes.Value)
		fault(!named && listedUnchecked, "its row names no scope, so it needn't be listed in writesWithoutScopeCheck")
		fault(listedByHand, "it is listed in writesScopedByHand and checks no scope")
	}
	return out
}

// exceptionReasons is each listed operation's reason, refusing one listed
// twice or without one.
func exceptionReasons(t *testing.T, list []scopeException) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, e := range list {
		if e.why == "" {
			t.Errorf("an exception without a reason: %v", e.ops)
		}
		for _, id := range e.ops {
			if _, ok := out[id]; ok {
				t.Errorf("%s: listed twice", id)
			}
			out[id] = e.why
		}
	}
	return out
}

// packageMentions reads the package's source, tests aside: every name each
// function's body mentions (a call, a method value, anything), by the
// function's name, and the handlers' names by their lower-cased spelling
// (ogen's UsersCreatePublicSSHKeyForAuthenticatedUser is
// users/create-public-ssh-key-for-authenticated-user).
func packageMentions(t *testing.T) (map[string]map[string]bool, map[string]string) {
	t.Helper()
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := gotoken.NewFileSet()
	mentions, handlers := map[string]map[string]bool{}, map[string]string{}
	for _, f := range files {
		if f.IsDir() || !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f.Name(), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			name := fn.Name.Name
			if mentions[name] == nil {
				mentions[name] = map[string]bool{}
			}
			if fn.Recv != nil && ast.IsExported(name) {
				handlers[strings.ToLower(name)] = name
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok {
					mentions[name][id.Name] = true
				}
				return true
			})
		}
	}
	return mentions, handlers
}

// scopeChecksReached says what the function reaches through everything it
// mentions: requireAccepted, and the functions that name scopes themselves
// (each one that mentions requireScope, but requireAccepted, which is how
// the table's are checked).
func scopeChecksReached(mentions map[string]map[string]bool, from string) (bool, []string) {
	accepted := false
	var hand []string
	seen, queue := map[string]bool{from: true}, []string{from}
	for len(queue) > 0 {
		fn := queue[0]
		queue = queue[1:]
		if mentions[fn][fnRequireScope] {
			hand = append(hand, fn)
		}
		for _, name := range slices.Sorted(maps.Keys(mentions[fn])) {
			if name == fnRequireAccepted {
				accepted = true
				continue
			}
			if _, isFunc := mentions[name]; isFunc && !seen[name] {
				seen[name] = true
				queue = append(queue, name)
			}
		}
	}
	slices.Sort(hand)
	return accepted, hand
}

// TestRequireAccepted: the check from the table takes any one of the row's
// scopes, or a scope that includes one, asks nothing of an App's token, and
// is a twin bug for a row that names none.
func TestRequireAccepted(t *testing.T) {
	t.Parallel()
	refused := errors.New("refused") //nolint:err113 // a marker for this test's answer
	answer := func() error { return refused }
	oauth := func(scopes ...string) auth.Credential { return auth.Credential{OAuth: true, Scopes: scopes} }
	accepts := []orgdomain.Scope{"admin:org", "repo:status"}
	for _, tc := range []struct {
		name    string
		cred    auth.Credential
		accepts []orgdomain.Scope
		want    error
	}{
		{"one of them", oauth("gist", "repo:status"), accepts, nil},
		{"a scope that includes one", oauth("repo"), accepts, nil},
		{"none of them", oauth("gist", "write:org"), accepts, refused},
		{"no scopes", oauth(), accepts, refused},
		{"an App's token", auth.Credential{}, accepts, nil},
		{"a row that names none", oauth("repo"), nil, errNoAcceptedScopes},
	} {
		x := &exchange{cred: tc.cred, accepts: tc.accepts, op: operation{id: "x/write"}}
		if err := x.requireAccepted(answer); !errors.Is(err, tc.want) || (tc.want == nil && err != nil) {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
	}
}
