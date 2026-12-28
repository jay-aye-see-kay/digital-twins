// Package scope says which of GitHub's REST operations and GraphQL fields each
// milestone covers: every operation in GitHub's pinned REST description and
// every field of its GraphQL schema is classified by the rules in rest.rules
// and graphql.rules, so the scope is a count and not a feeling
// (docs/milestones-scope.md). cmd/scope writes the lists under docs/scope/.
package scope

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Errors from loading the rules and the specs.
var (
	ErrRule      = errors.New("bad scope rule")
	ErrUnused    = errors.New("scope rule matches nothing")
	ErrVersions  = errors.New("the two REST descriptions list different operations")
	ErrNoSpec    = errors.New("operation without a category")
	ErrNoReason  = errors.New("an out or later rule needs a reason")
	ErrDuplicate = errors.New("duplicate operation")
)

// Status says whether a milestone covers something.
type Status string

// What a rule can say.
const (
	In    Status = "in"    // the milestone covers it: recorded, implemented, scored
	Out   Status = "out"   // not covered, and not planned: the plan, the enterprise, or not a consumer surface
	Later Status = "later" // not covered by this milestone, planned for a later one
)

// Milestones is how many there are (1 to 10); 0 means in no milestone yet.
const Milestones = 10

// Name is a milestone's title, as milestones.md gives it.
func Name(m int) string {
	switch m {
	case 1:
		return "Organisations and users"
	case 2:
		return "Issues"
	case 3:
		return "Git database"
	case 4:
		return "Pull requests"
	case 5:
		return "Checks and statuses"
	case 6:
		return "Branch protection"
	case 7:
		return "Webhooks"
	case 8:
		return "Packages"
	case 9:
		return "Actions"
	case 10:
		return "Releases"
	}
	return "Not in a milestone yet"
}

const deprecatedReason = "deprecated by GitHub"

// Viewer profiles: who an operation is checked as. The doc says who each is.
const (
	ViewRead  = "read"  // a read of an organisation's or a repository's data
	ViewWrite = "write" // a write to an organisation's or a repository's data
	ViewSelf  = "self"  // an operation on the authenticated user (/user...)
	ViewApp   = "app"   // an App's own operation (/app..., /installation...)
)

//go:embed rest.rules
var restRules string

// Op is one REST operation and where the rules put it.
type Op struct {
	ID         string // operationId, as GitHub names it: "orgs/get"
	Method     string
	Path       string // the template: /orgs/{org}
	Category   string // x-github category and subcategory
	Sub        string
	Deprecated bool
	Milestone  int // 0 when no rule names it
	Status     Status
	Reason     string
	Viewers    string // a Viewer profile
	Rule       int    // the 1-based line of the rule that put it here; 0 for none
}

// Name is "category/subcategory".
func (o Op) Name() string { return o.Category + "/" + o.Sub }

type restRule struct {
	line      int
	milestone int
	status    Status
	selector  string
	viewers   string
	reason    string
	used      bool
}

// LoadOperations reads the REST descriptions under root (specs/github),
// checks that both versions list the same operations, and classifies each.
func LoadOperations(root string) ([]Op, error) {
	a, err := readSpec(filepath.Join(root, "specs", "github", "api.github.com.2022-11-28.json"))
	if err != nil {
		return nil, err
	}
	b, err := readSpec(filepath.Join(root, "specs", "github", "api.github.com.2026-03-10.json"))
	if err != nil {
		return nil, err
	}
	if len(a) != len(b) {
		return nil, fmt.Errorf("%w: %d against %d", ErrVersions, len(a), len(b))
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].Method != b[i].Method || a[i].Path != b[i].Path {
			return nil, fmt.Errorf("%w: %s", ErrVersions, a[i].ID)
		}
	}
	rules, err := parseRules(restRules)
	if err != nil {
		return nil, err
	}
	for i := range a {
		classify(&a[i], rules)
	}
	for _, r := range rules {
		if !r.used {
			return nil, fmt.Errorf("%w: rest.rules line %d: %s", ErrUnused, r.line, r.selector)
		}
	}
	return a, nil
}

// classify applies the rules: the last that matches wins. A deprecated
// operation is out whatever a rule says, since GitHub has stopped serving it
// or will; it stays in the milestone its rule names.
func classify(o *Op, rules []*restRule) {
	for _, r := range rules {
		if !r.matches(o) {
			continue
		}
		r.used = true
		o.Milestone, o.Status, o.Reason, o.Rule = r.milestone, r.status, r.reason, r.line
		if r.viewers != "" {
			o.Viewers = r.viewers
		}
	}
	if o.Viewers == "" {
		o.Viewers = viewers(o.Method, o.Path)
	}
	if o.Milestone == 0 {
		o.Status, o.Reason = Later, "not in a milestone yet"
		return
	}
	if o.Deprecated && o.Status == In {
		o.Status, o.Reason = Out, deprecatedReason
	}
}

func (r *restRule) matches(o *Op) bool {
	switch {
	case strings.HasPrefix(r.selector, "op:"):
		ok, _ := path.Match(strings.TrimPrefix(r.selector, "op:"), o.ID)
		return ok
	default:
		ok, _ := path.Match(r.selector, o.Name())
		return ok
	}
}

// viewers is the profile an operation is checked as when no rule says.
func viewers(method, p string) string {
	switch {
	case p == "/app" || strings.HasPrefix(p, "/app/") || strings.HasPrefix(p, "/app-manifests") ||
		strings.HasPrefix(p, "/installation") || strings.HasPrefix(p, "/applications"):
		return ViewApp
	case p == "/user" || strings.HasPrefix(p, "/user/"):
		return ViewSelf
	case method == "GET":
		return ViewRead
	}
	return ViewWrite
}

func parseRules(text string) ([]*restRule, error) {
	var rules []*restRule
	sc := bufio.NewScanner(strings.NewReader(text))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		head, reason, _ := strings.Cut(line, "|")
		f := strings.Fields(head)
		if len(f) < 3 {
			return nil, fmt.Errorf("%w: rest.rules line %d: %q", ErrRule, n, line)
		}
		m, err := strconv.Atoi(f[0])
		if err != nil || m < 1 || m > Milestones {
			return nil, fmt.Errorf("%w: rest.rules line %d: milestone %q", ErrRule, n, f[0])
		}
		r := &restRule{line: n, milestone: m, status: Status(f[1]), selector: f[2], reason: strings.TrimSpace(reason)}
		if r.status != In && r.status != Out && r.status != Later {
			return nil, fmt.Errorf("%w: rest.rules line %d: status %q", ErrRule, n, f[1])
		}
		if r.status != In && r.reason == "" {
			return nil, fmt.Errorf("%w: rest.rules line %d", ErrNoReason, n)
		}
		for _, extra := range f[3:] {
			v, ok := strings.CutPrefix(extra, "viewers=")
			if !ok {
				return nil, fmt.Errorf("%w: rest.rules line %d: %q", ErrRule, n, extra)
			}
			r.viewers = v
		}
		rules = append(rules, r)
	}
	return rules, sc.Err() //nolint:wrapcheck // a scanner over a string
}

type specOp struct {
	ID         string `json:"operationId"`
	Deprecated bool   `json:"deprecated"`
	X          struct {
		Category    string `json:"category"`
		Subcategory string `json:"subcategory"`
	} `json:"x-github"`
}

// readSpec lists a description's operations, sorted by category,
// subcategory, path and method so the output is stable.
func readSpec(file string) ([]Op, error) {
	raw, err := os.ReadFile(file) //nolint:gosec // G304: the pinned spec's path
	if err != nil {
		return nil, fmt.Errorf("scope: %w", err)
	}
	var doc struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("scope: %s: %w", file, err)
	}
	var ops []Op
	seen := map[string]bool{}
	for p, methods := range doc.Paths {
		for m, body := range methods {
			switch m {
			case "get", "post", "put", "patch", "delete":
			default:
				continue
			}
			var o specOp
			if err := json.Unmarshal(body, &o); err != nil {
				return nil, fmt.Errorf("scope: %s %s: %w", m, p, err)
			}
			if o.X.Category == "" || o.X.Subcategory == "" {
				return nil, fmt.Errorf("%w: %s", ErrNoSpec, o.ID)
			}
			if seen[o.ID] {
				return nil, fmt.Errorf("%w: %s", ErrDuplicate, o.ID)
			}
			seen[o.ID] = true
			ops = append(ops, Op{ID: o.ID, Method: strings.ToUpper(m), Path: p, Category: o.X.Category, Sub: o.X.Subcategory, Deprecated: o.Deprecated})
		}
	}
	slices.SortFunc(ops, func(a, b Op) int {
		return strings.Compare(a.Category+"\x00"+a.Sub+"\x00"+a.Path+"\x00"+a.Method, b.Category+"\x00"+b.Sub+"\x00"+b.Path+"\x00"+b.Method)
	})
	return ops, nil
}

// Matcher finds the operation a request is for, from its method and path.
type Matcher struct{ ops []Op }

// NewMatcher matches requests against ops' path templates.
func NewMatcher(ops []Op) *Matcher { return &Matcher{ops: ops} }

// slashy says whether a template variable can hold slashes (a file path, a
// ref such as heads/main, a compare range) when it ends the path.
func slashy(variable string) bool {
	switch variable {
	case "{path}", "{ref}", "{basehead}", "{dir}":
		return true
	}
	return false
}

// Match returns the operation for a request, preferring the template with the
// most literal segments: /user/repos over /user/{account_id}.
func (m *Matcher) Match(method, requestPath string) (Op, bool) {
	p, _, _ := strings.Cut(requestPath, "?")
	segs := strings.Split(strings.Trim(p, "/"), "/")
	best, bestScore := -1, -1
	for i, o := range m.ops {
		if o.Method != method {
			continue
		}
		if s, ok := score(strings.Split(strings.Trim(o.Path, "/"), "/"), segs); ok && s > bestScore {
			best, bestScore = i, s
		}
	}
	if best < 0 {
		return Op{}, false
	}
	return m.ops[best], true
}

func score(tmpl, segs []string) (int, bool) {
	literal := 0
	for i, t := range tmpl {
		if i >= len(segs) {
			return 0, false
		}
		switch {
		case strings.HasPrefix(t, "{") && slashy(t) && i == len(tmpl)-1:
			return literal, true
		case strings.HasPrefix(t, "{"):
		case t == segs[i]:
			literal++
		default:
			return 0, false
		}
	}
	return literal, len(tmpl) == len(segs)
}
