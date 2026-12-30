package workflowplan

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
)

// Value is what an expression is about: null, true or false, a number, a text, a list or
// a map. The zero Value is one the twin doesn't know: what depends on it is refused by
// name, and it is never read as null or as an empty text.
type Value struct { //nolint:recvcheck // only reading a kept one changes it
	kind   workflowfile.Kind // empty for the zero Value, kindLater for one with a later
	number float64
	text   string
	truth  bool
	list   *list
	object *object
	later  *later
}

// kindLater is of a value that isn't known now.
const kindLater workflowfile.Kind = "later"

// later is why a value isn't known.
type later struct {
	why []Refusal
	// fails says that working it out may fail, so that it can't be left out where only
	// its outcome doesn't matter.
	fails bool
}

type list struct {
	items []Value
	// filtered is of what an object filter gave: a property of it is its items'.
	filtered bool
	open     bool // something in it isn't known
}

type object struct {
	fields []Field
	places map[string]int // by folded name
	rest   *Value         // what a property that isn't there is, if not null
	open   bool
}

// Field is a property of a map.
type Field struct {
	Name  string
	Value Value
}

// Null is null, which a property that isn't there is too.
func Null() Value { return Value{kind: workflowfile.KindNull} }

// Bool is true or false.
func Bool(b bool) Value { return Value{kind: workflowfile.KindBool, truth: b} }

// Number is a number.
func Number(n float64) Value {
	if n == 0 {
		n = 0 // not -0
	}
	return Value{kind: workflowfile.KindNumber, number: n}
}

// Text is a text.
func Text(s string) Value { return Value{kind: workflowfile.KindText, text: s} }

// List is a list.
func List(items ...Value) Value {
	l := &list{items: items, open: slices.ContainsFunc(items, Value.open)}
	return Value{kind: workflowfile.KindList, list: l}
}

// Map is a map, whole: a property that it hasn't got is null, as GitHub has it. Names are
// told apart without their case, and of two that are the same the first holds.
func Map(fields ...Field) Value {
	o := &object{places: make(map[string]int, len(fields))}
	for _, f := range fields {
		if _, taken := o.places[fold(f.Name)]; taken {
			continue
		}
		o.places[fold(f.Name)] = len(o.fields)
		o.fields = append(o.fields, f)
		o.open = o.open || f.Value.open()
	}
	return Value{kind: workflowfile.KindMap, object: o}
}

// Part is a map that may have more properties than those given: any other isn't known.
func Part(fields ...Field) Value { return partOf(Value{}, fields) }

// MapOr is a map, whole, whose property that isn't there is other and not null: `vars`,
// where "the return value of a context referencing the variable will be an empty string".
func MapOr(other Value, fields ...Field) Value {
	v := Map(fields...)
	v.object.rest, v.object.open = &other, v.object.open || other.open()
	return v
}

// partOf is a map whose other properties are rest.
func partOf(rest Value, fields []Field) Value {
	v := Map(fields...)
	v.object.rest, v.object.open = &rest, true
	return v
}

// open says that something in the value isn't known.
func (v Value) open() bool {
	switch v.kind { //nolint:exhaustive // the rest are known
	case "", kindLater:
		return true
	case workflowfile.KindList:
		return v.list.open
	case workflowfile.KindMap:
		return v.object.open
	}
	return false
}

// known says that the value itself is known, though something in it may not be.
func (v Value) known() bool { return v.kind != "" && v.kind != kindLater }

func (v Value) compound() bool {
	return v.kind == workflowfile.KindList || v.kind == workflowfile.KindMap
}

// property is a map's by its name, without its case.
func (o *object) property(name string) (Value, bool) {
	i, ok := o.places[fold(name)]
	if !ok {
		return Value{}, false
	}
	return o.fields[i].Value, true
}

// fold is a text without its case.
func fold(s string) string { return strings.ToUpper(s) }

// truthy is whether a known value counts as true: all but false, 0, null and an empty text
// do.
func (v Value) truthy() bool {
	switch v.kind {
	case workflowfile.KindBool:
		return v.truth
	case workflowfile.KindNumber:
		return v.number != 0
	case workflowfile.KindText:
		return v.text != ""
	case workflowfile.KindList, workflowfile.KindMap:
		return true
	case workflowfile.KindNull:
	}
	return false
}

// cast is a value as a text. A list and a map have none.
func (v Value) cast() (string, bool) {
	switch v.kind {
	case workflowfile.KindNull:
		return "", true
	case workflowfile.KindBool:
		return strconv.FormatBool(v.truth), true
	case workflowfile.KindNumber:
		return numberText(v.number), true
	case workflowfile.KindText:
		return v.text, true
	case workflowfile.KindList, workflowfile.KindMap:
	}
	return "", false
}

// numberText is a number as GitHub writes it: "Decimal format, exponential for large
// numbers". That it has 15 digits, that a large number has more than those, and how the
// exponent is written are .NET's G15 (believed, A42).
func numberText(n float64) string {
	const digits = 15
	mantissa, exponent, _ := strings.Cut(strconv.FormatFloat(n, 'e', digits-1, 64), "e")
	power, err := strconv.Atoi(exponent)
	if err != nil {
		return mantissa
	}
	if power > -5 && power < digits {
		return trimZeros(strconv.FormatFloat(n, 'f', digits-1-power, 64))
	}
	sign := "+"
	if power < 0 {
		sign, power = "-", -power
	}
	exponent = strconv.Itoa(power)
	if len(exponent) == 1 {
		exponent = "0" + exponent
	}
	return trimZeros(mantissa) + "E" + sign + exponent
}

func trimZeros(s string) string {
	if !strings.Contains(s, ".") {
		return s
	}
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}

// asNumber is a value as a number, for a comparison of two kinds. It is NaN for a text that
// isn't "any legal JSON number format", for a list and for a map.
func (v Value) asNumber() float64 {
	switch v.kind {
	case workflowfile.KindNull:
		return 0
	case workflowfile.KindBool:
		if v.truth {
			return 1
		}
		return 0
	case workflowfile.KindNumber:
		return v.number
	case workflowfile.KindText:
		if v.text == "" {
			return 0
		}
		if c := v.text[0]; c != '-' && (c < '0' || c > '9') || !json.Valid([]byte(v.text)) {
			return math.NaN()
		}
		n, err := strconv.ParseFloat(v.text, 64)
		if err != nil {
			return math.NaN()
		}
		return n
	case workflowfile.KindList, workflowfile.KindMap:
	}
	return math.NaN()
}

// equal is GitHub's loose comparison of two known values.
func equal(a, b Value) bool {
	if a.kind != b.kind {
		return a.asNumber() == b.asNumber()
	}
	switch a.kind {
	case workflowfile.KindNull:
		return true
	case workflowfile.KindBool:
		return a.truth == b.truth
	case workflowfile.KindNumber:
		return a.number == b.number
	case workflowfile.KindText:
		return fold(a.text) == fold(b.text)
	case workflowfile.KindList: // "only considered equal when they are the same instance"
		return a.list == b.list
	case workflowfile.KindMap:
		return a.object == b.object
	}
	return false
}

// same is whether two values of a matrix are the very same, in all they have.
func same(a, b Value) bool {
	if a.kind != b.kind {
		return false
	}
	switch a.kind {
	case workflowfile.KindText:
		return a.text == b.text
	case workflowfile.KindList:
		return slices.EqualFunc(a.list.items, b.list.items, same)
	case workflowfile.KindMap:
		return len(a.object.fields) == len(b.object.fields) && !slices.ContainsFunc(a.object.fields, func(f Field) bool {
			other, ok := b.object.property(f.Name)
			return !ok || !same(f.Value, other)
		})
	case workflowfile.KindNull, workflowfile.KindBool, workflowfile.KindNumber:
	}
	return equal(a, b)
}

// size is about how much there is of a value, for the cost of using it.
func (v Value) size() int {
	n := 1 + len(v.text)
	if v.list != nil {
		for _, item := range v.list.items {
			n += item.size()
		}
	}
	if v.object != nil {
		for _, f := range v.object.fields {
			n += len(f.Name) + f.Value.size()
		}
	}
	return n
}

// maxDepth is how deep an expression, or a JSON text, may nest: the twin's own number.
const maxDepth = 50

// FromJSON is what a JSON text says; ok is false for one that isn't JSON, that nests deeper
// than 50, or that has a number too big or two names in one map that differ only in case.
func FromJSON(text string) (Value, bool) {
	if !json.Valid([]byte(text)) {
		return Value{}, false
	}
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	v, ok := decode(dec, maxDepth)
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Value{}, false
	}
	return v, ok
}

func decode(dec *json.Decoder, depth int) (Value, bool) {
	token, err := dec.Token()
	if err != nil || depth < 0 {
		return Value{}, false
	}
	switch t := token.(type) {
	case nil:
		return Null(), true
	case bool:
		return Bool(t), true
	case string:
		return Text(t), true
	case json.Number:
		n, err := strconv.ParseFloat(t.String(), 64)
		return Number(n), err == nil
	case json.Delim:
		if t == '[' {
			return decodeList(dec, depth)
		}
		return decodeMap(dec, depth)
	}
	return Value{}, false
}

func decodeList(dec *json.Decoder, depth int) (Value, bool) {
	var items []Value
	for dec.More() {
		item, ok := decode(dec, depth-1)
		if !ok {
			return Value{}, false
		}
		items = append(items, item)
	}
	_, err := dec.Token()
	return List(items...), err == nil
}

func decodeMap(dec *json.Decoder, depth int) (Value, bool) {
	var fields []Field
	for dec.More() {
		key, ok := decode(dec, 0)
		if !ok {
			return Value{}, false
		}
		v, ok := decode(dec, depth-1)
		if !ok {
			return Value{}, false
		}
		fields = append(fields, Field{Name: key.text, Value: v})
	}
	_, err := dec.Token()
	out := Map(fields...)
	return out, err == nil && len(out.object.fields) == len(fields)
}

// writeJSON writes a value that is known whole. Pretty is as toJSON has it, two spaces for
// each level (believed), with numbers as GitHub writes them; else it is one line, with
// numbers whole.
func (v Value) writeJSON(b *strings.Builder, pretty bool, indent string) {
	inner := indent
	if pretty {
		inner += "  "
	}
	each := func(brackets string, n int, item func(i int)) {
		b.WriteByte(brackets[0])
		for i := range n {
			if i > 0 {
				b.WriteByte(',')
			}
			if pretty {
				b.WriteString("\n" + inner)
			}
			item(i)
		}
		if pretty && n > 0 {
			b.WriteString("\n" + indent)
		}
		b.WriteByte(brackets[1])
	}
	switch v.kind {
	case workflowfile.KindNull:
		b.WriteString("null")
	case workflowfile.KindBool:
		b.WriteString(strconv.FormatBool(v.truth))
	case workflowfile.KindNumber:
		if pretty {
			b.WriteString(numberText(v.number))
		} else {
			b.WriteString(strconv.FormatFloat(v.number, 'g', -1, 64))
		}
	case workflowfile.KindText:
		b.WriteString(jsonText(v.text))
	case workflowfile.KindList:
		each("[]", len(v.list.items), func(i int) { v.list.items[i].writeJSON(b, pretty, inner) })
	case workflowfile.KindMap:
		each("{}", len(v.object.fields), func(i int) {
			b.WriteString(jsonText(v.object.fields[i].Name) + ":")
			if pretty {
				b.WriteByte(' ')
			}
			v.object.fields[i].Value.writeJSON(b, pretty, inner)
		})
	}
}

func jsonText(s string) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		return `""` // a text always encodes
	}
	return strings.TrimSuffix(b.String(), "\n")
}
