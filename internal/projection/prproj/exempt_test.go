package prproj_test

import (
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// TestExemptReadsBeforeAPush: until a push reaches the pull request, someone exempt
// reads the state of the head it had, as everyone does.
func TestExemptReadsBeforeAPush(t *testing.T) {
	t.Parallel()
	w, api, _ := askedWorld(prdomain.ProtectionRule{})
	w.Delays(consistdomain.Settings{PushVisibilityDelay: 2, MergeablePushDelay: 1})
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
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	tw := newTwin(t)
	tw.replay(events, func(_ int, ev eventlog.Event) { tw.Now = ev.At })
	pushed := tw.Now
	for _, c := range []struct {
		after      time.Duration
		bob, carol string
	}{{0, "CLEAN", "BLOCKED"}, {2 * time.Second, "UNKNOWN", "UNKNOWN"}, {3 * time.Second, "BLOCKED", "BLOCKED"}} {
		tw.Now = pushed.Add(c.after)
		for login, want := range map[string]string{"bob": c.bob, "carol": c.carol} {
			p, err := prproj.NewReader(tw.proj, orgproj.NewReader(tw.proj)).Pull(t.Context(), orgproj.Viewer(login), "acme/api", 1)
			if err != nil || p.MergeState() != want {
				t.Errorf("%s after the push, to %s: %s, %v, want %s", c.after, login, p.MergeState(), err, want)
			}
		}
	}
}
