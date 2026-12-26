package workflowplan

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// operation is what a node of an expression does.
type operation int

const (
	opLiteral operation = iota
	opName              // a context
	opIndex             // args: of what, and which
	opStar              // args: of what
	opCall              // a function, with its args
	opNot
	opCompare // ==, !=, <, <=, >, >=
	opAnd
	opOr
)

// node is an expression.
type node struct {
	op    operation
	text  string // a context, a function as the pages write it, or an operator
	value Value  // of a literal: null, true or false, a number or a text
	args  []*node
	call  function // of a call, if there is one of that name
}

// maxExpression is how long an expression may be: the twin's own number (believed to be
// GitHub's).
const maxExpression = 21_000

var (
	identifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*`)
	numeral    = regexp.MustCompile(`^(0x[0-9a-fA-F]+|0o[0-7]+|[-+]?([0-9]+(\.[0-9]*)?|\.[0-9]+)([eE][-+]?[0-9]+)?)`)
	quotedText = regexp.MustCompile(`^'([^']|'')*'`)
)

const nameTrue, nameFalse, nameNull = "true", "false", "null"

// parser reads an expression without its ${{ }}, by precedence: the pages list the
// operators from the one that binds most to the one that binds least.
type parser struct {
	rest string
	why  *Refusal // the first thing wrong
}

func parse(text string) (*node, *Refusal) {
	p := &parser{rest: text}
	if len(text) > maxExpression {
		return nil, &Refusal{Reason: TooMuch, Detail: fmt.Sprintf("an expression of %d characters", len(text))}
	}
	n := p.either(0)
	p.space()
	if p.why == nil && p.rest != "" {
		p.fail("%s isn't expected", p.next())
	}
	if p.why != nil {
		return nil, p.why
	}
	return n, nil
}

func (p *parser) fail(format string, args ...any) *node {
	if p.why == nil {
		p.why = &Refusal{Reason: ExpressionMalformed, Detail: fmt.Sprintf(format, args...)}
		if strings.HasPrefix(p.rest, `"`) {
			p.why = &Refusal{Reason: DoubleQuotes, Detail: "a text in an expression is in single quotes"}
		}
	}
	return &node{}
}

// next is what is next, for a person.
func (p *parser) next() string {
	if p.rest == "" {
		return "the end"
	}
	return fmt.Sprintf("%.20q", p.rest)
}

func (p *parser) space() { p.rest = strings.TrimLeft(p.rest, " \t\r\n") }

// take takes the first of the symbols that is next.
func (p *parser) take(symbols ...string) (string, bool) {
	p.space()
	for _, s := range symbols {
		if strings.HasPrefix(p.rest, s) {
			p.rest = p.rest[len(s):]
			return s, true
		}
	}
	return "", false
}

// chain reads what one kind of operator joins.
func (p *parser) chain(depth int, inner func(depth int) *node, op operation, symbols ...string) *node {
	left := inner(depth)
	for p.why == nil {
		symbol, ok := p.take(symbols...)
		if !ok {
			break
		}
		left = &node{op: op, text: symbol, args: []*node{left, inner(depth)}}
	}
	return left
}

func (p *parser) either(depth int) *node { return p.chain(depth, p.both, opOr, "||") }
func (p *parser) both(depth int) *node   { return p.chain(depth, p.equality, opAnd, "&&") }
func (p *parser) equality(depth int) *node {
	return p.chain(depth, p.relation, opCompare, "==", "!=")
}

func (p *parser) relation(depth int) *node {
	return p.chain(depth, p.not, opCompare, "<=", ">=", "<", ">")
}

func (p *parser) not(depth int) *node {
	if depth > maxDepth {
		p.why = &Refusal{Reason: TooMuch, Detail: fmt.Sprintf("an expression that nests deeper than %d", maxDepth)}
		return &node{}
	}
	if _, ok := p.take("!"); ok {
		return &node{op: opNot, args: []*node{p.not(depth + 1)}}
	}
	return p.path(depth)
}

// path reads a value and the properties after it.
func (p *parser) path(depth int) *node {
	n := p.primary(depth)
	for p.why == nil {
		symbol, ok := p.take(".", "[")
		if !ok {
			return n
		}
		if _, star := p.take("*"); star {
			n = &node{op: opStar, args: []*node{n}}
		} else if symbol == "." {
			name := identifier.FindString(p.rest)
			if name == "" {
				return p.fail("a property has to follow a dot, and %s does", p.next())
			}
			p.rest = p.rest[len(name):]
			n = &node{op: opIndex, args: []*node{n, literal(Text(name))}}
		} else {
			n = &node{op: opIndex, args: []*node{n, p.either(depth + 1)}}
		}
		if symbol == "[" {
			p.close("]")
		}
	}
	return n
}

func (p *parser) close(symbol string) {
	if _, ok := p.take(symbol); !ok {
		p.fail("`%s` is missing before %s", symbol, p.next())
	}
}

func literal(v Value) *node { return &node{op: opLiteral, value: v} }

func (p *parser) primary(depth int) *node {
	if _, ok := p.take("("); ok {
		n := p.either(depth + 1)
		p.close(")")
		return n
	}
	if text := quotedText.FindString(p.rest); text != "" {
		p.rest = p.rest[len(text):]
		return literal(Text(strings.ReplaceAll(text[1:len(text)-1], "''", "'")))
	}
	if text := numeral.FindString(p.rest); text != "" {
		return p.number(text)
	}
	name := identifier.FindString(p.rest)
	if name == "" {
		return p.fail("a value is expected, not %s", p.next())
	}
	p.rest = p.rest[len(name):]
	if _, call := p.take("("); call {
		return p.call(name, depth)
	}
	switch name {
	case nameNull:
		return literal(Null())
	case nameTrue, nameFalse:
		return literal(Bool(name == nameTrue))
	}
	return &node{op: opName, text: strings.ToLower(name)}
}

func (p *parser) number(text string) *node {
	after := strings.TrimPrefix(p.rest, text)
	if after != "" && (identifier.MatchString(after) || strings.ContainsRune(".0123456789", rune(after[0]))) {
		return p.fail("%s isn't a number", p.next())
	}
	var n float64
	var err error
	if len(text) > 1 && (text[1] == 'x' || text[1] == 'o') {
		var whole int64
		whole, err = strconv.ParseInt(text, 0, 54)
		n = float64(whole)
	} else {
		n, err = strconv.ParseFloat(text, 64)
	}
	if err != nil {
		return p.fail("%s isn't a number, or is too big", text)
	}
	p.rest = after
	return literal(Number(n))
}

func (p *parser) call(name string, depth int) *node {
	n := &node{op: opCall, text: name}
	if f, ok := functionNamed(name); ok {
		n.text, n.call = f.name, f
	}
	if _, ok := p.take(")"); ok {
		return n
	}
	for p.why == nil {
		n.args = append(n.args, p.either(depth+1))
		if _, ok := p.take(","); !ok {
			break
		}
	}
	p.close(")")
	return n
}

// walk visits a node and all in it.
func (n *node) walk(visit func(*node)) {
	visit(n)
	for _, arg := range n.args {
		arg.walk(visit)
	}
}

// has says that the expression, somewhere, reads one of the contexts or calls one of the
// functions.
func (n *node) has(op operation, names ...string) bool {
	found := false
	n.walk(func(n *node) { found = found || n.op == op && slices.Contains(names, n.text) })
	return found
}

func (n *node) count() int {
	count := 0
	n.walk(func(*node) { count++ })
	return count
}

// binds is how much an operation binds: what binds less than its parent is written in
// parentheses.
func (n *node) binds() int {
	switch n.op {
	case opOr:
		return 1
	case opAnd:
		return 2
	case opCompare:
		if n.text == "==" || n.text == "!=" {
			return 3
		}
		return 4
	case opNot:
		return 5
	case opLiteral, opName, opIndex, opStar, opCall:
	}
	return 6
}

// String writes the expression in GitHub's language: parse reads the same one back.
func (n *node) String() string {
	var b strings.Builder
	n.write(&b, 0)
	return b.String()
}

func (n *node) write(b *strings.Builder, least int) {
	if n.binds() < least {
		b.WriteByte('(')
		defer b.WriteByte(')')
	}
	switch n.op {
	case opLiteral:
		if text, ok := n.value.cast(); ok && n.value.kind == Text("").kind {
			b.WriteString("'" + strings.ReplaceAll(text, "'", "''") + "'")
		} else {
			n.value.writeJSON(b, false, "")
		}
	case opName:
		b.WriteString(n.text)
	case opIndex:
		n.args[0].writeBase(b)
		if key := n.args[1]; key.op == opLiteral && identifier.FindString(key.value.text) == key.value.text && key.value.text != "" {
			b.WriteString("." + key.value.text)
		} else {
			b.WriteByte('[')
			key.write(b, 0)
			b.WriteByte(']')
		}
	case opStar:
		n.args[0].writeBase(b)
		b.WriteString(".*")
	case opCall:
		b.WriteString(n.text + "(")
		for i, arg := range n.args {
			if i > 0 {
				b.WriteString(", ")
			}
			arg.write(b, 0)
		}
		b.WriteByte(')')
	case opNot:
		b.WriteByte('!')
		n.args[0].write(b, n.binds())
	case opCompare, opAnd, opOr:
		n.args[0].write(b, n.binds())
		b.WriteString(" " + n.text + " ")
		n.args[1].write(b, n.binds()+1)
	}
}

// writeBase writes what a property is read of: a number in parentheses, as a dot after it
// would be its own.
func (n *node) writeBase(b *strings.Builder) {
	if n.op == opLiteral && n.value.kind == Number(0).kind {
		b.WriteString("(" + n.String() + ")")
		return
	}
	n.write(b, 6)
}

// piece is a part of a text: an expression, or what is between two.
type piece struct {
	text string
	expr *node // nil for a text
}

// pieces splits a text at its ${{ }}. A `}}` in a text of an expression doesn't end it.
func pieces(text string) ([]piece, *Refusal) {
	const opening, closing = "${{", "}}"
	var out []piece
	for {
		before, after, found := strings.Cut(text, opening)
		if before != "" {
			out = append(out, piece{text: before})
		}
		if !found {
			return out, nil
		}
		end, quoted := -1, false
		for i := range len(after) {
			if after[i] == '\'' {
				quoted = !quoted
			}
			if !quoted && strings.HasPrefix(after[i:], closing) {
				end = i
				break
			}
		}
		if end < 0 {
			return nil, &Refusal{Reason: ExpressionMalformed, Detail: "a `${{` that nothing closes"}
		}
		expr, why := parse(after[:end])
		if why != nil {
			return nil, why
		}
		out = append(out, piece{expr: expr})
		text = after[end+len(closing):]
	}
}
