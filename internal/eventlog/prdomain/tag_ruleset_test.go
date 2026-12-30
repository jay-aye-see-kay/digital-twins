package prdomain_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains/domainstest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// Card 236: rulesets about tags (docs/rulesets.md#tags). All of it is believed.

// onTags is an active ruleset on the tags a pattern names, bob always past it.
func onTags(rules prdomain.RulesetRules, include string) prdomain.Ruleset {
	return prdomain.Ruleset{Target: prdomain.TargetTag, Enforcement: prdomain.EnforcementActive, Include: []string{include}, Rules: rules, Bypass: letPast(prdomain.BypassAlways, "bob")}
}

// Which refs a ruleset about tags matches, beside one about branches: neither ever
// matches the other's, whatever they are called.
func TestMatchingTagRulesets(t *testing.T) {
	t.Parallel()
	w := base()
	r := w.Repo(rulesetRepo).By("alice")
	r.Ruleset("tags", onTags(prdomain.RulesetRules{}, prdomain.RefAll)).
		Ruleset("versions", onTags(prdomain.RulesetRules{}, "refs/tags/v*")).
		Ruleset("branches", onEvery(prdomain.RulesetRules{}))
	d := replayed(t, w)
	for ref, want := range map[string][]string{
		"refs/tags/v1": {"tags", "versions"}, "refs/tags/v1/rc": {"tags"}, "refs/tags/main": {"tags"},
		"refs/heads/v1": {"branches"}, "refs/heads/main": {"branches"}, "refs/notes/v1": nil,
	} {
		var got []string
		for _, x := range d.PR.MatchingRulesets(rulesetRepo, ref) {
			got = append(got, x.Ruleset.Name)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", ref, got, want)
		}
	}
}

// TestTagsUnderRulesets: what each rule refuses of a tag made, moved and deleted, for
// an admin and an App, and nothing for the bypass actor. A tag moved is asked about
// as a branch is; a new one about the commits no branch has (R154), whatever its own
// signature (R155); and an annotated one moved forward isn't known to be forced
// (R153).
func TestTagsUnderRulesets(t *testing.T) { //nolint:funlen,gocognit // a table, each row asked as three actors
	t.Parallel()
	w := passing(t)
	heads(w)
	r := w.Repo(ship).By("alice")
	first := r.RefSHA("main")
	w.Do("bob", prdomain.RefCreated{Repo: ship, Ref: "refs/tags/v1", SHA: first})
	r.AnnotatedTag("v2", "main", "Two").AnnotatedTag("next", "plain", "Next").AnnotatedTag("nested", "refs/tags/next", "Next, again")
	blob, ok := gitmodel.NewObject("blob", []byte("hi\n")), true
	w.Do("bob", prdomain.BlobCreated{Repo: ship, Content: "aGkK"})
	w.Do("bob", prdomain.TagCreated{Repo: ship, Tag: "blob", Message: "A blob", Object: blob.SHA, Tagger: prdomain.GitSignature{Name: "Bob", Email: "bob@example.com", Date: "2026-01-01T00:00:00Z"}})
	var ofBlob string
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	if p, is := events[len(events)-1].Payload.(prdomain.TagCreated); is {
		store := gitmodel.NewStore()
		if err := store.PutObject(blob); err != nil {
			t.Fatal(err)
		}
		objs, err := p.Build(store)
		if ok = err == nil; ok {
			ofBlob = objs[len(objs)-1].SHA
		}
	}
	if !ok || ofBlob == "" {
		t.Fatal("no tag of a blob")
	}
	r.Branch("gone").From("plain").By("bob").Push(story.Commit("Gone").File("g.txt", "g\n"))
	gone, plain, web := r.RefSHA("gone"), r.RefSHA("plain"), r.RefSHA("web")
	next, nested := r.RefSHA("refs/tags/next"), r.RefSHA("refs/tags/nested")
	w.Do("bob", prdomain.RefCreated{Repo: ship, Ref: "refs/tags/kept", SHA: gone})
	w.Do("bob", prdomain.RefDeleted{Repo: ship, Ref: gitmodel.HeadsPrefix + "gone"})
	w.Do("bob", prdomain.RefDeleted{Repo: ship, Ref: gitmodel.HeadsPrefix + "signed"})

	create := func(sha string) eventlog.Payload {
		return prdomain.RefCreated{Repo: ship, Ref: "refs/tags/new", SHA: sha}
	}
	move := func(tag, sha string) eventlog.Payload {
		return prdomain.RefUpdated{Repo: ship, Ref: "refs/tags/" + tag, SHA: sha, Force: true}
	}
	remove := prdomain.RefDeleted{Repo: ship, Ref: "refs/tags/v1"}
	signedOne := made(w, "x", aPerson(), signed())
	signedOne.Ref = "refs/tags/new"
	const noCreation, noUpdate, noForce, noDeletion = "Cannot create ref due to creations being restricted.", "Cannot update this protected ref.", "Cannot force-push to this branch", "Cannot delete this branch"
	type rules = prdomain.RulesetRules
	update := &prdomain.UpdateRule{}
	sets := []struct {
		name  string
		rules rules
	}{{"creation", rules{Creation: true}}, {"update", rules{Update: update}}, {"deletion", rules{Deletion: true}}, {"force", rules{NonFastForward: true}}, {"signatures", signedRules()}}
	under := map[string]*domainstest.Old{}
	for _, s := range sets {
		r.Ruleset("tags", onTags(s.rules, prdomain.RefAll))
		under[s.name] = replayed(t, w)
	}
	r.Ruleset("tags", onTags(rules{Update: update, NonFastForward: true, Signatures: true}, prdomain.RefAll))
	under["three"] = replayed(t, w)
	r.Ruleset("tags", onEvery(rules{Creation: true, Update: update, Deletion: true, NonFastForward: true, Signatures: true}))
	under["branches"] = replayed(t, w)

	for _, c := range []struct {
		name string
		p    eventlog.Payload
		want map[string]string // by the ruleset, "" for one that takes it
	}{
		{"made at a branch's tip", create(plain), map[string]string{"creation": noCreation}},
		{"made annotated, at a branch's tip", create(next), map[string]string{"creation": noCreation}},
		{"made at a commit only a tag has", create(gone), map[string]string{"creation": noCreation, "signatures": prdomain.MsgUnsigned}},
		{"made at someone's signed commit", signedOne, map[string]string{"creation": noCreation, "signatures": "?"}},
		{"made on a blob", create(ofBlob), map[string]string{"creation": noCreation}},
		{"moved forward", move("v1", plain), map[string]string{"update": noUpdate, "signatures": prdomain.MsgUnsigned}},
		{"moved to GitHub's commit", move("v1", web), map[string]string{"update": noUpdate}},
		{"moved back", move("kept", first), map[string]string{"update": noUpdate, "force": noForce}},
		{"moved across", move("kept", web), map[string]string{"update": noUpdate, "force": noForce}},
		{"moved to an annotated tag, forward", move("v1", nested), map[string]string{"update": noUpdate, "force": "?", "signatures": prdomain.MsgUnsigned}},
		{"an annotated tag moved forward", move("v2", next), map[string]string{"update": noUpdate, "force": "?", "signatures": prdomain.MsgUnsigned}},
		{"an annotated tag moved to its own commit", move("v2", first), map[string]string{"update": noUpdate, "force": "?"}},
		{"an annotated tag moved back", move("next", first), map[string]string{"update": noUpdate, "force": noForce}},
		{"moved to a blob", move("v1", ofBlob), map[string]string{"update": noUpdate, "force": noForce}},
		{"deleted", remove, map[string]string{"deletion": noDeletion}},
	} {
		for name, d := range under {
			want := c.want[name]
			if name == "three" {
				var words []string
				for _, one := range []string{"update", "force", "signatures"} {
					switch v := c.want[one]; {
					case v == "?" || want == "?":
						want = "?"
					case v != "":
						words = append(words, v)
						want = violationsFound(words...)
					}
				}
			} else if want != "" && want != "?" {
				want = violationsFound(want)
			}
			for actor, want := range map[string]string{"alice": want, "helper[bot]": want, "bob": ""} {
				if got := told(d, w, actor, c.p); got != want {
					t.Errorf("%s under %s: %s is told %q, want %q", c.name, name, actor, got, want)
				}
			}
		}
	}
}

// TestTagsMadeTogether: a tag written with the branch that brings its commits is
// asked about them all the same, in either order, and the next write isn't (R130).
func TestTagsMadeTogether(t *testing.T) {
	t.Parallel()
	w := passing(t)
	w.Repo(ship).By("alice").Ruleset("signed", onTags(signedRules(), "refs/tags/v*"))
	brought := made(w, "new", aPerson())
	at := func(ref string) eventlog.Payload {
		return prdomain.RefCreated{Repo: ship, Ref: ref, SHA: brought.SHA, Objects: brought.Objects}
	}
	branch, free, held := at("refs/heads/new"), at("refs/tags/free"), at("refs/tags/v1")
	for _, c := range []struct {
		name   string
		writes [][]eventlog.Payload
		held   bool // the last write
	}{
		{"after the branch", [][]eventlog.Payload{{branch, held}}, true},
		{"after the branch and a tag", [][]eventlog.Payload{{branch, free, held}}, true},
		{"before the branch", [][]eventlog.Payload{{held, branch}}, true},
		{"by the next write", [][]eventlog.Payload{{branch, free}, {at("refs/heads/more"), held}}, false},
	} {
		l := replayed(t, w)
		var err error
		for _, ps := range c.writes {
			prdomain.WriteTogether(ps, false)
			for _, p := range ps {
				if err == nil {
					_, err = l.Append(eventlog.Draft{Actor: "carol", At: w.Now(), Payload: p})
				}
			}
		}
		if refused := errors.Is(err, prdomain.ErrBranchProtected); refused != c.held || !refused && err != nil {
			t.Errorf("%s: %v, want it held: %t", c.name, err, c.held)
		}
	}
}

// A role lets past a tag's rulesets as a branch's, and an edit may turn a ruleset
// from branches to tags, its ID kept.
func TestTagRulesetEdited(t *testing.T) {
	t.Parallel()
	w := base()
	r := w.Repo(rulesetRepo).By("alice")
	set := onEvery(prdomain.RulesetRules{Creation: true})
	r.Ruleset("r", set)
	was := replayed(t, w).PR.Rulesets(rulesetRepo)[0].ID
	set.Target, set.Bypass = prdomain.TargetTag, []prdomain.BypassActor{{Role: orgdomain.Admin, Mode: prdomain.BypassAlways}}
	r.Ruleset("r", set)
	d := replayed(t, w)
	if got := d.PR.Rulesets(rulesetRepo)[0]; got.ID != was || got.Ruleset.Target != prdomain.TargetTag {
		t.Errorf("edited: %+v, was %d", got, was)
	}
	main := r.RefSHA("main")
	for _, c := range []struct{ actor, ref, want string }{
		{"alice", "refs/tags/v1", ""},
		{"bob", "refs/tags/v1", violationsFound("Cannot create ref due to creations being restricted.")},
		{"bob", "refs/heads/v1", ""},
		{"bob", "refs/notes/v1", ""},
	} {
		if got := told(d, w, c.actor, prdomain.RefCreated{Repo: rulesetRepo, Ref: c.ref, SHA: main}); got != c.want {
			t.Errorf("%s makes %s: %q, want %q", c.actor, c.ref, got, c.want)
		}
	}
}
