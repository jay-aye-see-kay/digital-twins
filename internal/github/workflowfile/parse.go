package workflowfile

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/go-faster/yaml"
)

const (
	// maxAliased is how much a file's aliases may add to it, by value.size: the twin's
	// own number, as no page has one.
	maxAliased = 100_000
	// sizeCap keeps the count of a file made to explode from overflowing.
	sizeCap = 1 << 40
	// maxSize is the most a workflow file may be: "500 KB or smaller" (believed to be
	// of 1,024 bytes).
	maxSize = 500 << 10
)

// document turns the library's nodes into values. Only its nodes are used, so that a
// value as it is written, a key that is there twice and a tag can be seen.
type document struct {
	*reader

	done map[*yaml.Node]value // what an alias shares
	size int                  // of what is written in the file
}

// parse gives the file as one value, null if there is nothing in it.
func (r *reader) parse(text []byte) (value, bool) {
	if len(text) > maxSize {
		r.refuse(FileTooBig, "", 0, fmt.Sprintf("it has %d bytes, and a workflow file has to be 500 KB or smaller", len(text)))
		return value{}, false
	}
	dec := yaml.NewDecoder(bytes.NewReader(text))
	var root, next yaml.Node
	switch err := dec.Decode(&root); {
	case errors.Is(err, io.EOF):
		return value{kind: KindNull}, true
	case err != nil:
		r.refuse(Malformed, "", 0, "it isn't YAML: "+strings.TrimPrefix(err.Error(), "yaml: "))
		return value{}, false
	}
	switch err := dec.Decode(&next); {
	case err == nil:
		r.refuse(SeveralDocuments, "", next.Line, "it has more than one YAML document")
		return value{}, false
	case !errors.Is(err, io.EOF):
		r.refuse(Malformed, "", 0, "it isn't YAML: "+strings.TrimPrefix(err.Error(), "yaml: "))
		return value{}, false
	}
	doc := document{reader: r, done: map[*yaml.Node]value{}}
	v := doc.value(&root, "")
	if v.size-doc.size > maxAliased {
		r.refuse(ExcessiveAliasing, "", 0, "its aliases make it too big")
		return value{}, false
	}
	return v, true
}

func (d *document) value(n *yaml.Node, at string) value {
	if n.Kind == yaml.AliasNode {
		v, ok := d.done[n.Alias]
		if !ok {
			v = d.value(n.Alias, at) // a key, which isn't read as a value
		}
		v.line = n.Line
		return v
	}
	v := d.written(n, at)
	v.line = n.Line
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

func (d *document) written(n *yaml.Node, at string) value {
	if n.Style&yaml.TaggedStyle != 0 && (n.Kind != yaml.ScalarNode || n.ShortTag() != "!!str") {
		if strings.HasPrefix(n.Tag, "!!") || strings.HasPrefix(n.Tag, "tag:") {
			d.refuse(Tagged, at, n.Line, n.Tag+" is a YAML tag")
		} else {
			d.refuse(ExclamationMark, at, n.Line, "it begins with an exclamation mark, which is YAML's: quote it, or put an expression in `${{ }}`")
		}
		return value{}
	}
	switch n.Kind {
	case yaml.DocumentNode:
		return d.value(n.Content[0], at)
	case yaml.SequenceNode:
		list := value{kind: KindList}
		for i, item := range n.Content {
			list.items = append(list.items, d.value(item, index(at, i)))
		}
		return list
	case yaml.MappingNode:
		return d.mapping(n, at)
	case yaml.ScalarNode:
		return d.scalar(n, at)
	case yaml.AliasNode:
	}
	return value{}
}

func (d *document) mapping(n *yaml.Node, at string) value {
	m := value{kind: KindMap}
	seen := map[string]bool{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, node := n.Content[i], n.Content[i+1]
		if k.Kind == yaml.ScalarNode && k.ShortTag() == "!!merge" {
			d.refuse(Merged, member(at, k.Value), k.Line, "`<<` merges maps, and the page on anchors and aliases doesn't have it")
			continue
		}
		name, ok := d.key(k, at)
		v := d.value(node, member(at, name))
		switch {
		case !ok:
		case seen[name]:
			d.keyTwice(at, name, k.Line)
		default:
			seen[name] = true
			m.fields = append(m.fields, field{name: name, line: k.Line, value: v})
		}
	}
	return m
}

// keyTwice refuses a key that its map has already: a job's as GitHub does, which has job
// IDs be unique.
func (d *document) keyTwice(at, name string, line int) {
	if at == keyJobs {
		d.refuse(JobIDTaken, member(at, name), line, fmt.Sprintf("two jobs have the ID %q", name))
		return
	}
	d.refuse(KeyTwice, member(at, name), line, fmt.Sprintf("%q is there twice in one map", name))
}

// key reads a map's key: a text, or a number that is written as GitHub writes it.
func (d *document) key(n *yaml.Node, at string) (string, bool) {
	if n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	if n.Kind == yaml.ScalarNode {
		v := d.scalar(n, member(at, n.Value))
		if v.kind == KindText || v.kind == KindNumber && v.text == v.raw {
			return v.text, true
		}
		if v.kind == kindBad {
			return "", false
		}
	}
	d.refuse(KeyNotText, member(at, n.Value), n.Line, "a key must be a text: quote it")
	return "", false
}

func (d *document) scalar(n *yaml.Node, at string) value {
	const quoted = yaml.TaggedStyle | yaml.DoubleQuotedStyle | yaml.SingleQuotedStyle | yaml.LiteralStyle | yaml.FoldedStyle
	if n.Style&quoted != 0 {
		return value{kind: KindText, text: n.Value}
	}
	v, known := plain(n.Value)
	if !known {
		d.refuse(NumberUnclear, at, n.Line, n.Value+" is a number, and how GitHub writes it isn't known: quote it if it is a text")
		return value{}
	}
	return v
}

func index(at string, i int) string { return fmt.Sprintf("%s[%d]", at, i) }

func member(at, name string) string {
	if at == "" {
		return name
	}
	return at + "." + name
}
