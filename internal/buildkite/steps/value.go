package steps

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strconv"
)

// kind is what a value is, whichever format it was written in.
type kind int

const (
	kindBad kind = iota // refused already: whoever reads it says nothing more
	kindNull
	kindBool
	kindInt
	kindFloat
	kindText
	kindList
	kindMap
)

// value is a node of a document, with aliases followed and merges done. An alias
// shares its target's, so a value is never changed once made.
type value struct {
	kind   kind
	text   string // of a scalar: `true`, `12`, or the text
	line   int
	items  []value
	fields []field
	size   int  // of YAML: the values in it, a long text counting for more, up to sizeCap
	anchor bool // it, or something written inside it, is a YAML anchor
}

// field is a key of a map, in the document's order.
type field struct {
	name  string
	line  int // 0 if it was merged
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

// json is the value as JSON, its keys in the document's order.
func (v value) json() json.RawMessage {
	var b bytes.Buffer
	v.writeJSON(&b)
	return b.Bytes()
}

func (v value) writeJSON(b *bytes.Buffer) {
	switch v.kind {
	case kindBool, kindInt, kindFloat:
		b.WriteString(v.text)
	case kindText:
		writeText(b, v.text)
	case kindList:
		b.WriteByte('[')
		for i, item := range v.items {
			if i > 0 {
				b.WriteByte(',')
			}
			item.writeJSON(b)
		}
		b.WriteByte(']')
	case kindMap:
		b.WriteByte('{')
		for i, f := range v.fields {
			if i > 0 {
				b.WriteByte(',')
			}
			writeText(b, f.name)
			b.WriteByte(':')
			f.value.writeJSON(b)
		}
		b.WriteByte('}')
	case kindNull, kindBad:
		b.WriteString("null")
	}
}

func writeText(b *bytes.Buffer, text string) {
	enc := json.NewEncoder(b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(text); err != nil {
		panic(err) // a string always encodes
	}
	b.Truncate(b.Len() - 1) // the encoder's newline
}

var (
	plainInt   = regexp.MustCompile(`^(0|-?[1-9][0-9]*)$`)
	plainFloat = regexp.MustCompile(`^-?(0|[1-9][0-9]*)\.[0-9]*[1-9]$`)
)

// number is the kind of a number whose text is the one way every reader writes it:
// 12 and 1.5, and not 1.10, 1.0, 1e3, 0755 or one too big to hold exactly.
func number(text string) (kind, bool) {
	switch {
	case plainInt.MatchString(text):
		_, err := strconv.ParseInt(text, 10, 64)
		return kindInt, err == nil
	case plainFloat.MatchString(text):
		f, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return kindBad, false
		}
		again, err := json.Marshal(f)
		return kindFloat, err == nil && string(again) == text
	default:
		return kindBad, false
	}
}
