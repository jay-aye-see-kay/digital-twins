package steps

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/go-faster/yaml"
)

const (
	// maxAliased is how much a document's aliases may add to it, by value.size.
	// Buildkite has such a limit and gives no number (docs/buildkite.md#reading-steps).
	maxAliased = 100_000
	// sizeCap keeps the count of a document made to explode from overflowing.
	sizeCap = 1 << 40
)

// parse gives the document as one value, whichever format it is in. JSON goes by its
// own parser, not as the YAML it nearly is: YAML reads a pair of \u escapes as two
// broken characters.
func (r *reader) parse(text []byte) (value, bool) {
	var root value
	switch {
	case len(bytes.TrimSpace(text)) == 0:
		root.kind = kindNull
	case json.Valid(text):
		dec := json.NewDecoder(bytes.NewReader(text))
		dec.UseNumber()
		root = r.fromJSON(dec, "")
	default:
		var ok bool
		if root, ok = r.parseYAML(text); !ok {
			return value{}, false
		}
	}
	if root.kind == kindNull {
		r.refuse(Blank, "", 0, "there is nothing in it")
		return value{}, false
	}
	return root, true
}

func (r *reader) fromJSON(dec *json.Decoder, at string) value {
	switch token := jsonToken(dec).(type) {
	case nil:
		return value{kind: kindNull}
	case bool:
		return boolean(token)
	case string:
		return value{kind: kindText, text: token}
	case json.Number:
		kind, ok := number(token.String())
		if !ok {
			r.refuse(ValueAmbiguous, at, 0, fmt.Sprintf("%s isn't how JSON writes that number, and its text may be lost: write it as a text", token))
			return value{}
		}
		return value{kind: kind, text: token.String()}
	case json.Delim:
		if token == '[' {
			list := value{kind: kindList}
			for dec.More() {
				list.items = append(list.items, r.fromJSON(dec, index(at, len(list.items))))
			}
			jsonToken(dec)
			return list
		}
		m := value{kind: kindMap}
		seen := map[string]bool{}
		for dec.More() {
			name, _ := jsonToken(dec).(string)
			v := r.fromJSON(dec, member(at, name))
			if seen[name] {
				r.keyTwice(at, name, 0)
				continue
			}
			seen[name] = true
			m.fields = append(m.fields, field{name: name, value: v})
		}
		jsonToken(dec)
		return m
	}
	return value{}
}

func jsonToken(dec *json.Decoder) json.Token {
	token, err := dec.Token()
	if err != nil {
		panic(err) // the text was valid
	}
	return token
}

// A true and a false, as the text of a value.
const (
	yes = "true"
	no  = "false"
)

func boolean(b bool) value {
	if b {
		return value{kind: kindBool, text: yes}
	}
	return value{kind: kindBool, text: no}
}

func (r *reader) keyTwice(at, name string, line int) {
	r.refuse(KeyTwice, member(at, name), line, fmt.Sprintf("%q is there twice in one map, and readers differ on which counts", name))
}

// yamlDoc turns the library's nodes into values.
type yamlDoc struct {
	*reader

	done map[*yaml.Node]value // what an alias shares
	size int                  // of what is written in the document
}

func (r *reader) parseYAML(text []byte) (value, bool) {
	dec := yaml.NewDecoder(bytes.NewReader(text))
	var root, next yaml.Node
	switch err := dec.Decode(&root); {
	case errors.Is(err, io.EOF):
		return value{kind: kindNull}, true
	case err != nil:
		r.refuse(Malformed, "", 0, "it isn't YAML: "+strings.TrimPrefix(err.Error(), "yaml: "))
		return value{}, false
	}
	switch err := dec.Decode(&next); {
	case err == nil:
		r.refuse(SeveralDocuments, "", next.Line, "it has more than one YAML document. An agent splits them and uploads each")
		return value{}, false
	case !errors.Is(err, io.EOF):
		r.refuse(Malformed, "", 0, "it isn't YAML: "+strings.TrimPrefix(err.Error(), "yaml: "))
		return value{}, false
	}
	doc := yamlDoc{reader: r, done: map[*yaml.Node]value{}}
	v := doc.value(&root, "")
	if v.size-doc.size > maxAliased {
		r.refusals = append(r.refusals, Refusal{Reason: ExcessiveAliasing, Detail: "document contains excessive aliasing", Quoted: true})
		return value{}, false
	}
	return v, true
}

func (d *yamlDoc) value(n *yaml.Node, at string) value {
	if n.Kind == yaml.AliasNode {
		return d.alias(n, at)
	}
	v := d.written(n, at)
	v.line = n.Line
	v.anchor = v.anchor || n.Anchor != ""
	v.size = 1 + len(v.text)/100
	d.size += v.size
	for _, item := range v.items {
		v.size = min(v.size+item.size, sizeCap)
	}
	for _, f := range v.fields {
		v.size = min(v.size+f.value.size, sizeCap)
	}
	d.done[n] = v
	return v
}

// alias is what it stands for, which the library makes sure doesn't have it inside.
func (d *yamlDoc) alias(n *yaml.Node, at string) value {
	v, ok := d.done[n.Alias]
	if !ok {
		v = d.value(n.Alias, at) // a key, which isn't read as a value
	}
	v.line = n.Line
	v.anchor = false
	return v
}

func (d *yamlDoc) written(n *yaml.Node, at string) value {
	switch n.Kind {
	case yaml.DocumentNode:
		return d.value(n.Content[0], at)
	case yaml.SequenceNode:
		if !d.tagless(n, at) {
			return value{}
		}
		list := value{kind: kindList}
		for i, item := range n.Content {
			v := d.value(item, index(at, i))
			list.anchor = list.anchor || v.anchor
			list.items = append(list.items, v)
		}
		return list
	case yaml.MappingNode:
		if !d.tagless(n, at) {
			return value{}
		}
		return d.mapping(n, at)
	case yaml.ScalarNode:
		return d.scalar(n, at)
	case yaml.AliasNode:
	}
	return value{}
}

// tagless refuses a tag such as !!set or !mine, which changes what a value is.
func (d *yamlDoc) tagless(n *yaml.Node, at string) bool {
	if n.Style&yaml.TaggedStyle == 0 {
		return true
	}
	d.refuse(Tagged, at, n.Line, n.Tag+" is a YAML tag. If the text begins with an exclamation mark, quote it")
	return false
}

// mapping reads a map's own keys, then puts in those it merges where `<<` stands:
// its own win, and of several merged maps the first.
func (d *yamlDoc) mapping(n *yaml.Node, at string) value {
	own := map[string]bool{}
	merges := 0
	m := value{kind: kindMap}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, node := n.Content[i], n.Content[i+1]
		if k.Kind == yaml.ScalarNode && k.ShortTag() == "!!merge" {
			merges++
			if merges > 1 {
				d.keyTwice(at, k.Value, k.Line)
				continue
			}
			from := d.value(node, member(at, "<<"))
			m.anchor = m.anchor || from.anchor
			for _, f := range d.merge(from, member(at, "<<")) {
				m.fields = append(m.fields, field{name: f.name, value: f.value})
			}
			continue
		}
		name, ok := d.key(k, at)
		v := d.value(node, member(at, name))
		m.anchor = m.anchor || v.anchor || k.Anchor != ""
		if !ok {
			continue
		}
		if own[name] {
			d.keyTwice(at, name, k.Line)
			continue
		}
		own[name] = true
		m.fields = append(m.fields, field{name: name, line: k.Line, value: v})
	}
	if merges == 0 {
		return m
	}
	// A key that is its own as well as merged is there twice. The merged one has no
	// line.
	kept := m.fields[:0]
	for _, f := range m.fields {
		if f.line == 0 && own[f.name] {
			continue
		}
		kept = append(kept, f)
	}
	m.fields = kept
	return m
}

// merge gives the keys that `<<` brings, each once.
func (d *yamlDoc) merge(from value, at string) []field {
	sources := []value{from}
	if from.kind == kindList {
		sources = from.items
	}
	var fields []field
	seen := map[string]bool{}
	for _, source := range sources {
		if source.kind == kindBad {
			continue
		}
		if source.kind != kindMap {
			d.refuse(MergeNotMap, at, source.line, "`<<` takes a map, or a list of maps")
			continue
		}
		for _, f := range source.fields {
			if !seen[f.name] {
				seen[f.name] = true
				fields = append(fields, f)
			}
		}
	}
	return fields
}

// key reads a map's key: a text, or a number that has one way of being written.
func (d *yamlDoc) key(n *yaml.Node, at string) (string, bool) {
	if n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	v := value{kind: kindList}
	if n.Kind == yaml.ScalarNode {
		v = d.scalar(n, member(at, n.Value))
	}
	switch v.kind {
	case kindText, kindInt, kindFloat:
		return v.text, true
	case kindBad: // said already
	case kindNull, kindBool, kindList, kindMap:
		d.refuse(KeyNotText, member(at, n.Value), n.Line, "a key must be a text: quote it")
	}
	return "", false
}

func (d *yamlDoc) scalar(n *yaml.Node, at string) value {
	if n.Style&yaml.TaggedStyle != 0 && n.ShortTag() != "!!str" {
		d.tagless(n, at)
		return value{}
	}
	const quoted = yaml.TaggedStyle | yaml.DoubleQuotedStyle | yaml.SingleQuotedStyle | yaml.LiteralStyle | yaml.FoldedStyle
	if n.Style&quoted != 0 {
		return value{kind: kindText, text: n.Value}
	}
	switch n.Value {
	case "", "~", "null", "Null", "NULL":
		return value{kind: kindNull}
	case yes, "True", "TRUE":
		return boolean(true)
	case no, "False", "FALSE":
		return boolean(false)
	}
	if kind, ok := number(n.Value); ok {
		return value{kind: kind, text: n.Value}
	}
	if n.ShortTag() != "!!str" || yaml11.MatchString(n.Value) {
		d.refuse(ValueAmbiguous, at, n.Line, n.Value+" is a text to some YAML readers and not to others, or loses how it is written: quote it if it is a text")
		return value{}
	}
	return value{kind: kindText, text: n.Value}
}

// yaml11 is what YAML 1.1 (https://yaml.org/type/) reads as something other than
// text, beyond what the library does: its words for true and false, numbers in
// base 60 such as 22:22, and dates. `y` and `n` are left out, as text: 1.1 has them
// too, but the readers we know of don't.
var yaml11 = regexp.MustCompile(`^(?:` + strings.Join([]string{
	`yes|Yes|YES|no|No|NO|on|On|ON|off|Off|OFF`,
	`[-+]?[0-9][0-9_]*(?::[0-5]?[0-9])+(?:\.[0-9_]*)?`,
	`[-+]?(?:0b[01_]+|0x[0-9a-fA-F_]+|[0-9][0-9_]*)`,
	`[-+]?(?:[0-9][0-9_]*\.[0-9_]*|\.[0-9][0-9_]*)(?:[eE][-+]?[0-9]+)?`,
	`[0-9]{4}-[0-9]{1,2}-[0-9]{1,2}(?:(?:[Tt]|[ \t]+)[0-9]{1,2}:[0-9]{2}:[0-9]{2}.*)?`,
}, "|") + `)$`)

func index(at string, i int) string { return fmt.Sprintf("%s[%d]", at, i) }

func member(at, name string) string {
	if at == "" {
		return name
	}
	return at + "." + name
}
