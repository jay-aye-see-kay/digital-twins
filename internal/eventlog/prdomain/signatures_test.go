package prdomain_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// Card 174: the lock, linear history and signatures of a branch's rule
// (docs/domain-branch-protection.md).

const (
	ship     = "fleet/ship"
	shipMain = gitmodel.HeadsPrefix + "main"
)

// made is a ref at a commit that came as bytes: on main's tip, with an empty
// tree, committed by who, with these headers after the committer.
func made(w *story.World, ref string, who gitmodel.Identity, extra ...gitmodel.Header) prdomain.RefCreated {
	tree := gitmodel.NewObject("tree", nil)
	by := gitmodel.Signature{Identity: who, When: t0()}
	c := gitmodel.NewObject("commit", gitmodel.CommitObject{
		Tree: tree.SHA, Parents: []string{w.Repo(ship).RefSHA("main")}, Author: by, Committer: by, Extra: extra, Message: "Made elsewhere\n",
	}.Encode())
	return prdomain.RefCreated{Repo: ship, Ref: gitmodel.HeadsPrefix + ref, SHA: c.SHA, Objects: []prdomain.PushedObject{prdomain.NewPushedObject(tree), prdomain.NewPushedObject(c)}}
}

func aPerson() gitmodel.Identity {
	return gitmodel.Identity{Name: "Bob", Email: "bob@example.com"}
}

func signed() gitmodel.Header {
	return gitmodel.Header{Key: "gpgsig", Value: "-----BEGIN PGP SIGNATURE-----\n\nabc\n-----END PGP SIGNATURE-----"}
}

// heads makes a branch of fleet/ship per kind of commit a head may bring:
// one commit each on main's tip, but for "twice", a merge of the web's.
func heads(w *story.World) {
	r := w.Repo(ship)
	web := func(branch, path string) {
		w.Do("bob", prdomain.BranchCommitted{Repo: ship, Branch: branch, ExpectedHeadID: r.RefSHA(branch), Headline: "Commit", Additions: []prdomain.File{{Path: path, ContentBase64: "aGkK"}}})
	}
	for _, b := range []string{"web", "side", "twice"} {
		r.By("bob").CreateRef(gitmodel.HeadsPrefix+b, "main")
	}
	web("web", "web.txt")
	web("side", "side.txt")
	web("twice", "twice.txt")
	w.Do("bob", prdomain.BranchesMerged{Repo: ship, Base: "twice", Head: "side"})
	w.Do("bob", made(w, "signed", aPerson(), signed()))
	w.Do("bob", made(w, "says-github", prdomain.GitHubIdentity()))
	r.Branch("plain").From("main").By("bob").Push(story.Commit("Plain").File("plain.txt", "p\n"))
}

// TestMergePastLockSignaturesLinear: which merges each of the three holds, by
// the head's commits, the method and who merges, and GitHub's status and words
// for it. A name in place of an error is a refusal by name.
func TestMergePastLockSignaturesLinear(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	const merge, squash, rebase = gitmodel.MergeCommit, gitmodel.Squash, gitmodel.Rebase
	listed := &prdomain.ReviewRule{Bypassers: &prdomain.ActorList{Users: []string{"carol"}}}
	lock, linear := prdomain.ProtectionRule{Lock: true, Reviews: listed}, prdomain.ProtectionRule{LinearHistory: true, Reviews: listed}
	signatures := prdomain.ProtectionRule{Signatures: true, Reviews: listed}
	enforced := func(r prdomain.ProtectionRule) prdomain.ProtectionRule { r.EnforceAdmins = true; return r }
	all := prdomain.ProtectionRule{Lock: true, Signatures: true, LinearHistory: true, Checks: checking("build").Checks}
	noLock := all
	noLock.Lock = false
	noChecks := noLock
	noChecks.Checks = &prdomain.ChecksRule{}
	const asApp, cannotVerify, rebased = "as an App with administration:write", "a signed commit", "a rebase merge"
	words := map[error]string{
		prdomain.ErrBaseLocked: "Cannot change this locked branch", prdomain.ErrUnsignedCommits: "Commits must have verified signatures.",
		prdomain.ErrMergeCommitRefused: "This branch must not contain merge commits.", prdomain.ErrChecksRequired: `Required status check "build" is expected.`,
	}
	for _, c := range []struct {
		name, actor, head string
		rule              prdomain.ProtectionRule
		method            gitmodel.MergeMethod
		err               error
		unknown           string
	}{
		{"locked", "bob", "web", lock, merge, prdomain.ErrBaseLocked, ""},
		{"locked, squashed", "bob", "web", lock, squash, prdomain.ErrBaseLocked, ""},
		{"locked, a bypasser", "carol", "web", lock, merge, prdomain.ErrBaseLocked, ""},
		{"locked, an admin", "alice", "web", lock, merge, nil, ""},
		{"locked, an admin included", "alice", "web", enforced(lock), merge, prdomain.ErrBaseLocked, ""},
		{"locked, an App that administers", "ruler[bot]", "web", lock, merge, nil, asApp},

		{"linear, a merge", "bob", "web", linear, merge, prdomain.ErrMergeCommitRefused, ""},
		{"linear, a squash", "bob", "web", linear, squash, nil, ""},
		{"linear, a rebase", "bob", "web", linear, rebase, nil, ""},
		{"linear, a merge in the head, squashed", "bob", "twice", linear, squash, nil, ""},
		{"linear, a bypasser", "carol", "web", linear, merge, prdomain.ErrMergeCommitRefused, ""},
		{"linear, an admin", "alice", "web", linear, merge, nil, ""},
		{"linear, an admin included", "alice", "web", enforced(linear), merge, prdomain.ErrMergeCommitRefused, ""},

		{"unsigned", "bob", "plain", signatures, merge, prdomain.ErrUnsignedCommits, ""},
		{"unsigned, squashed", "bob", "plain", signatures, squash, prdomain.ErrUnsignedCommits, ""},
		{"unsigned, rebased", "bob", "plain", signatures, rebase, prdomain.ErrUnsignedCommits, ""},
		{"unsigned, a bypasser", "carol", "plain", signatures, merge, prdomain.ErrUnsignedCommits, ""},
		{"unsigned, an admin", "alice", "plain", signatures, merge, nil, ""},
		{"unsigned, an admin included", "alice", "plain", enforced(signatures), merge, prdomain.ErrUnsignedCommits, ""},
		{"GitHub's own", "bob", "web", signatures, merge, nil, ""},
		{"GitHub's own merge", "bob", "twice", signatures, squash, nil, ""},
		{"GitHub's own, rebased", "bob", "web", signatures, rebase, nil, rebased},
		{"GitHub's own, rebased by an admin", "alice", "web", signatures, rebase, nil, ""},
		{"signed by someone", "bob", "signed", signatures, merge, nil, cannotVerify},
		{"signed by someone, an admin", "alice", "signed", signatures, merge, nil, ""},
		{"signed by someone, no rule", "bob", "signed", linear, squash, nil, ""},
		{"pushed as GitHub's", "bob", "says-github", signatures, merge, nil, cannotVerify},

		{"the lock first", "bob", "plain", all, merge, prdomain.ErrBaseLocked, ""},
		{"the checks before the signatures", "bob", "plain", noLock, merge, prdomain.ErrChecksRequired, ""},
		{"the signatures before the merge commit", "bob", "plain", noChecks, merge, prdomain.ErrUnsignedCommits, ""},
	} {
		w := passing(t)
		heads(w)
		n := w.Repo(ship).OpenPR("bob", "Change").Head(c.head).Number()
		w.Do("alice", protect(ship, "main", c.rule))
		if err := w.Err(); err != nil {
			t.Fatalf("%s: setup: %v", c.name, err)
		}
		w.Do(c.actor, prdomain.PRMerged{Repo: ship, Number: n, Method: c.method})
		err := w.Err()
		switch {
		case c.unknown != "":
			if !errors.Is(err, prdomain.ErrProtectionUnmodelled) || !strings.Contains(prdomain.ProtectionCase(err), c.unknown) {
				t.Errorf("%s: %v, want a refusal that names %q", c.name, err, c.unknown)
			}
		case c.err == nil:
			if err != nil {
				t.Errorf("%s: %v", c.name, err)
			}
		default:
			status, message, ok := prdomain.MergeRefusal(err, c.method, 0)
			if !errors.Is(err, c.err) || !errors.Is(err, eventlog.ErrNotAllowed) || !ok || status != http.StatusMethodNotAllowed || message != words[c.err] {
				t.Errorf("%s: %v, answered %d %q (%t); want %v, %q", c.name, err, status, message, ok, c.err, words[c.err])
			}
		}
	}
}

// TestBranchEventsUnderLockSignaturesLinear: what each of the three refuses
// bob at every way to change a branch, but for a merge of a pull request.
func TestBranchEventsUnderLockSignaturesLinear(t *testing.T) {
	t.Parallel()
	const (
		locked   = "Cannot change this locked branch"
		unsigned = "Commits must have verified signatures."
		merges   = "This branch must not contain merge commits."
		force    = "Cannot force-push to this branch"
		gone     = "Cannot delete this branch"
		unknown  = "?" // refused by name
	)
	w := passing(t)
	heads(w)
	r := w.Repo(ship).By("alice")
	r.CreateRef(gitmodel.HeadsPrefix+"old", "main")
	r.Branch("main").Push(story.Commit("Elsewhere").File("b.txt", "b\n"))
	// later is main and one of the web's.
	r.CreateRef(gitmodel.HeadsPrefix+"later", "main")
	later := prdomain.BranchCommitted{Repo: ship, Branch: "later", ExpectedHeadID: r.RefSHA("later"), Headline: "Commit", Additions: []prdomain.File{{Path: "l.txt", ContentBase64: "aGkK"}}}
	w.Do("bob", later)
	w.Do("bob", prdomain.BranchesMerged{Repo: ship, Base: "twice", Head: "main"})
	web, twice, old, tip := r.RefSHA("later"), r.RefSHA("twice"), r.RefSHA("old"), r.RefSHA("main")
	commits := []prdomain.PushedCommit{{Message: "Push", Files: []prdomain.File{{Path: "p.txt", ContentBase64: "aGkK"}}}}
	pushed := made(w, "", aPerson(), signed())
	if err := w.Err(); err != nil {
		t.Fatal(err)
	}
	type row struct{ lock, signatures, linear string }
	for _, c := range []struct {
		name string
		p    eventlog.Payload
		row
	}{
		{"a push", prdomain.CommitsPushed{Repo: ship, Branch: "main", Commits: commits}, row{locked, unsigned, ""}},
		{"a push of a signed commit", prdomain.RefUpdated{Repo: ship, Ref: shipMain, SHA: pushed.SHA, Objects: pushed.Objects}, row{locked, unknown, ""}},
		{"a ref moved to GitHub's own", prdomain.RefUpdated{Repo: ship, Ref: shipMain, SHA: web}, row{locked, "", ""}},
		{"a ref moved to a merge", prdomain.RefUpdated{Repo: ship, Ref: shipMain, SHA: twice}, row{locked, "", merges}},
		{"a ref forced back", prdomain.RefUpdated{Repo: ship, Ref: shipMain, SHA: old, Force: true}, row{locked + " " + force, force, force}},
		{"a file written", prdomain.FileCommitted{Repo: ship, Branch: "main", Path: "w.txt", ContentBase64: "aGkK", Message: "Write"}, row{locked, unsigned, ""}},
		{"a file deleted", prdomain.FileDeleted{Repo: ship, Branch: "main", Path: "b.txt", SHA: gitmodel.BlobSHA("b\n"), Message: "Drop"}, row{locked, unsigned, ""}},
		{"a commit", prdomain.BranchCommitted{Repo: ship, Branch: "main", ExpectedHeadID: tip, Headline: "Commit", Additions: []prdomain.File{{Path: "g.txt", ContentBase64: "aGkK"}}}, row{locked, "", ""}},
		{"branches merged", prdomain.BranchesMerged{Repo: ship, Base: "main", Head: "side"}, row{locked, "", merges}},
		{"an unsigned branch merged", prdomain.BranchesMerged{Repo: ship, Base: "main", Head: "plain"}, row{locked, unsigned, merges}},
		{"a ref deleted", prdomain.RefDeleted{Repo: ship, Ref: gitmodel.HeadsPrefix + "old"}, row{locked + " " + gone, gone, gone}},
		{"a branch made", prdomain.RefCreated{Repo: ship, Ref: gitmodel.HeadsPrefix + "new", SHA: twice}, row{}},
	} {
		for rule, want := range map[string]string{"lock": c.lock, "signatures": c.signatures, "linear": c.linear} {
			set := map[string]prdomain.ProtectionRule{"lock": {Lock: true}, "signatures": {Signatures: true}, "linear": {LinearHistory: true}}[rule]
			l := replayed(t, w)
			if _, err := l.Append(eventlog.Draft{Actor: "alice", At: w.Now(), Payload: protect(ship, "*", set)}); err != nil {
				t.Fatal(err)
			}
			_, err := l.Append(eventlog.Draft{Actor: "bob", At: w.Now(), Payload: c.p})
			switch {
			case want == "" && err != nil:
				t.Errorf("%s under %s: %v", c.name, rule, err)
			case want == unknown && !errors.Is(err, prdomain.ErrProtectionUnmodelled):
				t.Errorf("%s under %s: %v, want a refusal by name", c.name, rule, err)
			case want != "" && want != unknown && (!errors.Is(err, prdomain.ErrBranchProtected) || prdomain.ProtectionWords(err) != want):
				t.Errorf("%s under %s: %v, want %q", c.name, rule, err, want)
			}
		}
	}
}

// TestLockHoldsWhatDeletionsAllow: a locked branch isn't deleted though its
// rule allows deletions, but by an admin the rule doesn't include; and it isn't
// renamed by one it does.
func TestLockHoldsWhatDeletionsAllow(t *testing.T) {
	t.Parallel()
	gone := prdomain.RefDeleted{Repo: ship, Ref: gitmodel.HeadsPrefix + "old"}
	renamed := prdomain.BranchRenamed{Repo: ship, Branch: "old", NewName: "renamed"}
	for _, c := range []struct {
		name, actor string
		enforced    bool
		p           eventlog.Payload
		err         error
	}{
		{"deleted by a writer", "bob", false, gone, prdomain.ErrBranchProtected},
		{"deleted by an admin", "alice", false, gone, nil},
		{"deleted by an admin, included", "alice", true, gone, prdomain.ErrBranchProtected},
		{"renamed by an admin", "alice", false, renamed, nil},
		{"renamed by an admin, included", "alice", true, renamed, prdomain.ErrProtectionUnmodelled},
	} {
		w := passing(t)
		w.Repo(ship).By("bob").CreateRef(gitmodel.HeadsPrefix+"old", "main")
		w.Do("alice", protect(ship, "old", prdomain.ProtectionRule{Lock: true, Deletions: true, EnforceAdmins: c.enforced}))
		if err := w.Err(); err != nil {
			t.Fatal(err)
		}
		w.Do(c.actor, c.p)
		if err := w.Err(); !errors.Is(err, c.err) || c.err == nil && err != nil {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
	}
}

// TestLinearHistoryNeedsAMethod: a linear history isn't asked for where the
// repository merges only by merge commits, nor are the other two methods both
// turned off under it (B3).
func TestLinearHistoryNeedsAMethod(t *testing.T) {
	t.Parallel()
	const api = "acme/api"
	no := false
	methods := func(squash, rebase *bool) orgdomain.RepoSettingsChanged {
		return orgdomain.RepoSettingsChanged{Repo: api, AllowSquashMerge: squash, AllowRebaseMerge: rebase}
	}
	do := func(ps ...eventlog.Payload) func(*story.World) {
		return func(w *story.World) {
			for _, p := range ps {
				w.Do("alice", p)
			}
		}
	}
	linear := protect(api, "main", prdomain.ProtectionRule{LinearHistory: true})
	for _, r := range []rejection{
		{"asked for with neither", do(methods(&no, &no)), "alice", linear, prdomain.ErrProtectionUnmodelled},
		{"asked for with squash", do(methods(nil, &no)), "alice", linear, nil},
		{"asked for with rebase", do(methods(&no, nil)), "alice", linear, nil},
		{"both off under it", do(linear), "alice", methods(&no, &no), orgdomain.ErrLinearHistoryStranded},
		{"the second off under it", do(linear, methods(&no, nil)), "alice", methods(nil, &no), orgdomain.ErrLinearHistoryStranded},
		{"one off under it", do(linear), "alice", methods(&no, nil), nil},
		{"both off under another rule", do(protect(api, "main", prdomain.ProtectionRule{})), "alice", methods(&no, &no), nil},
	} {
		w := base()
		r.setup(w)
		if err := w.Err(); err != nil {
			t.Fatalf("%s: setup: %v", r.name, err)
		}
		w.Do(r.actor, r.p)
		if err := w.Err(); !errors.Is(err, r.err) || r.err == nil && err != nil {
			t.Errorf("%s: %v, want %v", r.name, err, r.err)
		}
	}
}
