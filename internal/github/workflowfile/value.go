package workflowfile

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Kind is what a value is.
type Kind string

// The kinds of a value.
const (
	KindNull   Kind = "null"
	KindBool   Kind = "bool"
	KindNumber Kind = "number"
	KindText   Kind = "text"
	KindList   Kind = "list"
	KindMap    Kind = "map"

	// kindBad was refused already: whoever reads it says nothing more.
	kindBad Kind = ""
)

// Value is something of the file whose shape is its author's: a value of a matrix, or
// what a called workflow is given. A text may be an expression, or have some in it.
type Value struct {
	Kind Kind
	// Text is a text as it is, `true` or `false`, or a number as GitHub writes it: in
	// decimal, so 1.10 is 1.1.
	Text   string  `json:",omitempty"`
	Items  []Value `json:",omitempty"`
	Fields []Field `json:",omitempty"`
}

// Field is a key of a map with its value, in the file's order.
type Field struct {
	Name  string
	Value Value
}

// value is a node of the file, with its aliases followed. An alias shares its target's,
// so a value is never changed once made.
type value struct {
	kind   Kind
	text   string // as Value.Text
	raw    string // of a plain scalar: as it is written
	line   int
	items  []value
	fields []field
	size   int // the values in it, a long text counting for more, up to sizeCap
}

type field struct {
	name  string
	line  int
	value value
}

func (v value) get(name string) (value, bool) {
	for _, f := range v.fields {
		if f.name == name {
			return f.value, true
		}
	}
	return value{}, false
}

// export is the value as whoever reads the workflow gets it.
func (v value) export() Value {
	out := Value{Kind: v.kind, Text: v.text}
	for _, item := range v.items {
		out.Items = append(out.Items, item.export())
	}
	for _, f := range v.fields {
		out.Fields = append(out.Fields, Field{Name: f.name, Value: f.value.export()})
	}
	return out
}

// The numbers of YAML 1.2's core schema (https://yaml.org/spec/1.2.2/#103-core-schema).
var (
	decimal = regexp.MustCompile(`^[-+]?(\.[0-9]+|[0-9]+(\.[0-9]*)?)([eE][-+]?[0-9]+)?$`)
	octal   = regexp.MustCompile(`^0o[0-7]+$`)
	hex     = regexp.MustCompile(`^0x[0-9a-fA-F]+$`)
	special = regexp.MustCompile(`^([-+]?\.(inf|Inf|INF)|\.(nan|NaN|NAN))$`)
)

// yes is the text of a true.
const yes = "true"

// plain is what a scalar with neither quotes nor a tag is, by YAML 1.2's core schema: so
// `on` and `yes` are texts, 010 is 10 and 22:22 is no number. known is false for a number
// that GitHub's way of writing isn't known of: one that isn't a number, or so long that
// it has an exponent or loses digits.
func plain(raw string) (v value, known bool) {
	v = value{kind: KindText, text: raw, raw: raw}
	switch raw {
	case "", "~", "null", "Null", "NULL":
		return value{kind: KindNull, raw: raw}, true
	case yes, "True", "TRUE", "false", "False", "FALSE":
		v.kind, v.text = KindBool, strings.ToLower(raw)
		return v, true
	}
	var number float64
	var err error
	switch {
	case octal.MatchString(raw), hex.MatchString(raw):
		var n int64
		n, err = strconv.ParseInt(raw, 0, 64)
		number = float64(n)
	case decimal.MatchString(raw):
		number, err = strconv.ParseFloat(raw, 64)
	case special.MatchString(raw):
		return v, false
	default:
		return v, true
	}
	v.kind, v.text = KindNumber, strconv.FormatFloat(number, 'f', -1, 64)
	size := math.Abs(number)
	return v, err == nil && size < 1e15 && (size >= 1e-4 || number == 0 && !math.Signbit(number))
}
