package prproj_test

import (
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// soup offers a twin random events about what it has: a small pool of repositories, branches
// and files, so that they meet. Most of what it offers is refused, which is a test of its own:
// a refused write leaves nothing.
type soup struct {
	*twin

	r    *rng.Source
	at   time.Time
	made map[eventlog.Type]int
	// refused is how many events were.
	refused int
}

// newSoup begins with two repositories of acme's and a fork of one, whose people and App
// may write to them. One of acme's has a merge queue, and in some worlds a push is slow to
// reach the pull requests.
func newSoup(t *testing.T, seed uint64) *soup {
	t.Helper()
	w := gateStory()
	w.Do("alice", orgdomain.RepoCreated{Owner: "acme", Name: "ops", Visibility: orgdomain.Public, AutoInit: true})
	w.Do("bob", orgdomain.RepoForked{Source: "acme/api", Owner: "bob", Name: "api"})
	w.Do("alice", prdomain.BranchProtectionRuleCreated{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{
		Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: true}, Checks: &prdomain.ChecksRule{Strict: seed%2 == 0, Required: []prdomain.RequiredCheck{{Context: "test"}}},
		Conversations: true, Signatures: seed%3 != 0,
	}})
	w.Do("alice", prdomain.BranchProtectionRuleCreated{Repo: "acme/ops", Pattern: "main", Rule: prdomain.ProtectionRule{
		Checks:     &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "test"}}},
		MergeQueue: &prdomain.MergeQueueRule{Method: gitmodel.MergeCommit, Grouping: prdomain.AllGreen, MaxBuild: 3, MinMerge: 1, MinMergeWait: 5, MaxMerge: 3, CheckTimeout: 60},
	}})
	if seed%4 > 1 { // a push takes a while to reach the pull requests it moves
		w.Do(orgdomain.HarnessActor, consistdomain.ConsistencySet{PushVisibilityDelay: new(40), MergeablePushDelay: new(2)})
	}
	events := mustEvents(t, w)
	s := &soup{twin: newTwin(t), r: rng.New(seed), made: map[eventlog.Type]int{}, at: events[len(events)-1].At}
	s.replay(events, nil)
	return s
}

func pick[T any](r *rng.Source, from ...T) T { return from[r.IntN(len(from))] }

// gone are the repositories to make again, by whom.
func (s *soup) gone() []eventlog.Draft {
	var out []eventlog.Draft
	for _, d := range []eventlog.Draft{
		{Actor: "alice", Payload: orgdomain.RepoCreated{Owner: "acme", Name: "api", Visibility: orgdomain.Public, AutoInit: true}},
		{Actor: "alice", Payload: orgdomain.RepoCreated{Owner: "acme", Name: "ops", Visibility: orgdomain.Public, AutoInit: true}},
		{Actor: "bob", Payload: orgdomain.RepoForked{Source: "acme/api", Owner: "bob", Name: "api", DefaultBranchOnly: s.r.IntN(2) == 0}},
	} {
		name := "bob/api"
		if p, ok := d.Payload.(orgdomain.RepoCreated); ok {
			name = p.Owner + "/" + p.Name
		}
		if _, there := s.org.Repo(name); !there {
			out = append(out, d)
		}
	}
	return out
}

// step offers events until the twin takes one.
func (s *soup) step() {
	s.t.Helper()
	for range 1000 {
		s.at = s.at.Add(time.Duration(s.r.IntN(2)) * time.Second)
		actor, p := s.draft()
		_, err := s.log.Append(eventlog.Draft{Actor: actor, At: s.at, Payload: p})
		if errors.Is(err, eventlog.ErrBroken) || errors.Is(err, eventlog.ErrObserver) {
			s.t.Fatalf("%s %+v: %v", p.EventType(), p, err)
		}
		if err == nil {
			s.made[p.EventType()]++
			return
		}
		s.refused++
	}
	s.t.Fatal("the twin takes nothing more")
}

func (s *soup) branch() string { return pick(s.r, "main", "feature", "a", "b", "c") }

func (s *soup) repo() string {
	return pick(s.r, "acme/api", "acme/api", "acme/api", "acme/ops", "bob/api")
}

// commit is a commit of the repository, any or a branch's tip.
func (s *soup) commit(repo string) string {
	g := s.pr.Git(repo)
	if tip, ok := g.Tip(s.branch()); ok && s.r.IntN(3) > 0 {
		return tip.SHA
	}
	if all := g.Commits(); len(all) > 0 {
		return pick(s.r, all...)
	}
	return "none"
}

func (s *soup) number(repo string) int {
	if all := s.pr.PullNumbers(repo); len(all) > 0 {
		return pick(s.r, all...)
	}
	return 1
}

func (s *soup) text() string { return fmt.Sprintf("%d\nsame\n%d\n", s.r.IntN(4), s.r.IntN(3)) }

func (s *soup) path() string { return pick(s.r, "a.txt", "b.txt", "dir/c.txt", "README.md") }

func (s *soup) draft() (actor string, p eventlog.Payload) {
	if gone := s.gone(); len(gone) > 0 && s.r.IntN(10) == 0 {
		d := pick(s.r, gone...)
		return d.Actor, d.Payload
	}
	actor, repo := pick(s.r, "alice", "alice", "bob"), s.repo()
	if s.r.IntN(2) == 0 {
		return actor, s.gitDraft(repo)
	}
	switch s.r.IntN(5) {
	case 0:
		return "ci[bot]", s.checkDraft(repo)
	case 1:
		if s.r.IntN(4) == 0 {
			return pick(s.r, "alice", "bob"), s.repoDraft(repo)
		}
	}
	return actor, s.pullDraft(repo)
}

func (s *soup) repoDraft(repo string) eventlog.Payload {
	return pick[eventlog.Payload](s.r,
		orgdomain.RepoDeleted{Repo: repo},
		prdomain.BranchProtectionRuleDeleted{Repo: repo, Pattern: "main"},
		prdomain.BranchProtectionRuleCreated{Repo: repo, Pattern: pick(s.r, "main", "*"), Rule: prdomain.ProtectionRule{
			Reviews: &prdomain.ReviewRule{Approvals: 1}, Checks: &prdomain.ChecksRule{Strict: true, Required: []prdomain.RequiredCheck{{Context: pick(s.r, "test", "lint")}}},
		}},
	)
}

func (s *soup) checkDraft(repo string) eventlog.Payload {
	sha, name := s.commit(repo), pick(s.r, "test", "lint")
	if s.r.IntN(2) == 0 {
		return prdomain.StatusPosted{Repo: repo, SHA: sha, State: pick(s.r, prdomain.StatusSuccess, prdomain.StatusFailure), Context: name}
	}
	return prdomain.CheckRunCreated{Repo: repo, HeadSHA: sha, Name: name, Status: prdomain.CheckCompleted, Conclusion: pick(s.r, prdomain.ConclusionSuccess, prdomain.ConclusionFailure)}
}

func (s *soup) pullDraft(repo string) eventlog.Payload {
	n := s.number(repo)
	base := s.branch()
	open := prdomain.PROpened{Repo: repo, Title: "Try", Base: s.branch(), Head: s.branch()}
	if repo == "acme/api" && s.r.IntN(3) == 0 {
		open.HeadRepo = "bob/api"
	}
	return pick[eventlog.Payload](s.r,
		open, open,
		prdomain.PRMerged{Repo: repo, Number: n, Method: pick(s.r, gitmodel.MergeCommit, gitmodel.Squash, gitmodel.Rebase)},
		prdomain.PRClosed{Repo: repo, Number: n},
		prdomain.PRReopened{Repo: repo, Number: n},
		prdomain.PREdited{Repo: repo, Number: n, Base: &base},
		prdomain.HeadRefDeleted{Repo: repo, Number: n},
		prdomain.ReviewSubmitted{Repo: repo, Number: n, State: prdomain.Approved},
		prdomain.ReviewSubmitted{Repo: repo, Number: n, State: prdomain.ChangesRequested, Body: "No", Comments: []prdomain.InlineComment{story.Inline(s.path(), 1, "Why?")}},
		prdomain.AutoMergeEnabled{Repo: repo, Number: n, Method: gitmodel.MergeCommit},
		prdomain.PREnqueued{Repo: "acme/ops", Number: s.number("acme/ops")},
		prdomain.PRDequeued{Repo: "acme/ops", Number: s.number("acme/ops")},
		prdomain.IssueCommentPosted{Repo: repo, Number: n, Body: "Hello"},
	)
}

func (s *soup) gitDraft(repo string) eventlog.Payload {
	branch, sha, path := s.branch(), s.commit(repo), s.path()
	g := s.pr.Git(repo)
	var had string // the blob that a contents write replaces
	if tip, ok := g.Tip(branch); ok {
		if content, there := tip.Files[path]; there {
			had = gitmodel.BlobSHA(content)
		}
	}
	push := prdomain.CommitsPushed{Repo: repo, Branch: branch, Commits: []prdomain.PushedCommit{{Message: "Push", Files: []prdomain.File{{Path: path, Content: s.text()}}}}}
	forced := push
	forced.From, forced.Force = s.branch(), true
	made := push
	made.From = s.branch()
	content := base64.StdEncoding.EncodeToString([]byte(s.text()))
	return pick[eventlog.Payload](s.r,
		push, push, push, forced, made, s.verbatim(repo, branch, sha),
		s.verbatim(repo, branch, sha),
		s.object(repo, sha),
		s.object(repo, sha),
		prdomain.FileCommitted{Repo: repo, Branch: branch, Path: path, ContentBase64: content, SHA: had, Message: "Write"},
		prdomain.FileDeleted{Repo: repo, Branch: branch, Path: path, SHA: had, Message: "Delete"},
		prdomain.RefCreated{Repo: repo, Ref: pick(s.r, "refs/tags/v1", "refs/tags/v2", "refs/heads/"+branch), SHA: sha},
		prdomain.RefUpdated{Repo: repo, Ref: pick(s.r, "refs/tags/v1", "refs/heads/"+branch), SHA: sha, Force: s.r.IntN(2) == 0},
		prdomain.RefDeleted{Repo: repo, Ref: pick(s.r, "refs/tags/v1", "refs/heads/"+branch)},
		prdomain.BranchRenamed{Repo: repo, Branch: branch, NewName: s.branch()},
		prdomain.BranchesMerged{Repo: repo, Base: branch, Head: s.branch()},
		prdomain.ForkSynced{Repo: "bob/api", Branch: branch},
		prdomain.CommitReverted{Repo: repo, Commit: s.commit(repo), Onto: "main", Branch: "undo"},
	)
}

// object makes a blob, a tree, a commit or a tag directly, of what the repository has.
func (s *soup) object(repo, sha string) eventlog.Payload {
	who := prdomain.GitSignature{Name: "Alice", Email: "alice@acme.test", Date: s.at.Format(time.RFC3339)}
	content := s.text()
	c, ok := s.pr.Git(repo).Commit(sha)
	if !ok {
		return prdomain.BlobCreated{Repo: repo, Content: ""}
	}
	return pick[eventlog.Payload](s.r,
		prdomain.BlobCreated{Repo: repo, Content: base64.StdEncoding.EncodeToString([]byte(content))},
		prdomain.TreeCreated{Repo: repo, BaseTree: c.Tree, Entries: []prdomain.TreeEntrySpec{{Path: s.path(), Mode: "100644", Type: "blob", Content: &content}}},
		prdomain.CommitCreated{Repo: repo, Message: "Made", Tree: c.Tree, Parents: []string{sha}, Author: who, Committer: who},
		prdomain.TagCreated{Repo: repo, Tag: "v1", Message: "One", Object: sha, Tagger: who},
	)
}

// verbatim is a git push of a commit on another, with its objects.
func (s *soup) verbatim(repo, branch, parent string) eventlog.Payload {
	c, ok := s.pr.Git(repo).Commit(parent)
	if !ok {
		return prdomain.CommitsPushed{Repo: repo, Branch: branch}
	}
	store := s.pr.Git(repo).Clone()
	content := s.text()
	tree, objs, err := store.BuildTree(c.Tree, []gitmodel.TreeChange{{Path: s.path(), Mode: gitmodel.ModeFile, Content: &content}})
	if err != nil {
		s.t.Fatal(err)
	}
	who := gitmodel.Signature{Name: "Bob", Email: "bob@acme.test", When: s.at}
	commit := gitmodel.NewObject(gitmodel.KindCommit, gitmodel.CommitObject{Tree: tree, Parents: []string{parent}, Author: who, Committer: who, Message: "Pushed"}.Encode())
	push := prdomain.CommitsPushed{Repo: repo, Branch: branch, SHA: commit.SHA, Force: s.r.IntN(3) == 0}
	for _, o := range append(objs, commit) {
		push.Objects = append(push.Objects, prdomain.NewPushedObject(o))
	}
	return push
}

// TestKeptStoresAreAsLoaded: after each event of random worlds, and what is refused between
// them, the git store kept of each repository is the one a load makes from the rows. In half
// the worlds they are compared only now and then, so that a store goes on through several
// events with what it kept in the middle of one.
func TestKeptStoresAreAsLoaded(t *testing.T) {
	t.Parallel()
	made, refused := map[eventlog.Type]int{}, 0
	for seed := range uint64(8) {
		s := newSoup(t, seed)
		check := func() {
			if err := prproj.CheckStores(t.Context(), s.proj, int64(s.log.Len())); err != nil {
				last := s.log.Events()[s.log.Len()-1]
				t.Fatalf("seed %d, event %d (%s): %v", seed, last.Seq, last.Type(), err)
			}
		}
		if seed%2 == 0 {
			s.After = func(eventlog.Event) { check() }
		}
		for n := range 150 {
			s.step()
			if n%25 == 24 {
				check()
			}
		}
		s.After = nil
		if got, want := s.dump(), s.rebuilt(); got != want {
			t.Fatalf("seed %d: the database isn't what a rebuild makes", seed)
		}
		// A rebuild keeps what its own ticks did.
		if err := s.proj.Rebuild(s.log.Events()); err != nil {
			t.Fatal(err)
		}
		check()
		s.step()
		check()
		for typ, n := range s.made {
			made[typ] += n
		}
		refused += s.refused
	}
	t.Logf("%d refused; %v", refused, made)
	for _, typ := range []eventlog.Type{
		prdomain.TypeCommitsPushed, prdomain.TypeFileCommitted, prdomain.TypeFileDeleted, prdomain.TypeRefCreated, prdomain.TypeRefUpdated, prdomain.TypeRefDeleted,
		prdomain.TypeBranchRenamed, prdomain.TypeBranchesMerged, prdomain.TypeForkSynced, prdomain.TypeCommitReverted, prdomain.TypeBlobCreated, prdomain.TypeTreeCreated,
		prdomain.TypeCommitCreated, prdomain.TypeTagCreated, prdomain.TypePROpened, prdomain.TypePRMerged, prdomain.TypePRReopened, prdomain.TypePREdited, prdomain.TypeHeadRefDeleted,
		orgdomain.TypeRepoDeleted, orgdomain.TypeRepoCreated, orgdomain.TypeRepoForked,
	} {
		if made[typ] == 0 {
			t.Errorf("no random world had a %s, of %v", typ, slices.Sorted(maps.Keys(made)))
		}
	}
	if refused == 0 {
		t.Error("nothing was refused")
	}
}
