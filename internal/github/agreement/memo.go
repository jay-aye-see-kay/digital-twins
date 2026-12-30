package agreement

import (
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"strings"
	"sync"

	"github.com/jay-aye-see-kay/digital-twins/internal/readtrace"
)

// The memo of responses (card 058). A third of the base world's requests,
// and a quarter of a change step's, repeated one already made in the same
// state of the twin: the anonymous caller's stand-in sends erin's GraphQL
// again, a variant's GraphQL query is another's, a read that doesn't
// paginate is the same request at page size 1 as at 100, and several
// entities read the same pull request. A comparison is a function of the
// two responses, so the second asking learns nothing the first didn't.
//
// A memo answers only within one state of the twin, so it can never serve a
// stale answer: the pool (twins) keeps one per number of steps made, and a
// twin is given the memo of its state only after it has made its steps
// (borrow). All the twins a pool has after n steps are in the same state:
// the same events, appended on the same manual clock. A request that could
// change the state (anything but a GET, or a GraphQL query, to the API) is
// never memoised, and on a twin that has a memo it fails the test.
//
// The key is the whole request as send makes it: the method, the path and
// query, the token, the API version and the body. Each asking gets a copy of
// the bytes, decoded afresh, so no caller sees another's changes.
//
// What a read spends is the rate-limit budget and the fault rules' call
// counts. The harness raises every budget (ratelimit.Raised), so no read is
// refused for want of one, and no agreement test scripts a fault. The headers
// that report the spending (X-RateLimit-*, X-GitHub-Request-Id) differ
// between the twins of a state, and no comparison reads them; a read of the
// budget itself (GET /rate_limit, GraphQL's rateLimit) is never memoised.
type memo struct {
	mu   sync.Mutex
	seen map[memoKey]*memoEntry
}

type memoKey struct{ method, path, token, version, body string }

// memoEntry is one response, ready once done is closed. The first asker
// sends the request and the others wait for it, so each distinct request is
// sent once per state, and the request counts repeat run to run.
type memoEntry struct {
	done   chan struct{}
	status int
	header http.Header
	data   []byte
	// trace is what the server read to answer it, and sum the answer as a
	// comparison reads it (traces.go): a cell the memo answers depends on
	// the reads of the request that was served.
	trace *readtrace.Trace
	sum   [sha256.Size]byte
}

func newMemo() *memo { return &memo{seen: map[memoKey]*memoEntry{}} }

// claim returns the entry for a request and whether the caller is the first
// to ask, and so must fill it and close done.
func (m *memo) claim(k memoKey) (*memoEntry, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.seen[k]; ok {
		return e, false
	}
	e := &memoEntry{done: make(chan struct{})}
	m.seen[k] = e
	return e, true
}

// memoisable says whether a request only reads, and reads nothing it spends:
// an API GET or a GraphQL query, but not the control plane or the budget.
func memoisable(method, path, body string) bool {
	switch {
	case strings.HasPrefix(path, "/__control"):
		return false
	case path == "/graphql":
		return method == http.MethodPost && !isMutation(body) && !strings.Contains(body, "rateLimit")
	case path == "/rate_limit" || strings.HasPrefix(path, "/rate_limit?"):
		return false
	}
	return method == http.MethodGet
}

// changesState says whether a request may change the twin's state: anything
// but a GET, or a GraphQL query.
func changesState(method, path, body string) bool {
	if path == "/graphql" {
		return isMutation(body)
	}
	return method != http.MethodGet
}

// isMutation says whether a GraphQL request body may be a mutation (or isn't
// one the harness made, so can't be told).
func isMutation(body string) bool {
	var req struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		return true
	}
	return strings.HasPrefix(strings.TrimSpace(req.Query), "mutation")
}
