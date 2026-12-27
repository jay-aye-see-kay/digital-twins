package workflowplan

import (
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
)

// A value told to somebody outside, such as the runner that a job is handed to
// (docs/actions.md#handing-a-job-to-a-runner): what is known of it as JSON, and where the
// rest would be, so that what isn't known is never read as null.

// AnyOther is the last part of a place that stands for every property of a map that isn't
// told.
const AnyOther = "*"

// Told is what is known of a value, as JSON, and the places in it of what isn't: each a
// JSON pointer (RFC 6901) from the value, "" for all of it, and one that ends in /* for
// every property of a map that the JSON doesn't have. A property that isn't known is left
// out of the JSON, and an item that isn't is null there.
func (v Value) Told() (text string, unknown []string) {
	var b strings.Builder
	v.tell(&b, "", &unknown)
	return b.String(), unknown
}

func pointer(at, part string) string {
	return at + "/" + strings.NewReplacer("~", "~0", "/", "~1").Replace(part)
}

func (v Value) tell(b *strings.Builder, at string, unknown *[]string) {
	switch v.kind {
	case "", kindLater:
		*unknown = append(*unknown, at)
		b.WriteString(nameNull)
	case workflowfile.KindList:
		b.WriteByte('[')
		for i, item := range v.list.items {
			if i > 0 {
				b.WriteByte(',')
			}
			item.tell(b, pointer(at, strconv.Itoa(i)), unknown)
		}
		b.WriteByte(']')
	case workflowfile.KindMap:
		b.WriteByte('{')
		first := true
		for _, f := range v.object.fields {
			if !f.Value.known() {
				*unknown = append(*unknown, pointer(at, f.Name))
				continue
			}
			if !first {
				b.WriteByte(',')
			}
			first = false
			b.WriteString(jsonText(f.Name) + ":")
			f.Value.tell(b, pointer(at, f.Name), unknown)
		}
		if v.object.rest != nil && !v.object.rest.known() {
			*unknown = append(*unknown, pointer(at, AnyOther))
		}
		b.WriteByte('}')
	case workflowfile.KindNull, workflowfile.KindBool, workflowfile.KindNumber, workflowfile.KindText:
		v.writeJSON(b, false, "")
	}
}

// Retold is the value that Told told; ok is false for a text that FromJSON refuses.
func Retold(text string, unknown []string) (Value, bool) {
	v, ok := FromJSON(text)
	if !ok {
		return Value{}, false
	}
	return v.without("", unknown), true
}

func (v Value) without(at string, unknown []string) Value {
	if slices.Contains(unknown, at) {
		return Value{}
	}
	switch v.kind { //nolint:exhaustive // the rest have nothing in them
	case workflowfile.KindList:
		items := make([]Value, len(v.list.items))
		for i, item := range v.list.items {
			items[i] = item.without(pointer(at, strconv.Itoa(i)), unknown)
		}
		return List(items...)
	case workflowfile.KindMap:
		fields := make([]Field, 0, len(v.object.fields))
		for _, f := range v.object.fields {
			fields = append(fields, Field{f.Name, f.Value.without(pointer(at, f.Name), unknown)})
		}
		prefix, rest := at+"/", false
		for _, u := range unknown {
			name, inside := strings.CutPrefix(u, prefix)
			if !inside || strings.Contains(name, "/") {
				continue
			}
			if name == AnyOther {
				rest = true
				continue
			}
			name = strings.NewReplacer("~1", "/", "~0", "~").Replace(name)
			if _, there := v.object.property(name); !there {
				fields = append(fields, Field{Name: name})
			}
		}
		if rest {
			return Part(fields...)
		}
		return Map(fields...)
	}
	return v
}

// Scope is what a runner works a step's expressions out with: the contexts by their names,
// and what the status functions give there (success, failure, cancelled; always is true).
// A context that it doesn't have isn't known.
type Scope struct {
	Contexts map[string]Value
	Status   map[string]bool
}

func (s Scope) evaluator() *evaluator {
	contexts := make(map[string]Value, len(contextNames()))
	for _, name := range contextNames() {
		contexts[name] = s.Contexts[name]
	}
	status := map[string]Value{fnAlways: Bool(true)}
	for name, is := range s.Status {
		status[name] = Bool(is)
	}
	return &evaluator{contexts: contexts, status: status, spent: new(int)}
}

func settled(v Value) (Value, []Refusal) {
	switch {
	case v.kind == kindLater && len(v.later.why) > 0:
		return Value{}, slices.Clone(v.later.why)
	case v.kind == kindLater:
		return Value{}, []Refusal{{Reason: ValueUnusable, Detail: "it calls a function that isn't worked out here, such as hashFiles"}}
	case v.open():
		l := &later{}
		l.add(v)
		return Value{}, l.why
	}
	return v, nil
}

// Value is what a text with expressions comes to: the value of a single expression, else
// a text. The refusals say what it reads that isn't known, or what fails.
func (s Scope) Value(text string) (Value, []Refusal) {
	return settled(s.evaluator().text(text))
}

// Text is that as a text, as an environment variable or a script has it.
func (s Scope) Text(text string) (string, []Refusal) {
	v, why := s.Value(text)
	if why != nil {
		return "", why
	}
	out, ok := v.cast()
	if !ok {
		return "", []Refusal{{Reason: CastUnclear, Detail: "a list or a map in a text, to which they aren't converted"}}
	}
	return out, nil
}

// If is whether a step's `if` holds: an expression with or without its ${{ }}, asked only
// if success() holds too unless it has a status function ("A default status check of
// success() is applied unless you include one of these functions").
func (s Scope) If(text string) (bool, []Refusal) {
	n, why := condition(text)
	if why != nil {
		return false, []Refusal{*why}
	}
	v, refused := settled(s.evaluator().eval(withStatus(n), true).Value)
	if refused != nil {
		return false, refused
	}
	return v.truthy(), nil
}

// String is a value as a text, as GitHub converts one; ok is false for a list or a map.
func (v Value) String() (text string, ok bool) { return v.cast() }

// JSON is a value that is known whole, as toJSON writes it.
func (v Value) JSON() string {
	var b strings.Builder
	v.writeJSON(&b, true, "")
	return b.String()
}

// Property is a map's property by its name, as an expression reads it: null for one that a
// whole map hasn't got, and not known for one that isn't known, or of what is no map.
func (v Value) Property(name string) Value {
	if v.kind != workflowfile.KindMap {
		return Value{}
	}
	if p, ok := v.object.property(name); ok {
		return p
	}
	if v.object.rest != nil {
		return *v.object.rest
	}
	return Null()
}
