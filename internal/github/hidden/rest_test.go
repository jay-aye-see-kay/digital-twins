package hidden

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/optable"
)

// read is one GET, of a repository or of none.
type read struct{ op, repo, path string }

var param = regexp.MustCompile(`\{([^}]+)\}`)

// source is the name in lab.values of what a path's parameter can be.
func source(op, name string) string {
	switch name {
	case "ref":
		if strings.HasPrefix(op, "git/") {
			return "git-ref"
		}
		return "commitish"
	case "commit_sha", "tree_sha", "file_sha", "tag_sha":
		return "sha"
	}
	return name
}

// reads are every GET that the twin serves, with each value that each parameter of its path
// can have: those of a private repository's things under a public one's address too.
func (l *lab) reads() []read {
	l.t.Helper()
	raw, err := os.ReadFile("../rest/openapi.json")
	if err != nil {
		l.t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		l.t.Fatal(err)
	}
	paths := map[string]string{}
	for path, methods := range spec.Paths {
		if op := methods["get"].OperationID; op != "" {
			paths[op] = path
		}
	}
	var out []read
	table := optable.Must()
	for _, op := range table.REST() {
		if table[op].App != "" || table[op].Permissions.JWT {
			continue // a write, and what an App's own token isn't for
		}
		path, ok := paths[op]
		if !ok {
			continue // not a GET (apps/revoke-installation-access-token)
		}
		out = append(out, l.expand(op, path)...)
	}
	return out
}

func (l *lab) expand(op, path string) []read {
	out := make([]read, 0, len(l.values["owner/repo"]))
	if !strings.Contains(path, "{owner}/{repo}") {
		out = append(out, read{op: op, path: path})
	} else {
		for _, r := range l.values["owner/repo"] {
			out = append(out, read{op, r, strings.Replace(path, "{owner}/{repo}", r, 1)})
		}
	}
	for {
		m := param.FindStringSubmatch(out[0].path)
		if m == nil {
			break
		}
		values := l.values[source(op, m[1])]
		if len(values) == 0 {
			l.t.Errorf("%s: say what {%s} can be (lab.values)", op, m[1])
			return nil
		}
		var next []read
		for _, r := range out {
			for _, v := range values {
				next = append(next, read{op, r.repo, strings.Replace(r.path, m[0], url.PathEscape(v), 1)})
			}
		}
		out = next
	}
	var more []read
	for _, r := range out {
		for _, q := range l.queries(op) {
			more = append(more, read{r.op, r.repo, r.path + q})
		}
	}
	return more
}

// queries are what to ask an operation with, beside nothing.
func (l *lab) queries(op string) []string {
	switch op {
	case "search/issues-and-pull-requests", "search/commits", "search/repos", "search/users":
		out := []string{"?q=acme", "?q=org:acme"}
		for _, m := range marks() {
			out = append(out, "?q="+m.word, "?q="+m.word+"+repo:"+vault)
		}
		return append(out, "?q=label:zqlabel", "?q=milestone:zqmilestone", "?q=author:owen", "?q=is:pr", "?q=is:issue", "?q=-is:pr+zqissuetitle")
	case "search/labels":
		var out []string
		for _, id := range l.values["repository_id"] {
			out = append(out, "?q=zqlabel&repository_id="+id)
		}
		return out
	case "issues/list-for-repo", "pulls/list", "issues/list-milestones", "issues/list-for-org", "issues/list", "issues/list-for-authenticated-user":
		return []string{"?state=all&per_page=100", "?state=all&per_page=100&filter=all"}
	}
	if strings.Contains(op, "/list-") || strings.HasPrefix(op, "reactions/") {
		return []string{"?per_page=100"}
	}
	return []string{""}
}

// seen are the marks in an answer that none of the App's permissions shows.
func seen(grant, text string) []string {
	var out []string
	for _, m := range marks() {
		if strings.Contains(text, m.word) && !slices.Contains(m.by, grant) {
			out = append(out, m.word)
		}
	}
	return out
}

// leaks gathers what is found, a line for each kind.
type leaks map[string]string

func (k leaks) note(line, example string) {
	if _, ok := k[line]; !ok {
		k[line] = example
	}
}

func (k leaks) report(t *testing.T) {
	t.Helper()
	for _, line := range slices.Sorted(func(yield func(string) bool) {
		for l := range k {
			if !yield(l) {
				return
			}
		}
	}) {
		t.Errorf("%s\n\t%s", line, k[line])
	}
}

func cut(s string) string { return s[:min(len(s), 400)] }

// documented is what an operation shows by a permission that shows it by no other one ("" for
// any App), as its page says.
var documented = map[string]string{ //nolint:gochecknoglobals // a constant table
	// "Metadata" repository permissions (read), of a private repository too:
	// https://docs.github.com/en/rest/search/search#search-labels
	"search/labels zqlabel": "",
	// Either permission shows a pull request's timeline, reviews and commits in it included:
	// https://docs.github.com/en/rest/issues/timeline#list-timeline-events-for-an-issue
	"issues/list-events-for-timeline zqcommit": issues, "issues/list-events-for-timeline zqfile": issues,
	"issues/list-events-for-timeline zqline": issues, "issues/list-events-for-timeline zqreview": issues, "issues/list-events-for-timeline zqtext": issues,
	// Contents show a pull request whole:
	// https://docs.github.com/en/rest/pulls/pulls#get-a-pull-request
	"pulls/get zqlabel": contents, "pulls/get zqmilestone": contents,
}

// TestREST: every read of the REST API, by a token of each App, shows of what is private only
// what its permission does; and one with none is answered of what is public as one that
// doesn't reach the private repositories is, counts and headers included.
func TestREST(t *testing.T) {
	t.Parallel()
	l := newLab(t)
	reads := l.reads()
	var owners strings.Builder
	for _, r := range reads {
		owners.WriteString(l.send(http.MethodGet, r.path, owner, "").body)
	}
	for _, m := range marks() {
		if !strings.Contains(owners.String(), m.word) && m.word != "zqlog" && m.word != "zqpattern" { // a log is a redirect away, and a pattern is GraphQL's
			t.Errorf("not even its owner is shown %s: nothing is tried by it", m.word)
		}
	}
	found, served := leaks{}, map[string]bool{}
	for _, g := range grants() {
		for _, r := range reads {
			if l.read(g, r, found) < http.StatusBadRequest {
				served[r.op] = true
			}
		}
	}
	if len(served) < 95 {
		t.Errorf("only %d operations answered an App", len(served))
	}
	found.report(t)
}

// read asks one thing by the token of an App, and answers the status.
func (l *lab) read(grant string, r read, found leaks) int {
	l.t.Helper()
	got := l.send(http.MethodGet, r.path, reaching(grant), "")
	if got.status == http.StatusInternalServerError {
		l.t.Fatalf("%s: %s", r.path, got.body)
	}
	for _, w := range seen(grant, headers(got)+got.body) {
		if by, ok := documented[r.op+" "+w]; !ok || by != "" && by != grant {
			found.note(r.op+" shows "+w+" with "+grant, r.path+": "+cut(got.body[max(0, strings.Index(got.body, w)-150):]))
		}
	}
	if grant != nothing || !r.linked() {
		return got.status
	}
	if other := l.send(http.MethodGet, r.path, blind(grant), ""); other.body != got.body || other.status != got.status || headers(other) != headers(got) {
		found.note(r.op+" differs by what the token reaches", r.path+":\n\t"+differ(headers(got)+got.body, headers(other)+other.body))
	}
	return got.status
}

// linked says that an answer is of what is public, or of all there is, so that what is
// private is seen in it only by a link.
func (r read) linked() bool {
	switch r.op {
	case "meta/get-zen", "meta/get-octocat": // another at each call
		return false
	// Which repositories there are takes metadata alone, and so do their labels.
	case "repos/list-for-org", "repos/list-for-user", "search/repos", "search/labels", "apps/list-repos-accessible-to-installation":
		return false
	}
	return r.repo != vault && r.repo != annex && !strings.Contains(r.path, "repo:"+vault)
}

// headers are an answer's, but for those of the time and the budget.
func headers(a answer) string {
	h := a.header.Clone()
	for name := range h {
		if strings.HasPrefix(name, "X-Ratelimit") || slices.Contains([]string{"Date", "Etag", "X-Github-Request-Id"}, name) {
			h.Del(name)
		}
	}
	var b strings.Builder
	if err := h.Write(&b); err != nil {
		return err.Error()
	}
	return b.String()
}

// differ is where two answers part.
func differ(a, b string) string {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	from := max(0, i-120)
	return cut(a[from:]) + "\n\t" + cut(b[from:])
}
