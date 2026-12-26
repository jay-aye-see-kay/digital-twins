package spec_test

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/spec"
)

// schemas holds each component of ours against what was seen of it.
func (c *comparison) schemas() {
	for name, s := range c.api.Ours.Schemas() {
		n, _ := s.(node)
		c.schema(name, n)
	}
}

func (c *comparison) schema(name string, s node) {
	if want := unions()[name]; (s["properties"] == nil && kindOfInline(c.api, s) != want) || s["properties"] != nil && want != "" {
		c.differf("%s: is %s, and unions() has %q", name, kindOfInline(c.api, s), want)
	}
	if !plainText.MatchString(name) || !c.sourced(name, s) && s["x-seen"] == nil {
		c.differf("%s: nothing says where it is known from", name)
	}
	properties, _ := s["properties"].(node)
	for p, v := range properties {
		n, _ := v.(node)
		c.property(property{name, p}, n)
	}
	c.inline(name, s, true)
	c.mapped(name, s)
	c.required(name, s, properties)
	c.others(name, s, properties)
}

// inline: an object with members of its own is a component, or nothing would say whose a
// member is; a form refuses something; and the values of a list were seen or are sourced.
func (c *comparison) inline(where string, s node, top bool) {
	if s["nullable"] == true {
		c.nulls = append(c.nulls, where)
	}
	if s["additionalProperties"] == true && top {
		c.opens = append(c.opens, where)
	}
	if _, ok := s["properties"]; ok && !top {
		c.differf("%s: an object inside it, which has to be a component", where)
	}
	if s["type"] == nil && s["$ref"] == nil && s["anyOf"] == nil && s["allOf"] == nil {
		c.differf("%s: a schema that takes anything", where)
	}
	if text(s, "pattern") != "" && !ofAnswer.MatchString(where) {
		c.forms = append(c.forms, where)
	}
	if p := text(s, "pattern"); p != "" && (regexp.MustCompile(p).MatchString("") || regexp.MustCompile(p).MatchString("x y")) {
		c.differf("%s: the form %s takes anything", where, p)
	}
	if more, ok := s["additionalProperties"].(node); ok {
		c.inline(where, more, false)
	}
	if items, ok := s["items"].(node); ok {
		c.inline(where, items, false)
	}
	for _, some := range []string{"anyOf", "allOf", "oneOf"} {
		list, _ := s[some].([]any)
		for _, x := range list {
			n, _ := x.(node)
			c.inline(where, n, false)
		}
	}
	properties, _ := s["properties"].(node)
	for p, v := range properties {
		n, _ := v.(node)
		c.inline(where+"."+p, n, false)
	}
}

// mapped: the values of a map with a list of them were seen, or are sourced beside it.
func (c *comparison) mapped(name string, s node) {
	more, _ := s["additionalProperties"].(node)
	enum, _ := more["enum"].([]any)
	for _, want := range enum {
		found := slices.ContainsFunc(c.objects[name], func(o map[string]any) bool {
			return slices.ContainsFunc(slices.Collect(maps.Values(o)), func(v any) bool { return v == want })
		})
		if !found && !c.sourced(name, more) {
			c.differf("%s: the value %v was never seen, and nothing says where it is known from", name, want)
		}
	}
}

// property: it was seen where it says, and says so if it was; it names a source if it
// wasn't; and its type, its values and its null are what was seen, or are written down
// again in facts_test.go.
func (c *comparison) property(p property, n node) {
	s := c.shown[p]
	if s == nil {
		s = &shown{}
	}
	files := numbers(n["x-seen"])
	for _, f := range files {
		if !s.files[f] {
			c.differf("%s: O%03d hasn't got it", p, f)
		}
	}
	if len(s.files) > 0 && len(files) == 0 {
		c.differf("%s: it was seen, in O%03d, and doesn't say so", p, slices.Min(slices.Collect(maps.Keys(s.files))))
	}
	if !c.sourced(p.String(), n) && len(files) == 0 {
		c.differf("%s: nothing says where it is known from", p)
	}
	if strings.HasPrefix(text(n, "x-from"), "A") && !c.inNPM(p.name) {
		c.differf("%s: npm's description has no such member", p)
	}
	_, resolved := c.api.Ours.Component(n)
	if want := unions()[p.String()]; n["anyOf"] != nil && kindOfInline(c.api, n) != want {
		c.differf("%s: is %s, and unions() has %q", p, kindOfInline(c.api, n), want)
	}
	nullable, _ := n["nullable"].(bool)
	if nullable && !s.null {
		c.differf("%s: null was never seen", p)
	}
	enum, _ := resolved["enum"].([]any)
	unseen := slices.DeleteFunc(slices.Clone(enum), func(v any) bool { return slices.Contains(s.values, plain(v)) })
	if want := unseenValues()[p.String()]; !slices.Equal(want, words(unseen)) {
		c.differf("%s: of its values, %q were never seen, and unseenValues() has %q", p, unseen, want)
	}
	kind, said := kindOf(c.api, n), types()[p.String()]
	switch {
	case len(s.values) == 0 && said == "":
		c.differf("%s: no value was seen: write its type in types(): %s", p, kind)
	case len(s.values) == 0 && said != kind:
		c.differf("%s: of type %s, want %s", p, kind, said)
	case len(s.values) > 0 && said != "":
		c.differf("%s: its values were seen, so types() needn't have it", p)
	}
}

func words(list []any) []string {
	out := make([]string, 0, len(list))
	for _, v := range list {
		out = append(out, fmt.Sprint(v))
	}
	return out
}

// kindOf is a schema in a few words: its type, what it is a list or a map of, its
// component, its alternatives.
func kindOf(api *spec.API, n node) string {
	if name, _ := api.Ours.Component(n); name != "" {
		return name
	}
	return kindOfInline(api, n)
}

func kindOfInline(api *spec.API, n node) string {
	if some, ok := n["anyOf"].([]any); ok {
		kinds := make([]string, len(some))
		for i, s := range some {
			of, _ := s.(node)
			kinds[i] = kindOf(api, of)
		}
		return strings.Join(kinds, "|")
	}
	kind := text(n, "type")
	if items, ok := n["items"].(node); ok {
		kind = "[]" + kindOf(api, items)
	}
	switch more := n["additionalProperties"].(type) {
	case node:
		kind = "map of " + kindOf(api, more)
	case bool:
		kind = "any object"
	}
	return kind
}

// inNPM is whether npm's description has a member of a name, anywhere.
func (c *comparison) inNPM(name string) bool {
	found := false
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case []any:
			for _, x := range v {
				walk(x)
			}
		case node:
			found = found || v[name] != nil
			for _, x := range v {
				walk(x)
			}
		}
	}
	walk(c.api.NPM.Extension("paths"))
	walk(c.api.NPM.Extension("components"))
	return found
}

// required: a member is required if every object that was seen has it, but for those with a
// reason (x-optional); and one that isn't there (x-absent) wasn't seen.
func (c *comparison) required(name string, s, properties node) {
	list, _ := s["required"].([]any)
	required := make([]string, 0, len(list))
	for _, r := range list {
		required = append(required, fmt.Sprint(r))
	}
	optional, _ := s["x-optional"].(node)
	for r := range optional {
		if slices.Contains(required, r) || properties[r] == nil {
			c.differf("%s.%s: said to be optional, and it is required or isn't there", name, r)
		}
	}
	for _, r := range required {
		if properties[r] == nil {
			c.differf("%s.%s: required, and not described", name, r)
		}
	}
	absent, _ := s["x-absent"].(node)
	for a := range absent {
		if properties[a] != nil {
			c.differf("%s.%s: said not to be there, and it is described", name, a)
		}
	}
	objects := c.objects[name]
	if len(objects) == 0 {
		if want := requires()[name]; (len(required) > 0 || want != nil) && !slices.Equal(slices.Sorted(slices.Values(required)), want) {
			c.differf("%s: never seen, and requires %q: requires() has %q", name, slices.Sorted(slices.Values(required)), want)
		}
		return
	}
	if _, ok := requires()[name]; ok {
		c.differf("%s: it was seen, so requires() needn't have it", name)
	}
	for p := range properties {
		always := !slices.ContainsFunc(objects, func(o map[string]any) bool { _, ok := o[p]; return !ok })
		if always && !slices.Contains(required, p) && optional[p] == nil {
			c.differf("%s.%s: every one of %d has it, and it isn't required", name, p, len(objects))
		}
		if !always && optional[p] != nil {
			c.differf("%s.%s: it isn't on every one, so needs no reason", name, p)
		}
	}
}

// others: of an object that is open, what it isn't described to have and was seen is
// listed (x-publishers), and no more than that.
func (c *comparison) others(name string, s, properties node) {
	more, open := s["additionalProperties"].(bool)
	list, _ := s["x-publishers"].([]any)
	if open && more && len(list) == 0 && len(c.objects[name]) > 0 && answered(name) {
		c.differf("%s: open, and doesn't say what else was seen", name)
	}
	if len(list) == 0 {
		return
	}
	if !open || !more {
		c.differf("%s: lists what a publisher may have, and is closed", name)
	}
	unlisted := map[string]bool{}
	for _, o := range c.objects[name] {
		for k := range o {
			if properties[k] == nil {
				unlisted[k] = true
			}
		}
	}
	var want []string
	for _, x := range list {
		want = append(want, fmt.Sprint(x))
	}
	if got := slices.Sorted(maps.Keys(unlisted)); !slices.Equal(got, want) {
		c.differf("%s: x-publishers has %q, and what was seen and isn't described is %q", name, want, got)
	}
}

// pages holds the members of R2's two forms, copied in facts_test.go, against the schemas.
func (c *comparison) pages() {
	for schema, want := range listed() {
		s, _ := c.api.Ours.Schemas()[schema].(node)
		properties, _ := s["properties"].(node)
		absent, _ := s["x-absent"].(node)
		for _, name := range want {
			n, _ := properties[name].(node)
			if n == nil && absent[name] == nil {
				c.differf("%s.%s: R2 has it", schema, name)
			}
			if n != nil && !strings.HasPrefix(text(n, "x-from"), "R2") {
				c.differf("%s.%s: R2 has it, and it doesn't say so", schema, name)
			}
		}
		for name, v := range properties {
			if n, _ := v.(node); strings.HasPrefix(text(n, "x-from"), "R2") && !slices.Contains(want, name) {
				c.differf("%s.%s: R2 hasn't got it", schema, name)
			}
		}
	}
}
