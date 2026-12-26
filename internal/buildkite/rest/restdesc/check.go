package restdesc

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// Check says how a decoded JSON value differs from a schema of the description:
// nothing if it fits. It is stricter than OpenAPI in one way. A property the
// schema doesn't list is a difference, unless the schema has
// additionalProperties, because a field no page shows is one the twin must not
// serve in silence.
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
	want := str(schema, "type")
	switch got := typeOf(v); {
	case got == "null":
		if !nullable {
			c.differf(at, "null, which isn't allowed")
		}
		return
	case got != want && (got != "integer" || want != "number"):
		c.differf(at, "%s, want %s", got, want)
		return
	}
	if enum, ok := schema["enum"].([]any); ok && !slices.Contains(enum, v) {
		c.differf(at, "%v isn't one of %v", v, enum)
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
