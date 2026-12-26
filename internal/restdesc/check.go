package restdesc

import (
	"fmt"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strings"
)

// Unknown is a value that is known to be there, and not what it is: Check asks nothing of
// it. Evidence that was cut down has them.
type Unknown struct{}

// Check says how a decoded JSON value differs from a schema of the description:
// nothing if it fits. It is stricter than OpenAPI in one way. A property the
// schema doesn't list is a difference, unless the schema has
// additionalProperties, because a field no page shows is one the twin must not
// serve in silence. Of anyOf and oneOf a value has to fit one, and what is reported is
// how it differs from the one it is nearest to. A schema with no type takes any.
//
// see, if it isn't nil, is called for each property met, with the component
// schema it is in, and for each object itself, with no property.
func (d *Description) Check(schema Node, v any, see func(component, property string, v any)) []string {
	c := &checker{schemas: d.Schemas(), see: see}
	c.value("", "$", schema, v)
	return c.diffs
}

type checker struct {
	schemas Node
	see     func(component, property string, v any)
	diffs   []string
}

func (c *checker) differf(at, format string, args ...any) {
	c.diffs = append(c.diffs, at+": "+fmt.Sprintf(format, args...))
}

// resolve follows a $ref, or the one an allOf wraps to give it siblings, and
// says whether null is allowed on the way.
func (c *checker) resolve(component string, schema Node) (string, Node, bool) {
	nullable, _ := schema["nullable"].(bool)
	if all, ok := schema["allOf"].([]any); ok && len(all) == 1 {
		schema, _ = all[0].(Node)
	}
	if ref := str(schema, "$ref"); ref != "" {
		component = ref[strings.LastIndex(ref, "/")+1:]
		schema, _ = c.schemas[component].(Node)
	}
	return component, schema, nullable
}

func (c *checker) value(component, at string, schema Node, v any) {
	component, schema, nullable := c.resolve(component, schema)
	if _, unknown := v.(Unknown); unknown {
		return
	}
	if some := alternatives(schema); some != nil && (v != nil || !nullable) {
		c.oneOf(component, at, some, v)
		return
	}
	want := str(schema, "type")
	switch got := typeOf(v); {
	case want == "" && schema["nullable"] == nil:
		// Any value.
	case got == "null":
		if !nullable {
			c.differf(at, "null, which isn't allowed")
		}
		return
	case got != want && (got != "integer" || want != "number"):
		c.differf(at, "%s, want %s", got, want)
		return
	}
	if enum, ok := schema["enum"].([]any); ok && !slices.ContainsFunc(enum, func(e any) bool { return reflect.DeepEqual(number(e), number(v)) }) {
		c.differf(at, "%v isn't one of %v", v, enum)
	}
	if text, ok := v.(string); ok && str(schema, "pattern") != "" {
		if re, err := regexp.Compile(str(schema, "pattern")); err != nil || !re.MatchString(text) {
			c.differf(at, "%q isn't of the form %s", text, str(schema, "pattern"))
		}
	}
	switch v := v.(type) {
	case []any:
		items, _ := schema["items"].(Node)
		for i, x := range v {
			c.value(component, fmt.Sprintf("%s[%d]", at, i), items, x)
		}
	case map[string]any:
		c.object(component, at, schema, v)
	}
}

// alternatives are the schemas of an anyOf or a oneOf, or nil.
func alternatives(schema Node) []any {
	if some, ok := schema["anyOf"].([]any); ok {
		return some
	}
	some, _ := schema["oneOf"].([]any)
	return some
}

// oneOf checks a value against the first of some schemas that it fits, or the one it
// differs from least. What the others would have seen isn't told.
func (c *checker) oneOf(component, at string, some []any, v any) {
	type sight struct {
		component, property string
		v                   any
	}
	var (
		best   []string
		sights []sight
	)
	for i, s := range some {
		var seen []sight
		try := &checker{schemas: c.schemas}
		if c.see != nil {
			try.see = func(component, property string, v any) { seen = append(seen, sight{component, property, v}) }
		}
		node, _ := s.(Node)
		try.value(component, at, node, v)
		if i == 0 || len(try.diffs) < len(best) {
			best, sights = try.diffs, seen
		}
	}
	c.diffs = append(c.diffs, best...)
	for _, s := range sights {
		c.see(s.component, s.property, s.v)
	}
}

// number is a whole number of the description's as JSON has it, and any other value as it
// is: YAML's 400 is an int, and a body's a float64.
func number(v any) any {
	switch v := v.(type) {
	case int:
		return float64(v)
	case int64:
		return float64(v)
	case uint64:
		return float64(v)
	}
	return v
}

func (c *checker) object(component, at string, schema Node, v map[string]any) {
	properties, _ := schema["properties"].(Node)
	if c.see != nil && properties != nil {
		c.see(component, "", v)
	}
	required, _ := schema["required"].([]any)
	for _, name := range required {
		if _, ok := v[fmt.Sprint(name)]; !ok {
			c.differf(at, "lacks %v", name)
		}
	}
	for _, k := range sortedKeys(v) {
		if prop, ok := properties[k].(Node); ok {
			if c.see != nil {
				c.see(component, k, v[k])
			}
			c.value(component, at+"."+k, prop, v[k])
			continue
		}
		switch more := schema["additionalProperties"].(type) {
		case bool:
			if !more {
				c.differf(at, "%s isn't described", k)
			}
		case Node:
			c.value(component, at+"."+k, more, v[k])
		default:
			c.differf(at, "%s isn't described", k)
		}
	}
}

// typeOf is a decoded value's JSON type. A whole number is an integer.
func typeOf(v any) string {
	switch v := v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case string:
		return "string"
	case float64:
		if v == math.Trunc(v) {
			return "integer"
		}
		return "number"
	case []any:
		return "array"
	default:
		return "object"
	}
}
