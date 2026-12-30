package fidelity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/fidelity/lab"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
)

const root = "../.."

func exchange(n int, method, url, date, body string) CaptureFile {
	return CaptureFile{
		N: n, Base: "f", Kind: "exchange", Persona: "alpha",
		Request:  CaptureRequest{Method: method, URL: url},
		Response: CaptureResponse{Status: 200, Headers: [][2]string{{"date", date}}, Body: json.RawMessage(body)},
	}
}

// TestNormalise checks the placeholders: IDs, node IDs and SHAs numbered by
// first appearance in responses and put back in later requests, timestamps
// ranked with ties shared, the client IP redaction, and writes marked.
func TestNormalise(t *testing.T) {
	sha := strings.Repeat("ab", 20)
	c := &Capture{Name: "x", Files: []CaptureFile{
		{Kind: "note", Text: "reads a PR"},
		exchange(1, "GET", githubAPI+"/repos/o/r/pulls/7", "Sun, 29 Nov 2026 04:01:40 GMT",
			`{"id":555,"node_id":"PR_kw5","number":7,"created_at":"2026-11-29T04:01:39Z","updated_at":"2026-11-29T04:01:39Z","head":{"sha":"`+sha+`"},"message":"for <client ip>."}`),
		exchange(2, "GET", githubAPI+"/repos/o/r/pulls/comments/555?sha="+sha, "Sun, 29 Nov 2026 04:01:41 GMT",
			`{"id":556,"created_at":"2026-11-29T04:01:41Z"}`),
		exchange(3, "POST", githubAPI+"/repos/o/r/issues/7/comments", "Sun, 29 Nov 2026 04:01:42 GMT", `{}`),
		// per_page, page and a timestamp since are the request's own numbers,
		// never IDs, even when they equal one; a numeric since is an ID.
		exchange(4, "GET", githubAPI+"/users?since=555&per_page=555&page=556", "Sun, 29 Nov 2026 04:01:43 GMT", `[]`),
		exchange(5, "GET", githubAPI+"/repos/o/r/pulls/comments?since=2026-11-29T04:01:39Z&per_page=556", "Sun, 29 Nov 2026 04:01:44 GMT", `[]`),
	}}
	rec, err := Normalise(c, "captures/x")
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(rec.Steps[0].Response.Body)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"created_at":"{{time:1:iso}}","head":{"sha":"{{sha:1}}"},"id":"{{id:1:num}}","message":"for {{ip}}.","node_id":"{{node:1:PR}}","number":7,"updated_at":"{{time:1:iso}}"}`
	if string(got) != want {
		t.Errorf("body\n got %s\nwant %s", got, want)
	}
	if p := rec.Steps[1].Request.Path; p != "/repos/o/r/pulls/comments/{{id:1}}?sha={{sha:1}}" {
		t.Errorf("request path %q", p)
	}
	if p := rec.Steps[3].Request.Path; p != "/users?since={{id:1}}&per_page=555&page=556" {
		t.Errorf("page parameters %q", p)
	}
	if p := rec.Steps[4].Request.Path; p != "/repos/o/r/pulls/comments?since=2026-11-29T04:01:39Z&per_page=556" {
		t.Errorf("a timestamp since %q", p)
	}
	if rec.Steps[0].Cause != "reads a PR" || rec.Steps[0].Kind != KindRead || rec.Steps[2].Kind != KindWrite {
		t.Errorf("cause or kinds: %+v", rec.Steps)
	}
	if rec.Steps[1].At != "2026-11-29T04:01:41Z" {
		t.Errorf("at %q", rec.Steps[1].At)
	}
	// A capture holding the placeholder marker can't be normalised.
	c.Files[1].Response.Body = json.RawMessage(`{"title":"{{id:1}}"}`)
	if _, err := Normalise(c, "captures/x"); !errors.Is(err, ErrCapture) {
		t.Errorf("marker in a capture: %v", err)
	}
}

// TestMatch checks what the comparison catches: a value, a missing and an
// extra field, an ID bound twice, timestamps out of order, and ties.
func TestMatch(t *testing.T) {
	for _, tc := range []struct {
		name      string
		rec, twin string
		want      string // "where kind", or "" for none
	}{
		{"equal", `{"a":1,"id":"{{id:1:num}}"}`, `{"a":1,"id":9}`, ""},
		{"value", `{"a":1}`, `{"a":2}`, "body.a value"},
		{"missing", `{"a":1,"b":2}`, `{"a":1}`, "body.b missing"},
		{"extra", `{"a":1}`, `{"a":1,"b":2}`, "body.b extra"},
		{"one ID, two values", `["{{id:1:num}}","{{id:1:num}}"]`, `[9,10]`, "body[1] identity"},
		{"two IDs, one value", `["{{id:1:num}}","{{id:2:num}}"]`, `[9,9]`, "body[1] identity"},
		{"order", `["{{time:1:iso}}","{{time:2:iso}}"]`, `["2026-01-01T00:00:02Z","2026-01-01T00:00:01Z"]`, "body[1] order"},
		{"a tie broken", `["{{time:1:iso}}","{{time:1:iso}}"]`, `["2026-01-01T00:00:01Z","2026-01-01T00:00:02Z"]`, "body[1] order"},
		{"format", `["{{time:1:iso}}"]`, `["2026-01-01T00:00:01.000Z"]`, "body[0] format"},
		{"node prefix", `["{{node:1:PR}}"]`, `["I_kw1"]`, "body[0] format"},
		{"legacy node", `["{{node:1:legacy-User}}"]`, `["MDQ6VXNlcjk="]`, ""},
		{"legacy node of another type", `["{{node:1:legacy-User}}"]`, `["MDEyOk9yZ2FuaXphdGlvbjk="]`, "body[0] format"},
		{"new node for a legacy one", `["{{node:1:legacy-User}}"]`, `["U_kgAJ"]`, "body[0] format"},
		{"ip", `"for {{ip}}."`, `"for 127.0.0.1."`, ""},
		{"url", `"https://x/{{id:1}}/{{sha:1}}"`, `"https://x/9/` + strings.Repeat("a", 40) + `"`, ""},
	} {
		rec, err := decodeBody(json.RawMessage(tc.rec))
		if err != nil {
			t.Fatal(err)
		}
		twin, err := decodeBody(json.RawMessage(tc.twin))
		if err != nil {
			t.Fatal(err)
		}
		c := &comparison{b: newBinder(), stepAt: "step 001"}
		c.value("body", rec, twin)
		got := make([]string, 0, len(c.divs))
		for _, d := range c.divs {
			got = append(got, d.Where+" "+d.Kind)
		}
		if strings.Join(got, "; ") != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestPruneQuery(t *testing.T) {
	q := `query Q($o: String!, $n: Int!) { repository(owner: $o, name: "r") { name pullRequest(number: $n) { mergeStateStatus } } }`
	got, ok := pruneQuery(q, [][]any{{"repository", "pullRequest", "mergeStateStatus"}})
	if !ok {
		t.Fatal("nothing pruned")
	}
	// The emptied pullRequest goes, and with it the unused $n.
	if strings.Contains(got, "pullRequest") || strings.Contains(got, "$n") || !strings.Contains(got, "name") {
		t.Errorf("pruned:\n%s", got)
	}
	if _, ok := pruneQuery(q, [][]any{{"repository", "nope"}}); ok {
		t.Error("pruned a field that isn't there")
	}
	// Nothing left to ask: no second query (pr-orders' COMMENTS order).
	if got, ok := pruneQuery(`query Q { repository(owner: "o", name: "r") { pullRequests { totalCount } } }`,
		[][]any{{"repository", "pullRequests"}}); ok {
		t.Errorf("pruned everything and asked:\n%s", got)
	}
}

func TestDeclared(t *testing.T) {
	d := Declared{Scenario: "s", FromStep: 5, Where: "body*mergeable", Kind: DivType}
	for _, tc := range []struct {
		v    Divergence
		want bool
	}{
		{Divergence{Scenario: "s", Step: 5, Where: "body.data.pullRequest.mergeable", Kind: DivType}, true},
		{Divergence{Scenario: "s", Step: 4, Where: "body.mergeable", Kind: DivType}, false},
		{Divergence{Scenario: "t", Step: 5, Where: "body.mergeable", Kind: DivType}, false},
		{Divergence{Scenario: "s", Step: 5, Where: "body.mergeable_state", Kind: DivType}, false},
		{Divergence{Scenario: "s", Step: 5, Where: "body.mergeable", Kind: DivValue}, false},
	} {
		if got := d.matches(tc.v); got != tc.want {
			t.Errorf("%+v: got %v", tc.v, got)
		}
	}
}

// TestRecordingsAreFresh fails if a recording isn't what its capture
// normalises to now: run `mise run gen`.
func TestRecordingsAreFresh(t *testing.T) {
	if err := CheckRecordings(root); err != nil {
		t.Fatal(err)
	}
}

// A recording is read only if it is what its capture normalises to now: one
// with a step changed, or written with an older header, is refused, and the
// replay never sees it.
func TestStaleRecordingIsRefused(t *testing.T) {
	t.Parallel()
	s := Scenario{Name: scRoot}
	for _, sc := range Scenarios() {
		if sc.Name == scRoot {
			s = sc
		}
	}
	fresh, err := recordingBytes(root, s)
	if err != nil {
		t.Fatal(err)
	}
	captures, err := filepath.Abs(filepath.Join(root, "captures"))
	if err != nil {
		t.Fatal(err)
	}
	load := func(raw []byte) error {
		dir := t.TempDir()
		if err := os.Symlink(captures, filepath.Join(dir, "captures")); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(dir, "recordings"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(s.RecordingPath(dir), raw, 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := loadRecording(dir, s)
		return err
	}
	if err := load(fresh); err != nil {
		t.Fatalf("a fresh recording: %v", err)
	}
	header, steps, _ := bytes.Cut(fresh, []byte("\n"))
	changed := bytes.Replace(steps, []byte(`"status":200`), []byte(`"status":201`), 1)
	if bytes.Equal(changed, steps) {
		t.Fatal("the recording has no 200 to change")
	}
	if err := load(append(append(append([]byte{}, header...), '\n'), changed...)); !errors.Is(err, ErrStale) {
		t.Errorf("a recording with a step changed: %v", err)
	}
	if err := load(steps); err == nil {
		t.Error("loaded a recording without its header")
	}
	old := bytes.Replace(fresh, []byte(`}`), []byte(`,"version":14}`), 1)
	if err := load(old); !errors.Is(err, ErrRecording) {
		t.Errorf("a recording with the old header's version: %v", err)
	}
}

// Every file in recordings/ is a scenario's: a replayed one's, which
// TestRecordingsAreFresh holds to its capture, or a skipped one's, which
// nothing reads.
func TestRecordingsBelongToScenarios(t *testing.T) {
	t.Parallel()
	names := map[string]bool{}
	for _, s := range Scenarios() {
		names[filepath.Base(s.RecordingPath(root))] = true
	}
	files, err := filepath.Glob(filepath.Join(root, "recordings", "*"))
	if err != nil || len(files) == 0 {
		t.Fatalf("recordings: %v, %d", err, len(files))
	}
	for _, f := range files {
		if !names[filepath.Base(f)] {
			t.Errorf("%s is no scenario's recording", f)
		}
	}
}

// TestReplay replays every recording against the lab world and fails on any
// divergence no declaration explains, and on a declaration that explains
// nothing. `mise run fidelity` prints the full report.
func TestReplay(t *testing.T) {
	if testing.Short() {
		t.Skip("replays every recording")
	}
	rep, err := Run(context.Background(), root)
	if rep == nil {
		t.Fatal(err)
	}
	if err != nil {
		t.Error(err)
	}
	// The report itself, for `go test -v` (mise run verify shows its totals):
	// the same text `mise run fidelity` prints, from the one replay.
	var text strings.Builder
	rep.WriteText(&text)
	t.Log("\n" + text.String())
	baseline, err := os.ReadFile("testdata/unsupported.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got := rep.UnsupportedSteps(); got != string(baseline) {
		t.Errorf("unsupported requests changed; review against testdata/unsupported.txt before updating with go run ./cmd/fidelity unsupported (docs/fidelity.md):\n%s", got)
	}
	for _, g := range groupUnexplained(rep.Unexplained()) {
		t.Errorf("unexplained: %d× %s\n  e.g. %s", g.n, g.key, g.example)
	}
	for _, d := range rep.Stale() {
		t.Errorf("stale declaration: %s", d)
	}
}

// TestReplayScriptedFault compares a scripted fault with an error GitHub was
// captured giving: the anonymous GraphQL rate limit in reads (steps 6 and 65).
// A primary_rate_limit fault on those calls must replay exactly as the twin's
// own answer does, divergence for divergence (the declared edge headers), and
// leave every other step alone. The same fault misplaced onto the next
// Private call, the invalid token's at step 11, must diverge there, which
// shows the replay does reach the fault.
func TestReplayScriptedFault(t *testing.T) {
	if testing.Short() {
		t.Skip("replays a recording three times")
	}
	seed := twintest.Of(t, lab)
	f, err := os.Open(Scenario{Name: scReads}.RecordingPath(root))
	if err != nil {
		t.Fatal(err)
	}
	rec, err := ReadRecording(f)
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
	replay := func(faults ...string) map[int]string {
		t.Helper()
		results, err := Replay(t.Context(), rec, World{Seed: seed, Tokens: personas(rec), JWTs: lab.JWTs(), Minted: lab.Minted(), Faults: faults}, Area)
		if err != nil {
			t.Fatal(err)
		}
		out := map[int]string{}
		for _, r := range results {
			var b strings.Builder
			b.WriteString(strconv.Itoa(r.Compared))
			for _, d := range r.Divergences {
				b.WriteString("\n" + d.String())
			}
			out[r.Step.N] = b.String()
		}
		return out
	}
	base := replay()
	scripted := replay(
		`{"operation":"Private","times":1,"effect":"primary_rate_limit"}`,
		`{"operation":"Anonymous","times":1,"effect":"primary_rate_limit"}`,
	)
	for n, want := range base {
		if scripted[n] != want {
			t.Errorf("step %d with the fault scripted:\n%s\nwithout:\n%s", n, scripted[n], want)
		}
	}
	misplaced := replay(`{"operation":"Private","after":1,"times":1,"effect":"primary_rate_limit"}`)
	for n, want := range base {
		if diverged := misplaced[n] != want; diverged != (n == 11) {
			t.Errorf("step %d with the fault on the second Private call: diverged %v\n%s", n, diverged, misplaced[n])
		}
	}
}

// TestUntie checks that a list reordered only among equal timestamps counts
// the moves alone, and that anything else is still compared.
func TestUntie(t *testing.T) {
	rec := []string{
		`[{"id":"{{id:1:num}}","created_at":"{{time:1:iso}}","a":1},{"id":"{{id:2:num}}","created_at":"{{time:1:iso}}","a":2}]`,
		`[{"id":"{{id:1:num}}","created_at":"{{time:1:iso}}","a":1},{"id":"{{id:2:num}}","created_at":"{{time:2:iso}}","a":2}]`,
		`[{"id":"{{id:1:num}}","score":1.0},{"id":"{{id:2:num}}","score":1.0}]`,
	}
	for _, tc := range []struct {
		name, rec, twin, want string
		bestMatch             bool
	}{
		{"tie swapped", rec[0], `[{"id":8,"created_at":"2026-01-01T00:00:01Z","a":2},{"id":7,"created_at":"2026-01-01T00:00:01Z","a":1}]`,
			"body[0] tie-order; body[1] tie-order", false},
		{"tie swapped, a field wrong", rec[0], `[{"id":8,"created_at":"2026-01-01T00:00:01Z","a":3},{"id":7,"created_at":"2026-01-01T00:00:01Z","a":1}]`,
			"body[0] tie-order; body[1] tie-order; body[1].a value", false},
		{"not a tie", rec[1], `[{"id":8,"created_at":"2026-01-01T00:00:02Z","a":2},{"id":7,"created_at":"2026-01-01T00:00:01Z","a":1}]`,
			"body[0].a value; body[0].id identity; body[1].a value; body[1].created_at order; body[1].id identity", false},
		// An item GitHub hides is extra, and GitHub's are still compared
		// item by item, its place among them counted without it.
		{"tie swapped, an extra item", rec[0], `[{"id":9,"created_at":"2026-01-01T00:00:01Z","a":9},{"id":8,"created_at":"2026-01-01T00:00:01Z","a":2},{"id":7,"created_at":"2026-01-01T00:00:01Z","a":1}]`,
			"body[0] tie-order; body[1] tie-order; body[2] extra", false},
		{"not a tie, an extra item between", rec[1], `[{"id":7,"created_at":"2026-01-01T00:00:01Z","a":1},{"id":9,"created_at":"2026-01-01T00:00:01Z","a":9},{"id":8,"created_at":"2026-01-01T00:00:02Z","a":2}]`,
			"body[2] extra", false},
		// Equal scores tie only by best match.
		{"equal scores by best match", rec[2], `[{"id":8,"score":1.0},{"id":7,"score":1.0}]`, "body[0] tie-order; body[1] tie-order", true},
		{"equal scores under another sort", rec[2], `[{"id":8,"score":1.0},{"id":7,"score":1.0}]`, "body[0].id identity; body[1].id identity", false},
	} {
		c := &comparison{b: newBinder(), stepAt: "step 002", bestMatch: tc.bestMatch}
		c.b.bind(clsID, 1, "7", "step 001")
		c.b.bind(clsID, 2, "8", "step 001")
		recV, err := decodeBody(json.RawMessage(tc.rec))
		if err != nil {
			t.Fatal(err)
		}
		twinV, err := decodeBody(json.RawMessage(tc.twin))
		if err != nil {
			t.Fatal(err)
		}
		c.value("body", recV, twinV)
		got := make([]string, 0, len(c.divs))
		for _, d := range c.divs {
			got = append(got, d.Where+" "+d.Kind)
		}
		slices.Sort(got)
		if strings.Join(got, "; ") != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

// TestRepeat checks that a moment read again with the same twin time
// repeats the first divergence, and a different time doesn't.
func TestRepeat(t *testing.T) {
	b := newBinder()
	t1, t2 := time.Date(2026, 1, 1, 0, 0, 1, 0, time.UTC), time.Date(2026, 1, 1, 0, 0, 2, 0, time.UTC)
	if msg := b.bindTime(2, t2, "step 001 a"); msg != "" {
		t.Fatal(msg)
	}
	if msg := b.bindTime(3, t1, "step 002 b"); msg == "" || strings.HasPrefix(msg, repeatPrefix) {
		t.Fatalf("first: %q", msg)
	}
	if msg := b.bindTime(3, t1, "step 003 b"); msg != repeatPrefix+"step 002 b" {
		t.Errorf("repeat: %q", msg)
	}
	if msg := b.bindTime(3, t1.Add(-time.Second), "step 004 b"); strings.HasPrefix(msg, repeatPrefix) {
		t.Errorf("a different time is not a repeat: %q", msg)
	}
}

// A scenario's SkipPaths drop only the reads under them.
func TestSkipSteps(t *testing.T) {
	t.Parallel()
	step := func(n int, kind, path string) Step {
		return Step{N: n, Kind: kind, Request: StepRequest{Path: path}}
	}
	rec := &Recording{Steps: []Step{
		step(1, KindRead, "/repos/cli/cli/issues/comments?page=2"),
		step(2, KindRead, "/repos/ghtwin-lab/sandbox-a/pulls"),
		step(3, KindWrite, "/repos/cli/cli/issues"),
	}}
	if n := skipSteps(rec, Scenario{SkipPaths: []string{"/repos/cli/cli/"}}); n != 1 {
		t.Errorf("skipped %d, want 1", n)
	}
	if len(rec.Steps) != 2 || rec.Steps[0].N != 2 || rec.Steps[1].N != 3 {
		t.Errorf("left %+v", rec.Steps)
	}
}

// GET /meta's constants keep their digits: none is an ID, though 2 is one
// elsewhere in the capture.
func TestMetaConstantsKeepTheirDigits(t *testing.T) {
	got := constants(map[string]any{"actions": []any{"<client ip>/28", "2a0a:a440::/29", "pipelinesghubeus2.actions.githubusercontent.com"}})
	want := map[string]any{"actions": []any{"{{ip}}/28", "2a0a:a440::/29", "pipelinesghubeus2.actions.githubusercontent.com"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// Strings under the verbatim keys keep their digits though one spells a
// known ID (3 here): a documentation URL's API version and a clone token
// hold none. Anything else still embeds it.
func TestVerbatimKeysKeepTheirDigits(t *testing.T) {
	c := &Capture{Name: "x", Files: []CaptureFile{
		exchange(1, "GET", githubAPI+"/users/x", "Sun, 29 Nov 2026 04:01:40 GMT",
			`{"id":3,"documentation_url":"https://docs.github.com/v3/search","temp_clone_token":"AB3CD","url":"https://api.github.com/user/3"}`),
	}}
	rec, err := Normalise(c, "captures/x")
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(rec.Steps[0].Response.Body)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"documentation_url":"https://docs.github.com/v3/search","id":"{{id:1:num}}","temp_clone_token":"AB3CD","url":"https://api.github.com/user/{{id:1}}"}`
	if string(got) != want {
		t.Errorf("body\n got %s\nwant %s", got, want)
	}
}

// A legacy node ID ("04:User1", base64) is a node placeholder tagged with
// its type, its insides left alone though they spell a known ID (1), and a
// number in a request's path is an ID only once an answer has given it.
func TestLegacyNodesAndGivenIDs(t *testing.T) {
	c := &Capture{Name: "x", Files: []CaptureFile{
		exchange(1, "GET", githubAPI+"/orgs/o/organization-roles/1", "Sun, 29 Nov 2026 04:01:40 GMT", `{}`),
		exchange(2, "GET", githubAPI+"/user/1", "Sun, 29 Nov 2026 04:01:41 GMT",
			`{"id":1,"node_id":"MDQ6VXNlcjE=","url":"https://api.github.com/users/x"}`),
		exchange(3, "GET", githubAPI+"/user/1", "Sun, 29 Nov 2026 04:01:42 GMT", `{}`),
	}}
	rec, err := Normalise(c, "captures/x")
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(rec.Steps[1].Response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"id":"{{id:1:num}}","node_id":"{{node:1:legacy-User}}","url":"https://api.github.com/users/x"}`; string(got) != want {
		t.Errorf("body\n got %s\nwant %s", got, want)
	}
	for i, want := range []string{"/orgs/o/organization-roles/1", "/user/1", "/user/{{id:1}}"} {
		if p := rec.Steps[i].Request.Path; p != want {
			t.Errorf("step %d's path %q, want %q", i+1, p, want)
		}
	}
}

func TestBestMatch(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]bool{
		"/search/users?q=x":                   true,
		"/search/users?q=x&sort=best-match":   true,
		"/search/users?q=x&sort=followers":    false,
		"/search/repositories?sort=stars&q=x": false,
	} {
		if got := bestMatch(path); got != want {
			t.Errorf("%s: %v, want %v", path, got, want)
		}
	}
}
