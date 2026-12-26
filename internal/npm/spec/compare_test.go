package spec_test

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/route"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/seen"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/spec"
	"github.com/jay-aye-see-kay/digital-twins/internal/restdesc"
)

// The description is held against the evidence here, both ways: what was seen and it
// lacks, and what it has that wasn't seen and names no source. mistakes_test.go breaks it
// on purpose, to show what this sees.

type node = restdesc.Node

const (
	root  = "../../.."
	specs = root + "/specs/npm"
)

func load(t *testing.T) *spec.API {
	t.Helper()
	api, err := spec.Load(specs)
	if err != nil {
		t.Fatal(err)
	}
	return api
}

func TestDescriptionAgreesWithTheEvidence(t *testing.T) {
	t.Parallel()
	for _, d := range compare(load(t), seen.Read(t, root), sent(t)) {
		t.Error(d)
	}
}

// property is a member of a component of ours, or the component itself with no name.
type property struct{ schema, name string }

func (p property) String() string { return p.schema + "." + p.name }

// shown is what the evidence, and what npm's client sends, have of a property.
type shown struct {
	files  map[int]bool // the evidence's
	sent   bool
	values []any // those known
	null   bool
}

type comparison struct {
	api     *spec.API
	answers []seen.Answer
	sent    []request
	routers map[string]*route.Router

	at       map[string]map[string][]seen.Answer // answers by operation and status
	shown    map[property]*shown
	objects  map[string][]map[string]any // every object met of a component that was answered
	examples map[string]map[int]bool     // files with the body of an example of ours, by where it is
	refused  map[string]bool             // operations whose body npm's description refuses, and the client sends
	forms    []string                    // where there is a pattern
	nulls    []string                    // where there may be a null
	opens    []string                    // the components that take any member
	diffs    []string
}

func compare(api *spec.API, answers []seen.Answer, sent []request) []string {
	c := &comparison{
		api: api, answers: answers, sent: sent,
		routers: routers(),
		at:      map[string]map[string][]seen.Answer{}, shown: map[property]*shown{}, objects: map[string][]map[string]any{}, examples: map[string]map[int]bool{},
		refused: map[string]bool{},
	}
	for _, a := range answers {
		c.answer(a)
	}
	for _, r := range sent {
		c.request(r)
	}
	for _, op := range api.Operations {
		c.operation(op)
	}
	c.endpoints()
	c.schemas()
	c.pages()
	c.stale()
	slices.Sort(c.diffs)
	return slices.Compact(c.diffs)
}

func routers() map[string]*route.Router {
	return map[string]*route.Router{spec.Registry: route.New(route.Registry), spec.Downloads: route.New(route.Downloads)}
}

func parse(t *testing.T, address string) *url.URL {
	t.Helper()
	at, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func (c *comparison) differf(format string, args ...any) {
	c.diffs = append(c.diffs, fmt.Sprintf(format, args...))
}

// find is the operation that a request is for, by the route table.
func (c *comparison) find(method string, at *url.URL) (spec.Operation, route.Match, bool) {
	m, ok := c.routers[at.Scheme+"://"+at.Host].Match(method, at.EscapedPath())
	if !ok {
		return spec.Operation{}, m, false
	}
	op, ok := c.api.Find(m.ID)
	return op, m, ok
}

func (c *comparison) show(p property) *shown {
	s := c.shown[p]
	if s == nil {
		s = &shown{files: map[int]bool{}}
		c.shown[p] = s
	}
	return s
}

func (s *shown) add(v any) {
	switch v.(type) {
	case nil:
		s.null = true
	case restdesc.Unknown:
	default:
		s.values = append(s.values, v)
	}
}

// answer holds one answer against its endpoint: its status, its type, its headers, its
// body and, if it is a refusal, its words.
func (c *comparison) answer(a seen.Answer) {
	op, match, ok := c.find(a.Method, a.URL)
	if !ok {
		c.differf("O%03d: no operation for %s %s", a.Number, a.Method, a.URL)
		return
	}
	status := strconv.Itoa(a.Status)
	if c.at[op.ID] == nil {
		c.at[op.ID] = map[string][]seen.Answer{}
	}
	c.at[op.ID][status] = append(c.at[op.ID][status], a)

	desc, response := c.api.Response(op, status)
	ours := desc == c.api.Ours
	diffs := c.api.Check(op, a.Status, a.Media(), a.Body, func(component, name string, v any) {
		if !ours {
			return
		}
		if object, ok := v.(map[string]any); name == "" && ok {
			c.objects[component] = append(c.objects[component], object)
		}
		s := c.show(property{component, name})
		s.files[a.Number] = true
		s.add(v)
	})
	for _, d := range diffs {
		c.differf("O%03d (%s): %s", a.Number, op.ID, d)
	}
	if response == nil {
		return
	}
	c.words(a, op, response, ours)
	if ours {
		c.headers(a, op, response)
	}
	c.asked(a, op, match)
	if a.Status < 300 && !anonymous(op) {
		c.differf("O%03d: %s answered nobody, and is described to need a token", a.Number, op.ID)
	}
	if a.Status == http.StatusUnauthorized && anonymous(op) {
		c.differf("O%03d: %s refused nobody, and is described to need no token", a.Number, op.ID)
	}
}

// anonymous is whether an operation may answer a request with no token: its security is
// none, or has {} among what will do.
func anonymous(op spec.Operation) bool {
	security, ok := security(op)
	return ok && (len(security) == 0 || slices.ContainsFunc(security, func(s any) bool { n, _ := s.(node); return len(n) == 0 }))
}

func security(op spec.Operation) ([]any, bool) {
	if op.Ours != nil {
		if s, ok := op.Ours.Node["security"].([]any); ok {
			return s, true
		}
	}
	if op.NPM != nil {
		s, ok := op.NPM.Node["security"].([]any)
		return s, ok
	}
	return nil, false
}

// words holds a body against the examples of its response, where that has any. Every
// refusal has to have some, and one of them its body, in every member and word.
func (c *comparison) words(a seen.Answer, op spec.Operation, response node, ours bool) {
	examples, where := examplesOf(c.api, response, a.Media(), ours), op.ID+" "+strconv.Itoa(a.Status)
	if a.Media() == "" || a.Status < 400 && len(examples) == 0 {
		return
	}
	found := false
	for name, e := range examples {
		if reflect.DeepEqual(plain(e.body), a.Body) {
			found = true
			at := e.at
			if at == "" {
				at = where + " " + name
			}
			if c.examples[at] == nil {
				c.examples[at] = map[int]bool{}
			}
			c.examples[at][a.Number] = true
		}
	}
	if !found {
		c.differf("O%03d (%s): %v is none of the examples of a %d", a.Number, op.ID, a.Body, a.Status)
	}
}

type example struct {
	body any
	node node
	at   string // a component's name, if it is one
}

// examplesOf is the examples of a response in a media type: npm's has one alone, or
// several by name, and ours several.
func examplesOf(api *spec.API, response node, media string, ours bool) map[string]example {
	desc := api.NPM
	if ours {
		desc = api.Ours
	}
	content, _ := response["content"].(node)
	of, _ := content[media].(node)
	out := map[string]example{}
	if schema, _ := of["schema"].(node); schema["example"] != nil {
		out[""] = example{body: schema["example"]}
	}
	if body, ok := of["example"]; ok {
		out[""] = example{body: body}
	}
	named, _ := of["examples"].(node)
	for name, e := range named {
		n, _ := e.(node)
		at, _ := n["$ref"].(string)
		n = desc.Resolve(n)
		out[name] = example{body: n["value"], node: n, at: at}
	}
	return out
}

// plain is a value of the description's as encoding/json would decode it.
func plain(v any) any {
	switch v := v.(type) {
	case int:
		return float64(v)
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = plain(v[i])
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k := range v {
			out[k] = plain(v[k])
		}
		return out
	}
	return v
}

// passing are headers that no response needs to say it has: every answer's own, and those
// of Cloudflare, which stands before npm and not before a twin.
func passing() []string {
	return []string{
		"Accept-Ranges", "Age", "Cf-Cache-Status", "Cf-Ray", "Connection", "Content-Length", "Content-Type", "Date", "Server", "Set-Cookie", "Transfer-Encoding",
		"Nel", "Report-To", "Alt-Svc", "Cf-Request-Id", "Expect-Ct", "Strict-Transport-Security", "X-Frame-Options",
		"X-Github-Backend", "X-Github-Edge-Region", "X-Github-Request-Id", // GitHub's, before the attestations it stores
	}
}

// headersOf is what is described of a response's headers, and of those of every answer of
// its origin, if one is given.
func headersOf(api *spec.API, origin string, response node) map[string]node {
	every, _ := api.Ours.Extension("x-every-answer").(node)
	all, _ := every[origin].(node)
	list, _ := response["headers"].(node)
	out := map[string]node{}
	all = maps.Clone(all)
	if all == nil {
		all = node{}
	}
	maps.Copy(all, list)
	for name, h := range all {
		n, _ := h.(node)
		described := maps.Clone(api.Ours.Resolve(n))
		for k, v := range n {
			if k != "$ref" {
				described[k] = v
			}
		}
		out[http.CanonicalHeaderKey(name)] = described
	}
	return out
}

func (c *comparison) headers(a seen.Answer, op spec.Operation, response node) {
	described := headersOf(c.api, op.Origin, response)
	every, _ := c.api.Ours.Extension("x-every-answer").(node)
	of, _ := every[op.Origin].(node)
	for name := range of {
		h := described[http.CanonicalHeaderKey(name)]
		schema, _ := h["schema"].(node)
		if h["required"] != true || schema["enum"] == nil && schema["pattern"] == nil {
			c.differf("%s: %s is said to be on every answer, and isn't required, or may be anything", op.Origin, name)
		}
		c.inline(op.Origin+" 200 "+name, schema, false)
	}
	for name, values := range a.Header {
		h, ok := described[name]
		if !ok {
			if !slices.Contains(passing(), name) {
				c.differf("O%03d (%s): the header %s isn't described", a.Number, op.ID, name)
			}
			continue
		}
		schema, _ := h["schema"].(node)
		for _, d := range c.api.Ours.Check(schema, values[0], nil) {
			c.differf("O%03d (%s): the header %s%s", a.Number, op.ID, name, strings.TrimPrefix(d, "$"))
		}
	}
	for name, h := range described {
		required, _ := h["required"].(bool)
		if a.Header.Get(name) == "" && required && h["x-optional"] == nil {
			c.differf("O%03d (%s): lacks the header %s", a.Number, op.ID, name)
		}
	}
	types, _ := c.api.Ours.Extension("x-content-types").(node)
	if got, want := a.Header.Get("Content-Type"), fmt.Sprint(types[op.Origin]); a.Media() == "application/json" && got != want {
		c.differf("O%03d (%s): Content-Type %q, want %q", a.Number, op.ID, got, want)
	}
}

// parameters is what is described of an operation's parameters, by name: ours if both do.
func (c *comparison) parameters(op spec.Operation) map[string]node {
	out := map[string]node{}
	for _, d := range []struct {
		desc *restdesc.Description
		op   *restdesc.Operation
	}{{c.api.NPM, op.NPM}, {c.api.Ours, op.Ours}} {
		if d.op == nil {
			continue
		}
		for _, p := range spec.Parameters(d.desc, d.op.Path, d.op) {
			if p["in"] == "path" && !strings.Contains(op.Path, "{"+text(p, "name")+"}") {
				continue // npm's name of one that ours has too
			}
			out[text(p, "name")] = p
		}
	}
	return out
}

func text(n node, key string) string {
	s, _ := n[key].(string)
	return s
}

// asked: what a request had in its query is described, and what its path had is of the
// form described, if it was answered.
func (c *comparison) asked(a seen.Answer, op spec.Operation, match route.Match) {
	parameters := c.parameters(op)
	for name := range a.URL.Query() {
		if p, ok := parameters[name]; !ok || p["in"] != "query" {
			c.differf("O%03d: %s has no parameter %s", a.Number, op.ID, name)
		}
	}
	for name := range a.Request {
		if p, ok := parameters[name]; name != "User-Agent" && a.Request.Get(name) != "*/*" && (!ok || p["in"] != "header") {
			c.differf("O%03d: %s has no header %s", a.Number, op.ID, name)
		}
	}
	if a.Status >= 400 {
		return
	}
	for name, value := range match.Params {
		p, ok := parameters[name]
		if !ok {
			c.differf("O%03d: %s has no parameter %s", a.Number, op.ID, name)
			continue
		}
		schema, _ := p["schema"].(node)
		for _, d := range c.api.Ours.Check(schema, value, nil) {
			c.differf("O%03d: %s's %s%s", a.Number, op.ID, name, strings.TrimPrefix(d, "$"))
		}
	}
}

// numbers is what x-seen has: a number, or several.
func numbers(v any) []int {
	switch v := v.(type) {
	case int:
		return []int{v}
	case []any:
		var out []int
		for _, n := range v {
			i, _ := n.(int)
			out = append(out, i)
		}
		return out
	}
	return nil
}

var (
	plainText = regexp.MustCompile(`^[A-Z]`)
	ofAnswer  = regexp.MustCompile(` \d{3} `) // a header, by where it is
)

func read(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(name) //nolint:gosec // G304: the repository's own files
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// Both descriptions are OpenAPI, and ours has npm's endpoints under npm's own IDs.
func TestLoad(t *testing.T) {
	t.Parallel()
	api := load(t)
	npm, both := 0, 0
	for _, op := range api.Operations {
		if op.NPM != nil {
			npm++
			if op.Ours != nil {
				both++
			}
		}
	}
	if npm != len(api.NPM.Operations) || npm+len(api.Ours.Operations)-both != len(api.Operations) {
		t.Errorf("%d of npm's, %d of ours and %d of both make %d", npm, len(api.Ours.Operations), both, len(api.Operations))
	}
	if _, err := spec.Load(t.TempDir()); err == nil {
		t.Error("an empty directory loads")
	}
}
