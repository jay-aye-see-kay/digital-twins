package rest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ErrBody means the twin's own code can't take a body that fits the description: a
// field it neither reads nor says it doesn't model. It is a bug in the twin.
var ErrBody = errors.New("a described body doesn't fit the twin's own type")

// Buildkite's words for a body. The 400's are what three pages say of the case, and
// the headings of a 422 are quoted; the reasons are Rails' own, which the quoted
// ones are written like (believed; docs/buildkite.md, "A request's body").
const (
	msgNotAnObject    = "The request body isn't a valid JSON object"
	msgInvalid        = "Validation Failed"   // with a list of errors
	msgInvalidPrefix  = "Validation failed: " // with the reasons after it
	wordsBlank        = "can't be blank"
	wordsTaken        = "has already been taken"
	wordsNotInTheList = "is not included in the list"
	wordsUnknown      = "is unknown" // the twin's
)

// Why the twin refuses what no page speaks of.
const (
	wordsNull    = "no page says what null does"
	wordsNoField = "no page has this field"
)

// requestBody is what an operation takes.
type requestBody struct {
	// listed is whether its page's 422 lists the errors by field, or has them in the
	// message.
	listed bool
	shape  shape
}

// The types of JSON Schema, as the table has them.
const (
	kindObject  = "object"
	kindArray   = "array"
	kindString  = "string"
	kindBoolean = "boolean"
	kindInteger = "integer"
	kindNumber  = "number"
)

// shape is a schema of the description, as a request is held against it.
type shape struct {
	kind     string // JSON Schema's type; empty takes anything
	null     bool
	enum     []string
	required []string
	fields   map[string]shape
	values   *shape // of the keys that aren't among fields, where any may be
	items    *shape
}

// fault is one thing wrong with a body. A domain has the like (pipedomain.Refusal),
// which converts to it.
type fault struct {
	Field string // such as provider_settings.trigger_mode
	Words string
	// Twin says that the refusal is the twin's own: no page says what Buildkite does.
	Twin bool
}

// reading says what an operation does with fields that it doesn't hand on.
type reading struct {
	// ignored are those a page says the operation ignores, whatever is in them. One
	// within another is named as a fault is: provider_settings.commit_status_paused.
	ignored []string
	// replaced are those that another takes the place of.
	replaced []replacement
	// unmodelled are those that Buildkite acts on and the twin refuses.
	unmodelled []string
	// closed is that the operation's page says that it refuses a field it doesn't know,
	// so that such a refusal is Buildkite's.
	closed bool
}

// replacement is a field that is ignored if another is sent with it, and otherwise
// refused in words. What is in it is looked at in neither case.
type replacement struct{ field, by, words string }

// body reads the request's body into v, a pointer to a struct with the fields the
// operation models. It is the one place that decides what a bad body is answered
// with, for every operation:
//
//   - what isn't a JSON object is a 400. An empty body is an empty object;
//   - a field of another type, a value outside a list, and a required field that
//     isn't there are a 422, in the shape of the operation's page;
//   - a field that no page has, unless the operation's says that it refuses one, one that the twin doesn't model, and a
//     null that no page allows are the twin's 501, by name.
//
// Every fault of one kind is told at once, Buildkite's before the twin's own: a body
// that Buildkite would refuse is refused as it does. Whatever type a request says its
// body has, it is read as JSON: "the data encoding is assumed to be application/json".
func (x *exchange) body(v any, fields reading) error {
	object, ok := jsonObject(x.sent)
	if !ok {
		return x.fail(http.StatusBadRequest, msgNotAnObject)
	}
	for _, name := range fields.ignored {
		remove(object, name)
	}
	var faults []fault
	for _, r := range fields.replaced {
		_, sent := object[r.field]
		if _, instead := object[r.by]; sent && !instead {
			faults = append(faults, fault{Field: r.field, Words: r.words})
		}
		delete(object, r.field)
	}
	for _, name := range fields.unmodelled {
		if value, sent := object[name]; sent {
			delete(object, name)
			if value != nil || !bodies[x.op.id].shape.fields[name].null {
				faults = append(faults, fault{name, "the twin doesn't model it", true})
			}
		}
	}
	takes := bodies[x.op.id].shape
	if takes.kind == "" { // no page has a body for it, so there is no field it could have
		takes.kind = kindObject
	}
	faults = append(faults, takes.check("", object)...)
	for i := range faults {
		if fields.closed && faults[i].Words == wordsNoField {
			faults[i] = fault{Field: faults[i].Field, Words: wordsUnknown}
		}
	}
	if len(faults) > 0 {
		return x.refuse(faults)
	}
	data, err := json.Marshal(object)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrBody, err)
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return fmt.Errorf("%w: %s: %w", ErrBody, x.op.id, err)
	}
	return nil
}

// noBody refuses what is in the body of an operation whose page has none, but for a DELETE's,
// in which HTTP itself sees no meaning.
func (x *exchange) noBody() error {
	if _, takes := bodies[x.op.id]; takes || x.op.method == http.MethodDelete {
		return nil
	}
	return x.body(&struct{}{}, reading{})
}

// remove takes a field out of a body, if it is there: a.b is b in the object a.
func remove(object map[string]any, name string) {
	outer, inner, nested := strings.Cut(name, ".")
	if !nested {
		delete(object, name)
		return
	}
	if within, ok := object[outer].(map[string]any); ok {
		remove(within, inner)
	}
}

// refuse answers faults, of which there is at least one: with Buildkite's if it has
// any, and otherwise with a 501 that names each of the twin's.
func (x *exchange) refuse(faults []fault) error {
	var theirs []fault
	var ours []string
	for _, f := range faults {
		if f.Twin {
			ours = append(ours, "`"+f.Field+"`: "+f.Words)
		} else {
			theirs = append(theirs, f)
		}
	}
	if len(theirs) == 0 {
		return x.notImplemented(strings.Join(ours, "; "))
	}
	if bodies[x.op.id].listed {
		body := problemBody{Message: msgInvalid}
		for _, f := range theirs {
			body.Errors = append(body.Errors, fieldError{f.Field, f.Words})
		}
		x.problem = problem{http.StatusUnprocessableEntity, body}
		return ErrProblem
	}
	words := make([]string, len(theirs))
	for i, f := range theirs {
		words[i] = human(f.Field) + " " + f.Words
	}
	return x.fail(http.StatusUnprocessableEntity, msgInvalidPrefix+strings.Join(words, ", "))
}

// human is a field's name as the pages' messages have it: "Agent image ref".
func human(field string) string {
	s := strings.NewReplacer("_", " ", ".", " ").Replace(field)
	return strings.ToUpper(s[:1]) + s[1:]
}

// jsonObject reads a body. Numbers stay as they are written, and of a key that is
// there twice the last is taken (believed).
func jsonObject(sent io.Reader) (map[string]any, bool) {
	if sent == nil {
		return map[string]any{}, true
	}
	data, err := io.ReadAll(sent) // held in memory already: control.ReadBody
	if err != nil || !utf8.Valid(data) {
		return nil, false
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return map[string]any{}, true
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, false
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return nil, false
	}
	object, ok := v.(map[string]any)
	return object, ok
}

// check says what is wrong with a value, in the order of the fields' names.
func (s shape) check(at string, v any) []fault {
	if s.kind == "" {
		return nil
	}
	if v == nil {
		if s.null {
			return nil
		}
		return []fault{{at, wordsNull, true}}
	}
	switch v := v.(type) {
	case map[string]any:
		if s.kind == kindObject {
			return s.checkObject(at, v)
		}
	case []any:
		if s.kind == kindArray {
			var faults []fault
			for i, item := range v {
				faults = append(faults, s.items.check(at+"["+strconv.Itoa(i)+"]", item)...)
			}
			return faults
		}
	case string:
		if s.kind == kindString {
			if len(s.enum) > 0 && !slices.Contains(s.enum, v) {
				return []fault{{Field: at, Words: wordsNotInTheList}}
			}
			return nil
		}
	case bool:
		if s.kind == kindBoolean {
			return nil
		}
	case json.Number:
		if _, err := strconv.ParseInt(v.String(), 10, 64); s.kind == kindNumber || s.kind == kindInteger && err == nil {
			return nil
		}
	}
	return []fault{{Field: at, Words: wordsForKind(s.kind)}}
}

func (s shape) checkObject(at string, v map[string]any) []fault {
	var faults []fault
	for _, name := range s.required {
		if value, ok := v[name]; !ok || value == nil && !s.fields[name].null {
			faults = append(faults, fault{Field: within(at, name), Words: wordsBlank})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(v)) {
		switch field, ok := s.fields[name]; {
		case ok && v[name] == nil && slices.Contains(s.required, name) && !field.null:
			// said above
		case ok:
			faults = append(faults, field.check(within(at, name), v[name])...)
		case s.values != nil:
			faults = append(faults, s.values.check(within(at, name), v[name])...)
		default:
			faults = append(faults, fault{within(at, name), wordsNoField, true})
		}
	}
	return faults
}

func within(at, name string) string {
	if at == "" {
		return name
	}
	return at + "." + name
}

func wordsForKind(kind string) string {
	switch kind {
	case kindBoolean:
		return "must be true or false"
	case kindInteger:
		return "must be an integer"
	case kindArray, kindObject:
		return "must be an " + kind
	default:
		return "must be a " + kind
	}
}
