package spec_test

import (
	"fmt"
	"maps"
	"net/url"
	"reflect"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/seen"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/spec"
)

// sourced is whether a part of ours says where it is known from, or that it is believed. A
// source that nobody has is reported.
func (c *comparison) sourced(what string, n node) bool {
	from := text(n, "x-from")
	if from != "" && c.api.Source(from) == "" {
		c.differf("%s: no source %q", what, from)
	}
	return from != "" || text(n, "x-believed") != ""
}

// operation holds what ours says of an operation against what was seen of it, and against
// npm's own description of it, if there is one.
func (c *comparison) operation(op spec.Operation) {
	if op.Ours == nil {
		for status, answers := range c.at[op.ID] {
			if d, _ := c.api.Response(op, status); d == nil {
				c.differf("%s: %d answers with a %s, and none described", op.ID, len(answers), status)
			}
		}
		return
	}
	if !c.sourced(op.ID, op.Ours.Node) {
		c.differf("%s: nothing says where it is known from", op.ID)
	}
	if text(op.Ours.Node, "summary") == "" {
		c.differf("%s: no summary", op.ID)
	}
	for _, status := range op.Ours.Statuses() {
		c.response(op, status)
	}
	if op.NPM == nil && !slices.ContainsFunc(op.Ours.Statuses(), func(s string) bool { return s < "400" || s == "default" }) && op.ID != "getDistTag" {
		c.differf("%s: nothing says what a success is", op.ID)
	}
	c.body(op)
	c.securityOf(op)
	c.differs(op)
	for _, p := range spec.Parameters(c.api.Ours, op.Ours.Path, op.Ours) {
		c.parameter(op, p)
	}
}

// body: a request's body is asked for, and is one that the client was seen to send, or is in
// unseenBodies.
func (c *comparison) body(op spec.Operation) {
	body, ok := op.Ours.Node["requestBody"].(node)
	if !ok {
		return
	}
	if body["required"] != true {
		c.differf("%s: its body isn't required, and nothing says that it needn't be there", op.ID)
	}
	content, _ := body["content"].(node)
	schema, _ := spec.Content(body, "application/json")
	c.inline(op.ID+"'s body", schema, false)
	sent := slices.ContainsFunc(c.sent, func(r request) bool {
		at, err := url.Parse(spec.Registry + r.URL)
		if err != nil {
			return false
		}
		of, _, ok := c.find(r.Method, at)
		return ok && of.ID == op.ID
	})
	if want := unseenBodies()[op.ID]; !sent && kindsOf(c.api, content) != want || sent && want != "" {
		c.differf("%s: takes %s, sent by the client: %t, and unseenBodies() has %q", op.ID, kindsOf(c.api, content), sent, want)
	}
}

// kindsOf is each media type of some content, with its schema.
func kindsOf(api *spec.API, content node) string {
	out := make([]string, 0, len(content))
	for media, m := range content {
		of, _ := m.(node)
		schema, _ := of["schema"].(node)
		out = append(out, media+" "+kindOf(api, schema))
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

// blank is an operation's route without the names of its parameters.
func blank(op spec.Operation) string {
	return op.Method + " " + strings.TrimPrefix(op.Origin, "https://") + params.ReplaceAllString(op.Path, "{}")
}

// endpoints: what npm's client asks for (asked) and what the pages have (documented) is
// described, and ours has no endpoint but those; and what is left out says why.
func (c *comparison) endpoints() {
	known := map[string]bool{"GET registry.npmjs.org/-/package/{}/dist-tags/{}": true} // seen to be refused
	for path, where := range asked() {
		for part := range strings.SplitSeq(where, "; ") {
			method, _, _ := strings.Cut(part, " ")
			known[method+" registry.npmjs.org"+path] = true
		}
	}
	client := len(known)
	for _, route := range documented() {
		known[route] = true
	}
	if len(known) != client+len(documented()) {
		c.differf("documented() has what asked() has")
	}
	described := map[string]bool{}
	for _, op := range c.api.Operations {
		described[blank(op)] = true
		if op.NPM == nil && !known[blank(op)] {
			c.differf("%s: %s is in neither asked() nor documented()", op.ID, blank(op))
		}
	}
	for route := range known {
		if !described[route] {
			c.differf("no operation for %s", route)
		}
	}
	left, _ := c.api.Ours.Extension("x-left-out").([]any)
	if len(left) != len(leftOut()) {
		c.differf("x-left-out: %d, and leftOut() has %d", len(left), len(leftOut()))
	}
	for i, l := range left {
		n, _ := l.(node)
		if c.api.Source(text(n, "from")) == "" || text(n, "why") == "" || i < len(leftOut()) && !strings.HasPrefix(text(n, "what"), leftOut()[i]) {
			c.differf("x-left-out: %v", n)
		}
	}
}

// stale: what facts_test.go says is of something that is there.
func (c *comparison) stale() {
	has := func(where string) bool {
		schema, name, member := strings.Cut(where, ".")
		s, ok := c.api.Ours.Schemas()[schema].(node)
		properties, _ := s["properties"].(node)
		return ok && (!member || properties[name] != nil)
	}
	for _, list := range [][]string{slices.Collect(maps.Keys(types())), slices.Collect(maps.Keys(unseenValues())), slices.Collect(maps.Keys(requires())), slices.Collect(maps.Keys(unions()))} {
		for _, where := range list {
			if !has(where) {
				c.differf("%s: facts_test.go has it, and it isn't described", where)
			}
		}
	}
	named := map[string]bool{}
	for _, op := range c.api.Operations {
		if op.Ours == nil {
			continue
		}
		for _, p := range spec.Parameters(c.api.Ours, op.Ours.Path, op.Ours) {
			named[text(p, "name")] = true
			named[op.ID+" "+text(p, "name")] = true
		}
	}
	for _, name := range slices.Concat(slices.Collect(maps.Keys(limits())), slices.Collect(maps.Keys(parameterTypes())), documentedParameters()) {
		if !named[name] {
			c.differf("no parameter %s, which facts_test.go has", name)
		}
	}
	c.places("a form", c.forms, forms())
	c.places("a null", c.nulls, nulls())
	c.places("any member", c.opens, opens())
	for what := range unseenAnswers() {
		id, rest, _ := strings.Cut(what, " ")
		status, header, _ := strings.Cut(rest, " ")
		op, _ := c.api.Find(id)
		if op.Ours == nil || c.api.Ours.Response(*op.Ours, status) == nil || header != "" && headersOf(c.api, "", c.api.Ours.Response(*op.Ours, status))[header] == nil {
			c.differf("%s: unseenAnswers() has it, and it isn't described", what)
		}
	}
	for id := range unseenBodies() {
		if op, _ := c.api.Find(id); op.Ours == nil || op.Ours.Node["requestBody"] == nil {
			c.differf("%s: unseenBodies() has it, and it takes none", id)
		}
	}
}

// places holds where ours has something against the list of facts_test.go.
func (c *comparison) places(what string, got, want []string) {
	got = slices.Compact(slices.Sorted(slices.Values(got)))
	if !slices.Equal(got, want) {
		c.differf("%s: at %q, and facts_test.go has %q", what, got, want)
	}
}

func (c *comparison) response(op spec.Operation, status string) {
	what, response := op.ID+" "+status, c.api.Ours.Response(*op.Ours, status)
	if status == "default" { // what isn't known: by npm's description, or by nobody
		if op.NPM == nil && text(response, "x-unknown") == "" {
			c.differf("%s: nothing says why it isn't described", what)
		}
		if len(c.at[op.ID]) > 0 && len(op.Ours.Statuses()) == 1 && op.NPM == nil {
			c.differf("%s: it was seen, and isn't described", what)
		}
		return
	}
	var files []int
	for _, a := range c.at[op.ID][status] {
		files = append(files, a.Number)
	}
	if got := numbers(response["x-seen"]); !slices.Equal(got, files) {
		c.differf("%s: x-seen %v, and it was seen in %v", what, got, files)
	}
	if !c.sourced(what, response) && len(files) == 0 {
		c.differf("%s: it wasn't seen, and nothing says where it is known from", what)
	}
	content, _ := response["content"].(node)
	if want := unseenAnswers()[what]; len(files) == 0 && kindsOf(c.api, content) != want {
		c.differf("%s: %s, and unseenAnswers() has %q", what, kindsOf(c.api, content), want)
	}
	for media, m := range content {
		of, _ := m.(node)
		schema, _ := of["schema"].(node)
		c.inline(what, schema, false)
		if media == "application/octet-stream" && (text(schema, "type") != "string" || text(schema, "format") != "binary") {
			c.differf("%s: %s isn't bytes", what, media)
		}
		if len(files) > 0 && !slices.ContainsFunc(c.at[op.ID][status], func(a seen.Answer) bool { return a.Media() == media }) {
			c.differf("%s: %s wasn't seen", what, media)
		}
		c.examplesHold(what, schema, examplesOf(c.api, response, media, true))
	}
	for name, h := range headersOf(c.api, "", response) {
		c.header(what, name, h, c.at[op.ID][status])
	}
}

func (c *comparison) examplesHold(what string, schema node, examples map[string]example) {
	for name, e := range examples {
		at := e.at
		if at == "" {
			at = what + " " + name
		}
		if e.node == nil {
			c.differf("%s: an example with no name", what)
			continue
		}
		c.exampleSeen(at, e.node)
		for _, d := range c.api.Ours.Check(schema, plain(e.body), nil) {
			c.differf("%s: its example %s: %s", what, name, d)
		}
	}
}

// header: one that is described was on the answers, on every one if it is required and not
// if it isn't, or names a source; and has a value or a form.
func (c *comparison) header(what, name string, h node, answers []seen.Answer) {
	n := 0
	for _, a := range answers {
		if a.Header.Get(name) != "" {
			n++
		}
	}
	schema, _ := h["schema"].(node)
	c.inline(what+" "+name, schema, false)
	if free := name == "Npm-Notice" || name == "Retry-After"; free == (schema["enum"] != nil || schema["pattern"] != nil) {
		c.differf("%s: the header %s: has a value or a form of its own: %t", what, name, !free)
	}
	if want := unseenAnswers()[what+" "+name]; n == 0 && text(schema, "type") != want {
		c.differf("%s: the header %s is of type %q, and unseenAnswers() has %q", what, name, text(schema, "type"), want)
	}
	switch {
	case n == 0 && !c.sourced(what+" "+name, h):
		c.differf("%s: the header %s wasn't seen, and nothing says where it is known from", what, name)
	case n > 0 && n == len(answers) && (h["required"] != true || h["x-optional"] != nil):
		c.differf("%s: the header %s was on every answer, and isn't required", what, name)
	}
}

func (c *comparison) exampleSeen(at string, e node) {
	files := slices.Sorted(maps.Keys(c.examples[at]))
	if got := numbers(e["x-seen"]); !slices.Equal(got, files) {
		c.differf("%s: the example's x-seen is %v, and it was seen in %v", at, got, files)
	}
	if len(files) == 0 && !c.sourced(at, e) {
		c.differf("%s: the example wasn't seen, and nothing says where it is known from", at)
	}
}

// securityOf: every endpoint that is ours alone says whether it needs a token, and one of
// npm's that says another thing than npm's says why.
func (c *comparison) securityOf(op spec.Operation) {
	_, says := op.Ours.Node["security"].([]any)
	if op.NPM == nil {
		if !says && op.ID != "getStarred" { // nobody knows: only an old client asks
			c.differf("%s: it doesn't say whether it needs a token", op.ID)
		}
		return
	}
	alone := op
	alone.Ours = nil
	if says && anonymous(op) != anonymous(alone) && text(op.Ours.Node, "x-differs") == "" {
		c.differf("%s: who may ask differs from npm's description, and nothing says so", op.ID)
	}
}

// differs: where ours has something else than npm's description, it says what was seen
// (x-differs), and it is so: npm's own refuses that. And what npm's description takes
// isn't said to differ.
func (c *comparison) differs(op spec.Operation) {
	clientAlone := strings.HasSuffix(op.ID, "AsClient")
	if op.NPM == nil {
		if got := text(op.Ours.Node, "x-differs") != ""; got != clientAlone {
			c.differf("%s: says that it differs: %t, and npm's description hasn't got it", op.ID, got)
		}
		return
	}
	alone := op
	alone.Ours = nil
	for _, status := range op.Ours.Statuses() {
		if status == "default" {
			continue
		}
		refused := false
		for _, a := range c.at[op.ID][status] {
			_, response := c.api.Response(alone, status)
			if response == nil || len(c.api.Check(alone, a.Status, a.Media(), a.Body, nil)) > 0 || !c.said(response, a) {
				refused = true
			}
		}
		if says := text(c.api.Ours.Response(*op.Ours, status), "x-differs") != ""; says != refused {
			c.differf("%s %s: says that it differs from npm's description: %t, and the answers do: %t", op.ID, status, says, refused)
		}
	}
	if _, body := op.Ours.Node["requestBody"]; body && (text(op.Ours.Node, "x-differs") == "" || !c.refused[op.ID]) {
		c.differf("%s: another request than npm's description has: that has to be said, and the client has to send one that npm's refuses: %t", op.ID, c.refused[op.ID])
	}
}

// said is whether a body is among a response's examples of npm's, or the values in it are
// among those of one: read-write is in the example alone.
func (c *comparison) said(response node, a seen.Answer) bool {
	examples := examplesOf(c.api, response, a.Media(), false)
	if len(examples) == 0 {
		return true
	}
	for _, e := range examples {
		if reflect.DeepEqual(plain(e.body), a.Body) {
			return true
		}
		want, _ := e.body.(node)
		got, _ := a.Body.(map[string]any)
		schema, _ := spec.Content(response, a.Media())
		if a.Status < 300 && schema["additionalProperties"] == nil {
			return true // an example of something else, of the same shape
		}
		for _, v := range got {
			if slices.Contains(slices.Collect(maps.Values(want)), v) {
				return true
			}
		}
	}
	return false
}

// parameter: one was in the requests that it says it was, or it names a source; and its
// limits are those of the pages.
func (c *comparison) parameter(op spec.Operation, p node) {
	name := text(p, "name")
	what := op.ID + "'s " + name
	if !c.sourced(what, p) && p["x-seen"] == nil {
		c.differf("%s: nothing says where it is known from", what)
	}
	byNumber := map[int]seen.Answer{}
	for _, a := range c.answers {
		byNumber[a.Number] = a
	}
	for _, n := range numbers(p["x-seen"]) {
		a, ok := byNumber[n]
		if !ok || !has(c, a, p) {
			c.differf("%s: O%03d has none", what, n)
		}
	}
	for _, a := range c.answers {
		if of, _, ok := c.find(a.Method, a.URL); ok && of.ID == op.ID && p["x-seen"] == nil && has(c, a, p) {
			c.differf("%s: O%03d has it, and it doesn't say that it was seen", what, a.Number)
			break
		}
	}
	if (p["required"] == true) != (p["in"] == "path" || slices.Contains([]string{"text", "authId", "key"}, name)) {
		c.differf("%s: required: %v", what, p["required"])
	}
	schema, _ := p["schema"].(node)
	if want := limits()[name]; fmt.Sprint(schema["default"], schema["maximum"]) != fmt.Sprint(want.standard, want.most) {
		c.differf("%s: %v if not said and %v at most, and the pages' %v and %v", what, schema["default"], schema["maximum"], want.standard, want.most)
	}
	want := "string"
	if p["in"] == "query" {
		want = parameterTypes()[name]
	}
	if text(schema, "type") != want {
		c.differf("%s: of type %q, want %q", what, text(schema, "type"), want)
	}
	c.inline(what, schema, false)
	if op.NPM != nil && p["in"] == "query" && text(op.Ours.Node, "x-differs") == "" {
		alone := op
		alone.Ours = nil
		if c.parameters(alone)[name] == nil {
			c.differf("%s: npm's description hasn't got it, and nothing says so", what)
		}
	}
}

// has is whether a request had a parameter.
func has(c *comparison, a seen.Answer, p node) bool {
	name := text(p, "name")
	switch p["in"] {
	case "query":
		_, ok := a.URL.Query()[name]
		return ok || name == "text" && slices.Contains([]int{53}, a.Number) // refused for it
	case "header":
		return a.Request.Get(name) != ""
	}
	_, match, ok := c.find(a.Method, a.URL)
	_, in := match.Params[name]
	return ok && in
}
