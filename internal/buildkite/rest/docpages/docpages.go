// Package docpages reads the pages of Buildkite's documentation that
// specs/buildkite/rest.yaml is written from (specs/buildkite/pages, copied at a
// pinned commit): the endpoints they document, the scopes, statuses and error
// bodies they give, and their examples. The tests hold the description, and the
// route table made from it, against what it finds.
//
// The pages are Markdown with HTML tables, written by hand, and some examples
// aren't JSON as they stand (a missing comma, a trailing one, an escaped emoji):
// lenient says what is mended.
package docpages

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
)

// overviewPage is the page that lists the endpoints. Its anchors are written
// without a page (#pagination).
const overviewPage = ""

// ErrNoEndpoints means a page set has no endpoint in it: the wrong directory.
var ErrNoEndpoints = errors.New("no endpoint found on the pages")

// ErrNotJSON means an example isn't JSON, mended or not.
var ErrNotJSON = errors.New("the example is not JSON")

// Endpoint is a method and a path that a page documents.
type Endpoint struct {
	Method string
	Path   string // as the page writes it, without a trailing slash
	Page   string // where: builds#get-a-build, or #schema on the overview
}

// Section is a heading of a page and what is under it, up to the next heading.
type Section struct {
	Page   string // builds#get-a-build
	Title  string
	Text   string
	parent string // the section it is under, for a third-level heading
}

// Docs is the pages, read, and never changed after.
type Docs struct {
	sections  map[string]*Section
	order     []string
	partials  map[string]string // by name, builds_list_query_strings
	whole     map[string]string // Whole, of each section
	endpoints []Endpoint
}

// Read reads the pages under root, which holds apis/rest_api.md and
// apis/rest_api/.
func Read(root fs.FS) (*Docs, error) {
	d := &Docs{sections: map[string]*Section{}, partials: map[string]string{}, whole: map[string]string{}}
	err := fs.WalkDir(root, "apis", func(name string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || path.Ext(name) != ".md" {
			return err
		}
		text, err := fs.ReadFile(root, name)
		if err != nil {
			return fmt.Errorf("read: %w", err)
		}
		if base := path.Base(name); strings.HasPrefix(base, "_") {
			d.partials[strings.TrimSuffix(base[1:], ".md")] = string(text)
			return nil
		}
		d.split(pageName(name), string(text))
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("pages: %w", err)
	}
	for page := range d.sections {
		d.whole[page] = d.Own(page)
	}
	for _, page := range d.order {
		if parent := d.sections[page].parent; parent != "" {
			d.whole[parent] += d.Own(page)
		}
	}
	if d.endpoints = d.documented(); len(d.endpoints) == 0 {
		return nil, ErrNoEndpoints
	}
	return d, nil
}

// pageName is a file's page as its address has it: apis/rest_api/clusters/agent_tokens.md
// is clusters/agent-tokens.
func pageName(file string) string {
	name := strings.TrimSuffix(strings.TrimPrefix(file, "apis/rest_api"), ".md")
	return strings.ReplaceAll(strings.TrimPrefix(name, "/"), "_", "-")
}

var (
	headingRE = regexp.MustCompile(`^(#{2,}) (.*?)\s*$`)
	quotesRE  = regexp.MustCompile("[`']")
	wordsRE   = regexp.MustCompile(`[^a-z0-9]+`)
)

// anchor is the id a heading gets.
func anchor(title string) string {
	return strings.Trim(wordsRE.ReplaceAllString(quotesRE.ReplaceAllString(strings.ToLower(title), ""), "-"), "-")
}

// split adds a page's sections. A third-level heading's anchor starts with the
// one it is under: #clusters-get-a-cluster.
func (d *Docs) split(page, text string) {
	// What is above the first heading is the page's own section: meta#.
	cur := &Section{Page: page + "#"}
	d.sections[cur.Page] = cur
	parent, fenced := "", false
	for line := range strings.Lines(text) {
		if strings.HasPrefix(line, "```") {
			fenced = !fenced
		}
		m := headingRE.FindStringSubmatch(strings.TrimSuffix(line, "\n"))
		if m == nil || fenced {
			cur.Text += line
			continue
		}
		cur = &Section{Page: page + "#" + anchor(m[2]), Title: m[2]}
		if len(m[1]) == 2 {
			parent = cur.Page
		} else {
			cur.Page, cur.parent = parent+"-"+anchor(m[2]), parent
		}
		if _, taken := d.sections[cur.Page]; !taken {
			d.sections[cur.Page] = cur
			d.order = append(d.order, cur.Page)
		}
	}
}

// Section is the section at an address such as builds#get-a-build.
func (d *Docs) Section(page string) (*Section, bool) {
	s, ok := d.sections[page]
	return s, ok
}

// Own is a section's text, with the partials it includes in their places.
func (d *Docs) Own(page string) string {
	s, ok := d.sections[page]
	if !ok {
		return ""
	}
	return partialRE.ReplaceAllStringFunc(s.Text, func(m string) string {
		return d.partials[partialRE.FindStringSubmatch(m)[1]]
	})
}

// Whole is Own with the text of the headings under the section.
func (d *Docs) Whole(page string) string { return d.whole[page] }

// Around is Whole with the text of the section it is under, which may say what
// is true of each heading in it.
func (d *Docs) Around(page string) string {
	if s, ok := d.sections[page]; ok && s.parent != "" {
		return d.Whole(page) + d.Own(s.parent)
	}
	return d.Whole(page)
}

var (
	partialRE  = regexp.MustCompile(`render_markdown partial: 'apis/rest_api/(\w+)'`)
	shellRE    = regexp.MustCompile("(?s)```bash\n(.*?)```")
	curlRE     = regexp.MustCompile(`(?m)^curl `)
	urlRE      = regexp.MustCompile(`https://[a-z.-]*\.?buildkite\.com(/[^\s"'?\\]*)?`)
	methodRE   = regexp.MustCompile(`(?:-X|--request)\s+([A-Z]+)`)
	headRE     = regexp.MustCompile(`(?:^|\s)-I\s`)
	dataRE     = regexp.MustCompile(`\s(?:-d|--data\S*|--json|-F)\s`)
	tableRE    = regexp.MustCompile("(?m)^(GET|HEAD|POST|PUT|PATCH|DELETE) \\| `([^`]*)` \\| \\[[^\\]]*\\]\\(([^)]*)\\)")
	exampleOrg = regexp.MustCompile(`/organizations/my-`)
)

// Endpoints is every endpoint the pages document, in a curl example or in a
// table of endpoints, once for each place.
func (d *Docs) Endpoints() []Endpoint { return d.endpoints }

func (d *Docs) documented() []Endpoint {
	var out []Endpoint
	for _, k := range d.order {
		s := d.sections[k]
		for _, m := range tableRE.FindAllStringSubmatch(s.Text, -1) {
			out = append(out, tableEndpoint(k, m[1], m[2], m[3]))
		}
		for _, block := range shellRE.FindAllStringSubmatch(s.Text, -1) {
			for _, call := range curlRE.Split(block[1], -1)[1:] {
				if e, ok := curlEndpoint(call); ok {
					e.Page = k
					out = append(out, e)
				}
			}
		}
	}
	return out
}

// Tokenless says whether a section has a curl example, and none of them sends a
// token.
func (d *Docs) Tokenless(page string) bool {
	calls := 0
	for _, block := range shellRE.FindAllStringSubmatch(d.Own(page), -1) {
		for _, call := range curlRE.Split(block[1], -1)[1:] {
			if strings.Contains(call, "Authorization:") {
				return false
			}
			calls++
		}
	}
	return calls > 0
}

// tableEndpoint is a row of a table of endpoints. The overview's rows link to
// the endpoint's page, and have the whole path; the Test Scheduler page's have
// it from the base the page gives.
func tableEndpoint(section, method, p, link string) Endpoint {
	page, _, _ := strings.Cut(section, "#")
	if page != overviewPage {
		return Endpoint{Method: method, Path: "/v2/organizations/{org.slug}/test-scheduler" + p, Page: page + link}
	}
	return Endpoint{Method: method, Path: p, Page: strings.TrimPrefix(link, "/docs/apis/rest-api/")}
}

// curlEndpoint is the endpoint a curl command calls, unless its address is an
// example's (/organizations/my-org/...), not a template.
func curlEndpoint(call string) (Endpoint, bool) {
	u := urlRE.FindStringSubmatch(call)
	if u == nil || exampleOrg.MatchString(u[1]) {
		return Endpoint{}, false
	}
	e := Endpoint{Method: "GET", Path: strings.TrimSuffix(u[1], "/")}
	if e.Path == "" {
		e.Path = "/"
	}
	switch m := methodRE.FindStringSubmatch(call); {
	case m != nil:
		e.Method = m[1]
	case headRE.MatchString(call):
		e.Method = "HEAD"
	case dataRE.MatchString(call):
		e.Method = "POST"
	}
	return e, true
}

var (
	scopeRE   = regexp.MustCompile("Required scopes?: (none|`[^`]*`)")
	successRE = regexp.MustCompile("Success response: (.*)")
	proseRE   = regexp.MustCompile("(?:`|<code>)([45]\\d\\d)\\b")
	codeRE    = regexp.MustCompile("`(\\d{3}) [^`]*`")
	wordRE    = regexp.MustCompile(`\w+`)
)

// Scopes is the token scopes a section asks for, and whether it says.
func (d *Docs) Scopes(page string) ([]string, bool) {
	m := scopeRE.FindStringSubmatch(d.Whole(page))
	if m == nil {
		return nil, false
	}
	if m[1] == "none" {
		return nil, true
	}
	return wordRE.FindAllString(m[1], -1), true
}

// Successes is the statuses a section gives for success.
func (d *Docs) Successes(page string) []string {
	var out []string
	for _, m := range successRE.FindAllStringSubmatch(d.Whole(page), -1) {
		for _, c := range codeRE.FindAllStringSubmatch(m[1], -1) {
			out = append(out, c[1])
		}
	}
	return out
}

// Failures is every other status a section gives, in a table of errors, in the
// words of a parameter, or in prose.
func (d *Docs) Failures(page string) []string {
	found := proseRE.FindAllStringSubmatch(d.Around(page), -1)
	out := make([]string, 0, len(found))
	for _, m := range found {
		out = append(out, m[1])
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Table is an HTML table, and what the page says between it and the one before.
type Table struct {
	Lead string
	Rows []Row
}

// Row is a row of a table: the names in its heading, and its text.
type Row struct {
	Names []string
	Text  string
}

// Tables is a section's tables, without those of the headings under it.
func (d *Docs) Tables(page string) []Table { return tables(d.Own(page)) }

func tables(text string) []Table {
	var out []Table
	for {
		lead, rest, found := strings.Cut(text, "<table")
		if !found {
			return out
		}
		body, after, _ := strings.Cut(rest, "</table>")
		t := Table{Lead: lead}
		// Not every row is closed, so a row is what is up to the next.
		for _, chunk := range strings.Split(body, "<tr>")[1:] {
			head, cell, _ := strings.Cut(chunk, "<td>")
			r := Row{Text: cell}
			for _, n := range nameRE.FindAllStringSubmatch(head, -1) {
				r.Names = append(r.Names, html.UnescapeString(n[1]))
			}
			t.Rows = append(t.Rows, r)
		}
		out, text = append(out, t), after
	}
}

var (
	nameRE    = regexp.MustCompile(`<code>([^<]*)</code>`)
	statusRE  = regexp.MustCompile(`^(\d{3}) `)
	messageRE = regexp.MustCompile(`(?s)<code>\s*(\{[^<]*?\})\s*</code>`)
)

// Refusal is an error a section documents: a status, and the body if the page
// quotes one, as it writes it.
type Refusal struct {
	Status, Body string
}

// Refusals is the errors a section documents.
func (d *Docs) Refusals(page string) []Refusal {
	var out []Refusal
	for _, table := range tables(d.Whole(page)) {
		for _, row := range table.Rows {
			if len(row.Names) == 0 {
				continue
			}
			status := statusRE.FindStringSubmatch(row.Names[0])
			if status == nil {
				continue
			}
			r := Refusal{Status: status[1]}
			if b := messageRE.FindStringSubmatch(row.Text); b != nil {
				r.Body = html.UnescapeString(b[1])
			}
			out = append(out, r)
		}
	}
	return out
}

// Quoted is every error body a section quotes, wherever it does.
func (d *Docs) Quoted(page string) []string {
	var out []string
	for _, m := range messageRE.FindAllStringSubmatch(d.Around(page), -1) {
		if strings.Contains(m[1], `"message"`) {
			out = append(out, html.UnescapeString(m[1]))
		}
	}
	return out
}

var (
	jsonRE = regexp.MustCompile("(?s)```json\n(.*?)```")
	sentRE = regexp.MustCompile(`(?s)-d '(\{.*?\})'`)
)

// Examples is a section's JSON examples of an answer, each decoded, or
// ErrNotJSON. It doesn't read the headings under it.
func (d *Docs) Examples(page string) ([]any, error) {
	return d.decodeAll(page, jsonRE)
}

// Sent is the bodies a section's curl examples send.
func (d *Docs) Sent(page string) ([]any, error) {
	return d.decodeAll(page, sentRE)
}

func (d *Docs) decodeAll(page string, re *regexp.Regexp) ([]any, error) {
	s, ok := d.sections[page]
	if !ok {
		return nil, nil
	}
	var out []any
	for _, m := range re.FindAllStringSubmatch(s.Text, -1) {
		var v any
		if err := json.Unmarshal([]byte(lenient(m[1])), &v); err != nil {
			return nil, fmt.Errorf("%w: %s: %w", ErrNotJSON, page, err)
		}
		out = append(out, v)
	}
	return out, nil
}

var (
	trailingRE = regexp.MustCompile(`,(\s*[}\]])`)
	missingRE  = regexp.MustCompile(`(["}\]el\d])(\s*\n\s*")`)
)

// Value decodes a value the pages write as code: JSON, or else a bare word.
func Value(code string) any {
	var v any
	if err := json.Unmarshal([]byte(lenient(html.UnescapeString(code))), &v); err != nil {
		return code
	}
	return v
}

// lenient mends an example: an emoji's escaped colons, a comma before a closing
// bracket, and a line that lacks its comma.
func lenient(s string) string {
	s = strings.ReplaceAll(s, `\:`, ":")
	s = trailingRE.ReplaceAllString(s, "$1")
	return missingRE.ReplaceAllString(s, "$1,$2")
}

// Names says whether a section names a field: as a JSON key, or as code, alone
// or at the end of a path (hostedAgents.macosVersion).
func (d *Docs) Names(page, field string) bool {
	whole := d.Whole(page)
	if strings.Contains(whole, `"`+field+`"`) {
		return true // as nearly every field is, and far sooner than the expression sees it
	}
	return regexp.MustCompile("(?:`|<code>)(?:[\\w.]+\\.)?" + regexp.QuoteMeta(field) + "(?:\\[\\])?(?:`|</code>)").MatchString(whole)
}

// SaysNull says whether a table row or a line of a section has both the field
// and null.
func (d *Docs) SaysNull(page, field string) bool {
	whole := d.Whole(page)
	name := regexp.MustCompile(`\b` + regexp.QuoteMeta(field) + `\b`)
	chunks := slices.Concat(strings.Split(whole, "<tr>"), strings.Split(whole, "\n"))
	return slices.ContainsFunc(chunks, func(c string) bool {
		return name.MatchString(c) && strings.Contains(strings.ToLower(c), "null")
	})
}
