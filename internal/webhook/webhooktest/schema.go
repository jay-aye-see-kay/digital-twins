package webhooktest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/mail"
	"net/url"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// errSchemas means schemas.json or omitted.txt is wrong.
var errSchemas = errors.New("webhook schemas")

// node is one schema, with the keywords gen keeps.
type node struct {
	Ref                  string           `json:"$ref"`
	Type                 string           `json:"type"`
	Nullable             bool             `json:"nullable"`
	Enum                 []any            `json:"enum"`
	Format               string           `json:"format"`
	Minimum              *float64         `json:"minimum"`
	Maximum              *float64         `json:"maximum"`
	MaxItems             *int             `json:"maxItems"`
	Required             []string         `json:"required"`
	Properties           map[string]*node `json:"properties"`
	AdditionalProperties json.RawMessage  `json:"additionalProperties"`
	Items                *node            `json:"items"`
	AllOf                []*node          `json:"allOf"`
	AnyOf                []*node          `json:"anyOf"`
	OneOf                []*node          `json:"oneOf"`
}

// Validator checks payloads against GitHub's schemas, more strictly than JSON
// Schema: a field the schema doesn't have is a problem, and so is one it has
// that is missing, required or not, unless omitted.txt says why.
type Validator struct {
	Bodies  map[string]string `json:"bodies"`
	Schemas map[string]*node  `json:"schemas"`
	omitted []omission
	// corrected are what the schemas have wrong: fields sent beyond them,
	// nulls they don't allow, and values their lists of values lack.
	extra, null, values []omission
}

// omission is a line of omitted.txt: a field of a named schema, by its path
// there ("hook.config.secret", "[].name" in a list, "*.user.email" at any
// depth, "app.permissions.*" for every member of an object), that the twin leaves out, or for a line that starts "?" sometimes
// does. A line of corrected.txt names its field the same way.
type omission struct {
	schema, path, reason string
	sometimes            bool
	value                string // for a line of values
	// pattern is whether schema is a pattern of path.Match, not a name:
	// listed compares a name without matching it.
	pattern bool
	// ending is what the path of a field at any depth ends with, ".user.email", and object
	// what that of each member of an object begins with, ".app.permissions.", both of a
	// path with a "." before it; or "".
	ending, object string
}

// named sets the schema and path a line's field names.
func (o *omission) named(field string) {
	o.schema, o.path, _ = strings.Cut(field, ".")
	o.pattern = strings.ContainsAny(o.schema, `*?[\`)
	if rest, ok := strings.CutPrefix(o.path, "*."); ok {
		o.ending = "." + rest
	}
	if object, ok := strings.CutSuffix("."+o.path, "*"); ok && strings.HasSuffix(object, ".") {
		o.object = object
	}
}

func newValidator(schemas []byte, omitted, corrected string) (*Validator, error) {
	dec := json.NewDecoder(bytes.NewReader(schemas))
	dec.DisallowUnknownFields() // a keyword this doesn't check
	v := &Validator{}
	if err := dec.Decode(v); err != nil {
		return nil, fmt.Errorf("%w: %w", errSchemas, err)
	}
	for _, schema := range v.Schemas {
		schema.shareMembers()
	}
	seen := map[string]bool{}
	for line := range strings.Lines(omitted) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		field, reason, _ := strings.Cut(line, " ")
		o := omission{reason: strings.TrimSpace(reason)}
		field, o.sometimes = strings.CutPrefix(field, "?")
		o.named(field)
		some, _ := v.has(o)
		switch {
		case seen[field]:
			return nil, fmt.Errorf("%w: omitted.txt lists %s twice", errSchemas, field)
		case o.reason == "":
			return nil, fmt.Errorf("%w: omitted.txt gives no reason for %s", errSchemas, field)
		case !some:
			return nil, fmt.Errorf("%w: omitted.txt lists %s, which no schema has", errSchemas, field)
		}
		seen[field] = true
		v.omitted = append(v.omitted, o)
	}
	if err := v.correct(corrected); err != nil {
		return nil, err
	}
	return v, nil
}

// shareMembers lets the branches of an allOf describe one object between them:
// where two have the same object in them, each gets the members of both, or a
// member one describes would be unknown to the other.
func (n *node) shareMembers() {
	if n == nil {
		return
	}
	whole := map[string]*node{}
	for _, branch := range n.AllOf {
		for name, p := range branch.Properties {
			if p.Properties == nil {
				continue
			}
			if whole[name] == nil {
				whole[name] = &node{Properties: map[string]*node{}}
			}
			for member, schema := range p.Properties {
				if whole[name].Properties[member] == nil {
					whole[name].Properties[member] = schema
				}
			}
		}
	}
	for _, branch := range n.AllOf {
		for name, p := range branch.Properties {
			for member, schema := range whole[name].members() {
				if p.Properties != nil && p.Properties[member] == nil {
					p.Properties[member] = schema
				}
			}
		}
	}
	for _, child := range slices.Concat(n.AllOf, n.AnyOf, n.OneOf, slices.Collect(maps.Values(n.Properties)), []*node{n.Items}) {
		child.shareMembers()
	}
}

func (n *node) members() map[string]*node {
	if n == nil {
		return nil
	}
	return n.Properties
}

// correct reads corrected.txt.
func (v *Validator) correct(corrected string) error {
	seen := map[string]bool{}
	for line := range strings.Lines(corrected) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		field, rest, _ := strings.Cut(line, " ")
		kind, reason, _ := strings.Cut(rest, " ")
		kind, value, _ := strings.Cut(kind, ":")
		o := omission{reason: strings.TrimSpace(reason), value: value}
		o.named(field)
		some, lacks := v.has(o)
		// A list of values can lack several, each a line of its own.
		once := field
		if kind == "value" {
			once += ":" + value
		}
		switch {
		case seen[once]:
			return fmt.Errorf("%w: corrected.txt lists %s twice", errSchemas, field)
		case o.reason == "":
			return fmt.Errorf("%w: corrected.txt gives no reason for %s", errSchemas, field)
		case kind == "extra" && lacks:
			v.extra = append(v.extra, o)
		case kind == "null" && some:
			v.null = append(v.null, o)
		case kind == "value" && value != "" && some:
			v.values = append(v.values, o)
		default:
			return fmt.Errorf("%w: corrected.txt's %s: want extra and a field a schema lacks, or null or value:one and one there is", errSchemas, line)
		}
		seen[once] = true
	}
	return nil
}

// has reports whether an omission names a field that some schema has, and
// whether one it matches lacks it.
func (v *Validator) has(o omission) (some, lacks bool) {
	for name, s := range v.Schemas {
		if ok, _ := path.Match(o.schema, name); ok {
			there := s.has(o.path)
			some, lacks = some || there, lacks || !there
		}
	}
	return some, lacks
}

// has reports whether the schema itself, not one it refers to, has the path.
func (n *node) has(field string) bool {
	if n == nil {
		return false
	}
	for _, branch := range slices.Concat(n.AllOf, n.AnyOf, n.OneOf) {
		if branch.has(field) {
			return true
		}
	}
	if rest, ok := strings.CutPrefix(field, "[]"); ok {
		return n.Items.has(strings.TrimPrefix(rest, "."))
	}
	if field == "*" {
		return len(n.Properties) > 0
	}
	if rest, ok := strings.CutPrefix(field, "*."); ok {
		return n.has(rest) || n.Items.has(field) || slices.ContainsFunc(slices.Collect(maps.Values(n.Properties)), func(p *node) bool { return p.has(field) })
	}
	name, rest, nested := strings.Cut(field, ".")
	name, list := strings.CutSuffix(name, "[]")
	p, ok := n.Properties[name]
	switch {
	case !ok:
		return false
	case list && !nested:
		return p.Items != nil
	case list:
		return p.has("[]." + rest)
	case nested:
		return p.has(rest)
	}
	return true
}

// Payload is what is wrong with a payload named "event action", empty for
// nothing.
func (v *Validator) Payload(name string, body []byte) []string {
	schema, ok := v.Bodies[name]
	if !ok {
		return []string{"it isn't in events.txt: add it and run mise run gen (docs/webhooks.md#adding-an-event)"}
	}
	return v.Schema(schema, body)
}

// Schema is what is wrong with a value of a named schema.
func (v *Validator) Schema(name string, body []byte) []string {
	s, ok := v.Schemas[name]
	if !ok {
		return []string{"schemas.json has no schema " + name}
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return []string{err.Error()}
	}
	return v.value(s, value, place{schema: name}).problems
}

// place is where a value is: at in the payload, and path in a named schema.
type place struct{ at, schema, path string }

func (p place) String() string {
	if p.at == "" {
		return "the payload"
	}
	return p.at
}

func (p place) property(name string) place {
	join := func(a string) string {
		if a == "" {
			return name
		}
		return a + "." + name
	}
	return place{at: join(p.at), schema: p.schema, path: join(p.path)}
}

func (p place) item(i int) place {
	return place{at: p.at + "[" + strconv.Itoa(i) + "]", schema: p.schema, path: p.path + "[]"}
}

// result is what checking a value found: its problems, and for an object the
// members some schema accounts for (open: any).
type result struct {
	problems []string
	known    map[string]bool
	open     bool
}

func (r *result) problemf(p place, format string, args ...any) {
	r.problems = append(r.problems, p.String()+": "+fmt.Sprintf(format, args...))
}

func (r *result) merge(o result) {
	r.problems = append(r.problems, o.problems...)
	r.open = r.open || o.open
	if r.known == nil {
		r.known = map[string]bool{}
	}
	maps.Copy(r.known, o.known)
}

// value checks a value whole: against its schema, and for members no schema has.
func (v *Validator) value(s *node, value any, p place) result {
	r := v.check(s, value, p)
	if members, ok := value.(map[string]any); ok && !r.open {
		for _, name := range slices.Sorted(maps.Keys(members)) {
			if _, extra := listed(v.extra, p.property(name)); !r.known[name] && !extra {
				r.problemf(p.property(name), "isn't in GitHub's schema (%s)", p.schema)
			}
		}
	}
	return r
}

func (v *Validator) check(s *node, value any, p place) result {
	var r result
	if value == nil {
		if _, corrected := listed(v.null, p); !corrected && !v.nullable(s) {
			r.problemf(p, "is null, which GitHub's schema doesn't allow (%s)", p.schema)
		}
		return r
	}
	if s.Ref != "" {
		return v.check(v.Schemas[s.Ref], value, place{at: p.at, schema: s.Ref})
	}
	if s.Type != "" && !isType(s.Type, value) {
		r.problemf(p, "is %v, not of type %s", value, s.Type)
		return r
	}
	if s.Enum != nil && !slices.ContainsFunc(s.Enum, func(e any) bool { return reflect.DeepEqual(e, value) }) {
		lacked := slices.DeleteFunc(slices.Clone(v.values), func(o omission) bool { return o.value != value })
		if _, corrected := listed(lacked, p); !corrected {
			r.problemf(p, "is %v, not one of %v", value, s.Enum)
		}
	}
	if text, ok := value.(string); ok && !isFormat(s.Format, text) {
		r.problemf(p, "is %q, not a %s", text, s.Format)
	}
	if n, ok := value.(json.Number); ok && !s.inRange(n) {
		r.problemf(p, "is %v, out of the range the schema gives", n)
	}
	switch value := value.(type) {
	case []any:
		if s.MaxItems != nil && len(value) > *s.MaxItems {
			r.problemf(p, "has %d items, more than the schema's %d", len(value), *s.MaxItems)
		}
		if s.Items != nil {
			for i, e := range value {
				r.problems = append(r.problems, v.value(s.Items, e, p.item(i)).problems...)
			}
		}
	case map[string]any:
		r.merge(v.object(s, value, p))
	}
	for _, branch := range s.AllOf {
		r.merge(v.check(branch, value, p))
	}
	if len(s.AnyOf) > 0 {
		r.merge(v.branches(s.AnyOf, value, p, false))
	}
	if len(s.OneOf) > 0 {
		r.merge(v.branches(s.OneOf, value, p, true))
	}
	return r
}

// branches checks anyOf and oneOf. If none matches, the problems are the
// nearest one's.
func (v *Validator) branches(list []*node, value any, p place, one bool) result {
	var out, nearest result
	matches := 0
	for i, branch := range list {
		r := v.value(branch, value, p)
		if len(r.problems) == 0 {
			matches++
			out.merge(r)
		}
		if i == 0 || len(r.problems) < len(nearest.problems) {
			nearest = r
		}
	}
	switch {
	case matches == 0:
		return nearest
	case one && matches > 1:
		out.problemf(p, "matches %d alternatives of oneOf in %s", matches, p.schema)
	}
	return out
}

func (v *Validator) object(s *node, value map[string]any, p place) result {
	r := result{known: map[string]bool{}, open: s.Properties == nil && s.AllOf == nil && s.AnyOf == nil && s.OneOf == nil}
	for _, name := range slices.Sorted(maps.Keys(s.Properties)) {
		r.known[name] = true
		at := p.property(name)
		o, omitted := listed(v.omitted, at)
		member, ok := value[name]
		switch {
		case ok && omitted && !o.sometimes:
			r.problemf(at, "is in omitted.txt as left out, and is rendered")
		case !ok && !omitted && slices.Contains(s.Required, name):
			r.problemf(at, "is required and missing (%s): render it, or list it in omitted.txt with the reason", p.schema)
		case !ok && !omitted:
			r.problemf(at, "is in GitHub's schema and missing (%s): render it, or list it in omitted.txt with the reason", p.schema)
		}
		if ok {
			r.problems = append(r.problems, v.value(s.Properties[name], member, at).problems...)
		}
	}
	for _, name := range s.Required { // some require a field they don't describe
		if _, described := s.Properties[name]; described || s.Properties == nil {
			continue
		}
		r.known[name] = true
		if _, ok := value[name]; !ok {
			r.problemf(p.property(name), "is required and missing (%s): render it", p.schema)
		}
	}
	if extra := s.AdditionalProperties; extra != nil && string(extra) != "false" {
		r.open = true
		var schema node
		if string(extra) != "true" && json.Unmarshal(extra, &schema) == nil {
			for _, name := range slices.Sorted(maps.Keys(value)) {
				if !r.known[name] {
					r.problems = append(r.problems, v.value(&schema, value[name], p.property(name)).problems...)
				}
			}
		}
	}
	return r
}

// listed is the line of a list for a property.
func listed(list []omission, p place) (omission, bool) {
	at := "." + p.path
	for i := range list {
		o := &list[i]
		if !o.pattern && o.schema != p.schema {
			continue
		}
		member, inside := strings.CutPrefix(at, o.object)
		if o.path == p.path || o.ending != "" && strings.HasSuffix(at, o.ending) || o.object != "" && inside && !strings.Contains(member, ".") {
			// Last, as it costs the most and most lines are of another path.
			if ok, _ := path.Match(o.schema, p.schema); ok || !o.pattern {
				return *o, true
			}
		}
	}
	return omission{}, false
}

func (v *Validator) nullable(s *node) bool {
	allows := func(s *node) bool { return v.nullable(s) }
	switch {
	case s.Ref != "":
		return v.nullable(v.Schemas[s.Ref])
	case s.Nullable || slices.Contains(s.Enum, nil):
		return true
	case len(s.AnyOf) > 0 || len(s.OneOf) > 0:
		return slices.ContainsFunc(slices.Concat(s.AnyOf, s.OneOf), allows)
	case len(s.AllOf) > 0:
		return !slices.ContainsFunc(s.AllOf, func(s *node) bool { return !allows(s) })
	}
	return s.Type == ""
}

// inRange reports whether a number is within the schema's bounds, if it has any.
func (n *node) inRange(value json.Number) bool {
	f, err := value.Float64()
	return err == nil && (n.Minimum == nil || f >= *n.Minimum) && (n.Maximum == nil || f <= *n.Maximum)
}

func isType(want string, value any) bool {
	switch value := value.(type) {
	case string:
		return want == "string"
	case bool:
		return want == "boolean"
	case json.Number:
		_, err := strconv.ParseInt(value.String(), 10, 64)
		return want == "number" || want == "integer" && err == nil
	case []any:
		return want == "array"
	case map[string]any:
		return want == "object"
	}
	return false
}

// uriVariables are a URI template's.
var uriVariables = regexp.MustCompile(`\{[^{}]*\}`)

func isFormat(format, text string) bool {
	switch format {
	case "date-time":
		_, err := time.Parse(time.RFC3339, text)
		return err == nil
	case "uri-template":
		return isFormat("uri", uriVariables.ReplaceAllString(text, ""))
	case "uri":
		u, err := url.Parse(text)
		return err == nil && u.Scheme != "" && !strings.ContainsAny(text, "{} ")
	case "email":
		// GitHub's own address for a bot has brackets that RFC 5322 doesn't allow
		// there, as in 49699333+dependabot[bot]@users.noreply.github.com.
		_, err := mail.ParseAddress(strings.Replace(text, "[bot]@users.noreply.github.com", "@users.noreply.github.com", 1))
		return err == nil
	case "", "int64":
		return true
	}
	return false // one this doesn't check
}
