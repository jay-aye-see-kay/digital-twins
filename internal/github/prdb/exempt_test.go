package prdb_test

import (
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/consistency"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// TestExemptReadsBeforeAPush: until a push reaches the pull request, someone exempt
// reads the state of the head it had, as everyone does.
func TestExemptReadsBeforeAPush(t *testing.T) {
	t.Parallel()
	w, api, _ := askedWorld(prdomain.ProtectionRule{})
	w.Delays(consistency.Settings{PushVisibilityDelay: 2, MergeablePushDelay: 1})
	set := func(name, context string, by ...prdomain.BypassActor) {
		api.By("alice").Ruleset(name, prdomain.Ruleset{
			Enforcement: prdomain.EnforcementActive, Include: []string{prdomain.RefDefaultBranch}, Bypass: by,
			Rules: prdomain.RulesetRules{Checks: &prdomain.RulesetChecks{Required: []prdomain.RequiredCheck{{Context: context}}}},
		})
	}
	set("a", "missing", prdomain.BypassActor{User: "bob", Mode: prdomain.BypassExempt})
	set("b", "passed")
	api.Status(api.RefSHA("feature"), "passed").By("bob").Success()
	w.Wait(time.Minute)
	api.Branch("feature").By("bob").Push(story.Commit("More").File("n.txt", "n\n"))
	writes, err := w.Writes()
	if err != nil {
		t.Fatal(err)
	}
	tw := newTwin(t)
	tw.redo(writes, func(_ int, wr write.Write) { tw.Now = wr.At })
	pushed := tw.Now
	for _, c := range []struct {
		after      time.Duration
		bob, carol string
	}{{0, "CLEAN", "BLOCKED"}, {2 * time.Second, "UNKNOWN", "UNKNOWN"}, {3 * time.Second, "BLOCKED", "BLOCKED"}} {
		tw.Now = pushed.Add(c.after)
		for login, want := range map[string]string{"bob": c.bob, "carol": c.carol} {
			p, err := prdb.NewReader(tw.state, orgdb.NewReader(tw.state)).Pull(t.Context(), orgdb.Viewer(login), "acme/api", 1)
			if err != nil || p.MergeState() != want {
				t.Errorf("%s after the push, to %s: %s, %v, want %s", c.after, login, p.MergeState(), err, want)
			}
		}
	}
}
