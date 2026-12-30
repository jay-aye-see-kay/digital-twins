package agreement

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/readtrace"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// withoutConditions is a trace with tr's statements and none of its Go-side
// conditions: what a handler that read the clock behind the twin's back
// would have recorded.
func withoutConditions(tr *readtrace.Trace) *readtrace.Trace {
	out := readtrace.New()
	for _, r := range tr.Reads() {
		out.AddRead(r.Query, r.Args, r.Rows, r.EOF)
	}
	return out
}

// TestCrossCheckCatchesAnUntracedInput is the bypass test (card 060): REST
// 2026-03-10 is refused until its release date, which only the clock says,
// in Go. A trace that missed that read holds across the release, every
// statement returning the rows it read, so check would skip the cell, or
// answer its read from the record: the cross-check of the verify tier is
// what fails. The trace the twin really records doesn't hold.
func TestCrossCheckCatchesAnUntracedInput(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	owner := viewerNamed(world.Owner)
	const path = "/repos/acme/api"
	ask := func(answer *carry) (response, *cellTrace) {
		t.Helper()
		cl := en.client(t, "2026-03-10", 100)
		cl.cell, cl.carry = &cellTrace{}, answer
		return cl.get(owner, path), cl.cell
	}
	en.memo, en.states = newMemo(), newStateCheck()
	before, rec := ask(nil)
	if before.status != http.StatusBadRequest || len(rec.reqs) != 1 {
		t.Fatalf("before the release: %d %s (%d requests), want 400", before.status, trim(before.raw), len(rec.reqs))
	}
	traced := rec.reqs[0].trace
	if !strings.Contains(traced.String(), "the clock is before 2026-03-10") {
		t.Fatalf("the trace doesn't record the version's date: %s", traced)
	}
	blind := &cellTrace{reqs: []reqRecord{rec.reqs[0]}}
	blind.reqs[0].trace = withoutConditions(traced)

	en.memo, en.states = nil, nil
	en.advance(70 * 24 * time.Hour)
	en.memo, en.states = newMemo(), newStateCheck()

	if why := en.states.holds(t, en, cast{}, rec); !strings.Contains(why, "no longer the clock") {
		t.Errorf("after the release, the real trace: %q, want the clock to stop it holding", why)
	}
	if why := en.states.holds(t, en, cast{}, blind); why != "" {
		t.Fatalf("the trace without the clock doesn't hold: %s", why)
	}
	// check would answer from the record: the refusal, which is wrong now.
	cy := &carry{prev: map[memoKey]reqRecord{blind.reqs[0].key: blind.reqs[0]}, answer: true, label: "the bypass"}
	if stale, _ := ask(cy); stale.status != http.StatusBadRequest {
		t.Errorf("check answered from the record %d, want the recorded 400", stale.status)
	}
	// verify sends it, and the cross-check names what changed.
	after, now := ask(nil)
	if after.status != http.StatusOK {
		t.Fatalf("after the release: %d %s, want 200", after.status, trim(after.raw))
	}
	d := blind.differs(now)
	if !strings.Contains(d, "answers differently; its trace held") || !strings.Contains(d, path) {
		t.Errorf("the cross-check says %q", d)
	}
	if d := rec.differs(now); d == "" {
		t.Error("the cross-check passes a changed answer")
	}
}

// TestTraceRecordsTheCommentMemo: a review comment read twice in one
// request is read once (prproj.Memo, card 062), and the request's trace has
// the rows of that one read, so an edit to the comment stops it holding.
func TestTraceRecordsTheCommentMemo(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	owner := viewerNamed(world.Owner)
	list := en.client(t, "", 100).get(owner, "/repos/acme/api/pulls/comments")
	items, _ := list.body.([]any)
	if list.status != http.StatusOK || len(items) == 0 {
		t.Fatalf("acme/api's review comments: %d %s", list.status, trim(list.raw))
	}
	first, _ := items[0].(map[string]any)
	id := int64(num(first["id"]))
	author, _ := first["user"].(map[string]any)["login"].(string)
	prURL, _ := first["pull_request_url"].(string)
	number := prURL[strings.LastIndex(prURL, "/")+1:]

	ctx := prproj.WithMemo(context.Background())
	tr := readtrace.New()
	var bodies []string
	if err := en.tw.Traced(tr, func() error {
		for range 2 {
			c, err := en.tw.Pulls().ReviewCommentByID(ctx, prproj.Viewer(owner.Login), id)
			if err != nil {
				return err //nolint:wrapcheck // a test
			}
			bodies = append(bodies, c.Body)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if tr.Why() != "" || len(tr.Reads()) == 0 || bodies[0] != bodies[1] {
		t.Fatalf("the trace: %s; bodies %q", tr, bodies)
	}
	again := readtrace.New()
	if err := en.tw.Traced(again, func() error {
		_, err := en.tw.Pulls().ReviewCommentByID(context.Background(), prproj.Viewer(owner.Login), id)
		return err //nolint:wrapcheck // a test
	}); err != nil {
		t.Fatal(err)
	}
	if len(again.Reads()) != len(tr.Reads()) {
		t.Errorf("read twice with the memo, %d statements; once without, %d", len(tr.Reads()), len(again.Reads()))
	}
	verify := func() string {
		t.Helper()
		why, err := en.tw.Verify(context.Background(), tr, readtrace.NewSeen())
		if err != nil {
			t.Fatal(err)
		}
		return why
	}
	if why := verify(); why != "" {
		t.Fatalf("the trace doesn't hold where it was made: %s", why)
	}
	en.appendEvents(eventlog.By(author, prdomain.ReviewCommentEdited{Repo: "acme/api", Number: numberOf(t, number), Comment: id, Body: "edited"}))
	if why := verify(); !strings.Contains(why, "the rows of") {
		t.Errorf("after the comment is edited: %q", why)
	}
}

// TestACellBeyondVerifyComesOutAsItDid: a cell that only the exhaustive matrix
// compares has the outcome of its last run while its read traces hold, failed or
// passed, and runs again once they don't, or if that run didn't finish.
func TestACellBeyondVerifyComesOutAsItDid(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	dana := viewerNamed("dana")
	p, ch := part{size: 1}, newChain()
	look := func() traced {
		t.Helper()
		en.memo, en.states = newMemo(), newStateCheck()
		return tracedCell(t, en.client(t, "", p.size), cast{}, ch, "user", dana, "alice", p)
	}
	ask := func() *cellTrace {
		cl := en.client(t, "", p.size)
		cl.cell = &cellTrace{}
		cl.get(dana, "/users/alice")
		return cl.cell
	}
	if x := look(); x.same || x.skip || !x.beyond {
		t.Fatalf("with no record: %+v", x)
	}
	look().came(ask(), false, false, false, 1)
	if x := look(); !x.same || !x.prev.failed || x.prev.requests != 1 || x.skip {
		t.Errorf("after it failed: %+v", x)
	}
	en.memo, en.states = nil, nil
	en.appendEvents(eventlog.By("alice", orgdomain.UserProfileChanged{Login: "alice", Bio: new("New")}))
	x := look()
	if x.same {
		t.Error("what it read changed, and it would come out as it did")
	}
	x.came(ask(), true, false, false, 1)
	if x := look(); !x.same || x.prev.failed {
		t.Errorf("after it passed: %+v", x)
	}
	look().came(nil, false, false, false, 1)
	if x := look(); x.same || x.prev != nil {
		t.Errorf("after a run that didn't finish: %+v", x)
	}
}
