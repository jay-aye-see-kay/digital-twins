package prproj_test

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// secondPattern is a rule's that matches no branch: its settings are main's
// second layer here, as nothing makes a ruleset yet.
const secondPattern = "second/*"

// twoLayers is the module with one more system, which gives every main that has
// a layer the second rule as another. branch_layers takes it away each tick, as
// that rule isn't main's, so the systems below read what this one puts back.
type twoLayers struct{ *prproj.Module }

func (m twoLayers) Systems() []projection.System {
	systems := m.Module.Systems()
	i := slices.IndexFunc(systems, func(s projection.System) bool { return s.Name == "branch_layers" })
	return slices.Insert(systems, i+1, projection.System{Name: "second layer", Run: func(ctx context.Context, tx *sql.Tx, _ eventlog.Event) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO branch_layers (repo_id, branch, rule_id, approvals, dismiss_stale, code_owners, last_push, checks, strict, conversations, signatures, lock)
			SELECT l.repo_id, l.branch, r.id, r.approvals, r.dismiss_stale, r.code_owners, r.last_push, r.checks, r.strict, r.conversations, r.signatures, r.lock
			FROM branch_layers l JOIN branch_rules r ON r.repo_id = l.repo_id AND r.pattern = ?1 WHERE l.branch = 'main'
			ON CONFLICT DO NOTHING`, secondPattern)
		return err //nolint:wrapcheck // a test
	}})
}

func newTwoLayerTwin(t *testing.T) *twin {
	t.Helper()
	w := &twin{t: t}
	l, err := eventlog.New(nil, func() []eventlog.Domain {
		ds := domains.All()
		if w.pr == nil { // the log's own, as newTwin has it
			w.pr, _ = ds[1].(*prdomain.Domain)
		}
		return ds
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := projection.New(orgproj.New(), consistproj.New(), twoLayers{prproj.New()}, faultproj.New())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Error(err)
		}
	})
	l.Subscribe(p)
	p.Bind(func() (time.Time, error) { return w.now, nil })
	w.log, w.proj = l, p
	return w
}

// layers are acme/api main's in the domain, with the second rule after its own.
func (w *twin) layers() []prdomain.Layer {
	layers := w.pr.Layers("acme/api", "main")
	for _, r := range w.pr.Rules("acme/api") {
		if r.Pattern == secondPattern && len(layers) > 0 {
			layers = append(layers, prdomain.ProtectionLayer(r.ID, r.Pattern, r.Rule))
		}
	}
	return layers
}

// checkLayers compares main's layers, what they ask together and what that makes
// of acme/api#1, in the domain and the projection.
func (w *twin) checkLayers(what string) {
	w.t.Helper()
	bit := func(b bool) int { return map[bool]int{true: 1}[b] }
	layers := w.layers()
	reader := orgproj.NewReader(w.proj)
	repo, err := reader.Repo(w.t.Context(), "alice", "acme/api")
	if err != nil {
		w.t.Fatal(err)
	}
	_, got, err := prproj.NewReader(w.proj, reader).LayersFor(w.t.Context(), "alice", repo, "main")
	if err != nil || len(got) != len(layers) || len(got) > 0 && !reflect.DeepEqual(got, layers) {
		w.t.Fatalf("%s: layers:\nprojection %+v (%v)\ndomain     %+v", what, got, err, layers)
	}
	a, want := prdomain.AsksOf(layers), []string(nil)
	if len(layers) > 0 {
		want = []string{fmt.Sprint(a.Approvals, bit(a.DismissStale), bit(a.CodeOwners), bit(a.LastPush), bit(a.Checks), bit(a.Strict), bit(a.Conversations), bit(a.Signatures), bit(a.Lock))}
	}
	if got := w.strings(`SELECT concat_ws(' ', approvals, dismiss_stale, code_owners, last_push, checks, strict, conversations, signatures, lock)
		FROM branch_asks WHERE branch = 'main'`); !sameStrings(got, want) {
		w.t.Fatalf("%s: asks: projection %v, domain %v", what, got, want)
	}
	p, ok := w.pr.PullUnder("acme/api", 1, layers)
	if !ok {
		return
	}
	verdict := fmt.Sprintf("%s/%d%s/%s%d%d%d%s", p.Decision.Value, bit(p.Decision.Asked), p.Decision.Unknown, p.ChecksGate, bit(a.Strict && !p.BaseInHead), bit(p.ConversationsOpen), bit(p.BaseLocked), p.Signatures)
	if got := w.pull(`COALESCE(p.review_decision, '') || '/' || p.review_asked || p.review_unknown || '/' || COALESCE(p.checks_gate, '') || p.checks_behind || p.conversations_open || p.base_locked || p.signatures`); got != verdict {
		w.t.Fatalf("%s: #1: projection %q, domain %q", what, got, verdict)
	}
}

// TestTwoLayersAgree: under each pair of rules, the domain and the projection
// have the same layers and make the same of a pull request with something for
// each block to hold.
func TestTwoLayersAgree(t *testing.T) {
	t.Parallel()
	w, api, pr := askedWorld(asking(1, false, false, false))
	api.Protect(secondPattern, asking(1, false, false, false))
	app := w.Org("tools", "alice").App("ci", "CI")
	pr.By("erin").Approve("")
	pr.By("carol").ReviewComment("", story.Inline("a.go", 1, "Why?"))
	api.Status(api.RefSHA("feature"), "passed").By("bob").Success()
	api.Branch("main").By("alice").Push(story.Commit("Base").File("z.txt", "zz\n"))
	strict := checking("passed")
	strict.Checks.Strict = true
	id := app.ID()
	pinned := prdomain.ProtectionRule{Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "passed", AppID: &id}}}}
	rules := []prdomain.ProtectionRule{
		{},
		asking(2, false, false, true),
		asking(0, true, false, false),
		asking(1, false, true, false),
		strict,
		pinned,
		checking("passed", "missing"),
		{Conversations: true, Lock: true},
		{Signatures: true, LinearHistory: true},
	}
	for _, a := range rules {
		for _, b := range rules {
			api.By("alice").Protect("main", a)
			api.By("alice").Protect(secondPattern, b)
		}
	}
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	tw := newTwoLayerTwin(t)
	tw.replay(events, func(i int, ev eventlog.Event) {
		tw.now = ev.At
		if i > 20 {
			tw.checkLayers(fmt.Sprintf("event %d (%s)", i+1, ev.Type()))
		}
	})
	if n := len(tw.layers()); n != 2 {
		t.Errorf("main ends with %d layers, want 2", n)
	}
}

// TestTwoLayersHoldAPull is what a pull request reads under two layers: the
// strictest of each.
func TestTwoLayersHoldAPull(t *testing.T) {
	t.Parallel()
	w, api, pr := askedWorld(asking(1, false, false, false))
	api.By("alice").Protect(secondPattern, asking(2, false, false, true))
	tw := newTwoLayerTwin(t)
	applied := 0
	want := func(step, verdict string) {
		t.Helper()
		events, err := w.Events()
		if err != nil {
			t.Fatal(err)
		}
		tw.replay(events[applied:], func(_ int, ev eventlog.Event) { tw.now = ev.At })
		applied = len(events)
		if got := tw.pull(`COALESCE(p.review_decision, '') || ' ' || COALESCE(p.checks_gate, '-')`); got != verdict {
			t.Errorf("%s: %q, want %q", step, got, verdict)
		}
	}
	pr.By("erin").Approve("")
	want("one approval of the two the second asks for", "REVIEW_REQUIRED -")
	pr.By("carol").Approve("")
	want("two", "APPROVED -")
	api.Branch("feature").By("bob").Push(story.Commit("More").File("b.txt", "b\n"))
	want("a push, which the second dismisses approvals for", "REVIEW_REQUIRED -")
	api.By("alice").Protect("main", checking("a")).Protect(secondPattern, checking("b"))
	api.Status(api.RefSHA("feature"), "a").By("bob").Success()
	want("the check of one", " blocked")
	api.Status(api.RefSHA("feature"), "b").By("bob").Success()
	want("and of the other", " -")
}
