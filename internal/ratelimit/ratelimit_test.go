package ratelimit

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// start is half a second into a second, so resets show their truncation.
func start() time.Time { return time.Date(2026, 12, 1, 8, 0, 0, 500_000_000, time.UTC) }

// budgets are a Limiter's on a state of its own.
type budgets struct {
	*Limiter

	t     *testing.T
	state *projection.Projection
}

func on(t *testing.T, overrides ...Override) budgets {
	t.Helper()
	p, err := projection.New(Module())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	return budgets{New(overrides...), t, p}
}

func (l budgets) use(fn func(tx projection.Tx)) {
	l.t.Helper()
	if err := l.state.Atomically(func(tx projection.Tx) error { fn(tx); return nil }); err != nil {
		l.t.Fatal(err)
	}
}

func (l budgets) Budget(s Subject, r Resource, now time.Time) (b Budget, err error) {
	l.use(func(tx projection.Tx) { b, err = l.Limiter.Budget(tx.DB, s, r, now) })
	return b, err
}

func (l budgets) Spend(s Subject, r Resource, cost int, now time.Time) (b Budget, err error) {
	l.use(func(tx projection.Tx) { b, err = l.Limiter.Spend(tx, s, r, cost, now) })
	return b, err
}

func (l budgets) Overview(s Subject, now time.Time) (all []Budget) {
	l.use(func(tx projection.Tx) { all = l.Limiter.Overview(tx.DB, s, now) })
	return all
}

func TestSpendOpensAWindowThatResets(t *testing.T) {
	t0 := start()
	l := on(t)
	u := Subject{Kind: User, Key: "alice"}
	b, err := l.Budget(u, Core, t0)
	if err != nil {
		t.Fatal(err)
	}
	// Unspent: full, and the reset an hour from now, whole seconds.
	if b.Limit != 5000 || b.Used != 0 || !b.Reset.Equal(t0.Add(time.Hour).Truncate(time.Second)) {
		t.Fatalf("unspent: %+v", b)
	}
	// A cost of 0 opens no window: the reset still moves with the clock.
	if _, err := l.Spend(u, Core, 0, t0); err != nil {
		t.Fatal(err)
	}
	if b, _ := l.Budget(u, Core, t0.Add(time.Minute)); !b.Reset.Equal(t0.Add(time.Hour + time.Minute).Truncate(time.Second)) {
		t.Fatalf("after a free request: %+v", b)
	}
	if _, err := l.Spend(u, Core, 1, t0); err != nil {
		t.Fatal(err)
	}
	b, err = l.Spend(u, Core, 2, t0.Add(30*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	// The window opened at the first spend and keeps its reset.
	if b.Used != 3 || b.Remaining() != 4997 || !b.Reset.Equal(t0.Add(time.Hour).Truncate(time.Second)) {
		t.Fatalf("spent: %+v", b)
	}
	// Another resource and another caller have their own budgets.
	if g, _ := l.Budget(u, GraphQL, t0); g.Used != 0 {
		t.Errorf("graphql: %+v", g)
	}
	if o, _ := l.Budget(Subject{Kind: User, Key: "bob"}, Core, t0); o.Used != 0 {
		t.Errorf("bob: %+v", o)
	}
	// At the reset the window closes and the budget is full.
	if b, _ := l.Budget(u, Core, t0.Add(time.Hour)); b.Used != 0 {
		t.Errorf("after the reset: %+v", b)
	}
}

func TestSpendPastTheLimitIsRefused(t *testing.T) {
	t0 := start()
	l := on(t)
	a := Subject{Kind: Anonymous, Key: "192.0.2.1"}
	if _, err := l.Spend(a, Core, 60, t0); err != nil {
		t.Fatal(err)
	}
	b, err := l.Spend(a, Core, 1, t0)
	if !errors.Is(err, ErrExceeded) || b.Used != 60 || b.Remaining() != 0 {
		t.Fatalf("over the limit: %+v, %v", b, err)
	}
	// Anonymous code_search is the core counter (observed).
	if cs, _ := l.Budget(a, CodeSearch, t0); cs.Used != 60 || cs.Limit != 60 {
		t.Errorf("code_search: %+v", cs)
	}
	// An anonymous caller has no GraphQL points and no source_import.
	if g, _ := l.Budget(a, GraphQL, t0); g.Limit != 0 {
		t.Errorf("graphql: %+v", g)
	}
	if _, err := l.Budget(a, SourceImport, t0); !errors.Is(err, ErrNoResource) {
		t.Errorf("source_import: %v", err)
	}
}

func TestOverviewIsGitHubsOrder(t *testing.T) {
	t0 := start()
	l := on(t)
	got := make([]Resource, 0, 5)
	for _, b := range l.Overview(Subject{Kind: Anonymous, Key: "x"}, t0) {
		got = append(got, b.Resource)
	}
	want := []Resource{CodeSearch, Core, GraphQL, IntegrationManifest, Search}
	if len(got) != len(want) {
		t.Fatalf("anonymous: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("anonymous: %v, want %v", got, want)
		}
	}
	if n := len(l.Overview(Subject{Kind: User, Key: "x"}, t0)); n != 15 {
		t.Errorf("a user has %d resources, want 15", n)
	}
	// Search resets each minute.
	if b, _ := l.Budget(Subject{Kind: User, Key: "x"}, Search, t0); !b.Reset.Equal(t0.Add(time.Minute).Truncate(time.Second)) {
		t.Errorf("search: %+v", b)
	}
}

func TestOverrides(t *testing.T) {
	t0 := start()
	l := on(t, Raised(1<<20)...)
	a := Subject{Kind: Anonymous, Key: "x"}
	if n, _ := l.Limit(Anonymous, Core); n != 1<<20 {
		t.Errorf("core: %d", n)
	}
	// The alias follows its counter.
	if b, _ := l.Budget(a, CodeSearch, t0); b.Limit != 1<<20 {
		t.Errorf("code_search: %+v", b)
	}
	if n, _ := l.Limit(User, Search); n != 1<<20 {
		t.Errorf("search: %d", n)
	}
	if n, _ := l.Limit(User, SourceImport); n != 100 {
		t.Errorf("source_import is untouched: %d", n)
	}
}

func TestSetHeaders(t *testing.T) {
	h := http.Header{}
	SetHeaders(h, Budget{Resource: Core, Limit: 5000, Used: 7, Reset: time.Unix(1796116323, 0)})
	for k, v := range map[string]string{
		"X-Ratelimit-Limit": "5000", "X-Ratelimit-Remaining": "4993", "X-Ratelimit-Used": "7",
		"X-Ratelimit-Reset": "1796116323", "X-Ratelimit-Resource": "core",
	} {
		if got := h.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
}
