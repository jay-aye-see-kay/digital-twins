package workflowplan

import (
	"math"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
)

// evaluator works out expressions with what is known: the contexts by name, and what the
// status functions give. Of an expression that reads something not known yet, it works
// out what it can and leaves the rest standing, as an expression of that alone.
type evaluator struct {
	contexts map[string]Value
	status   map[string]Value // by function
	spent    *int             // by all of a file's expressions (maxSpent)
}

// result is what an expression came to: a value and, if that isn't known, the expression
// that is left.
type result struct {
	Value

	left *node
}

func (e *evaluator) spend(n int) bool {
	*e.spent += n
	return *e.spent <= maxSpent
}

// eval works out a node. truth says that only whether it is true matters, so that `x &&
// false` is false whatever x is.
func (e *evaluator) eval(n *node, truth bool) result {
	if !e.spend(1) {
		return result{tooMuch(), n}
	}
	switch n.op {
	case opLiteral:
		return result{n.value, n}
	case opName:
		return result{e.contexts[n.text].at(n), n}
	case opIndex:
		return e.index(n)
	case opStar:
		return e.star(n)
	case opCall:
		return e.call(n)
	case opNot:
		of := e.eval(n.args[0], true)
		if of.known() {
			return known(Bool(!of.truthy()))
		}
		return e.stands(&node{op: opNot}, of)
	case opCompare:
		return e.compare(n)
	case opAnd:
		return e.joined(n, truth, false)
	case opOr:
		return e.joined(n, truth, true)
	}
	return result{}
}

func known(v Value) result { return result{v, literal(v)} }

// stands is an operation some of whose operands aren't known: it is left to be asked again.
func (e *evaluator) stands(n *node, of ...result) result {
	why := &later{}
	for _, r := range of {
		why.add(r.Value)
		n.args = append(n.args, e.leave(r))
	}
	return result{Value{kind: kindLater, later: why}, n}
}

// leave is an operand as it is left in an expression: what is known as itself, not by the
// name it was read by.
func (e *evaluator) leave(r result) *node {
	switch {
	case r.open():
		return r.left
	case !r.compound():
		return literal(r.Value)
	case !e.spend(r.size()):
		return r.left // and the file is refused
	}
	var b strings.Builder
	r.writeJSON(&b, false, "")
	f, _ := functionNamed(fnFromJSON)
	return &node{op: opCall, text: f.name, call: f, args: []*node{literal(Text(b.String()))}}
}

// add is why a value, or something in it, isn't known.
func (l *later) add(v Value) {
	const most = 5  // reasons, of one expression
	switch v.kind { //nolint:exhaustive // the rest are known
	case "":
		l.why = append(l.why, Refusal{Reason: ValueUnknown, Detail: "a value the twin doesn't know"})
	case kindLater:
		l.fails = l.fails || v.later.fails
		for _, why := range v.later.why {
			if !slices.Contains(l.why, why) && len(l.why) < most {
				l.why = append(l.why, why)
			}
		}
	case workflowfile.KindList:
		for _, item := range v.list.items {
			if item.open() && len(l.why) < most {
				l.add(item)
			}
		}
	case workflowfile.KindMap:
		for _, f := range v.object.fields {
			if f.Value.open() && len(l.why) < most {
				l.add(f.Value)
			}
		}
		if v.object.rest != nil && len(l.why) < most {
			l.add(*v.object.rest)
		}
	}
}

// joined is && and ||, which give one of their operands. ends is the truth of the left one
// that ends it.
func (e *evaluator) joined(n *node, truth, ends bool) result {
	left := e.eval(n.args[0], truth)
	if left.known() {
		if left.truthy() == ends {
			return left
		}
		return e.eval(n.args[1], truth)
	}
	right := e.eval(n.args[1], truth)
	if truth && right.known() {
		switch {
		case right.truthy() != ends:
			return left
		case !left.later.fails:
			return known(Bool(ends))
		}
	}
	return e.stands(&node{op: n.op, text: n.text}, left, right)
}

// index is a property of a map, an item of a list, or either of each thing a filter gave.
// One that isn't there is null.
func (e *evaluator) index(n *node) result {
	of, key := e.eval(n.args[0], false), e.eval(n.args[1], false)
	if n.args[0].op == opName {
		of.Value = e.contexts[n.args[0].text] // so that what isn't known is the property
	}
	left := &node{op: opIndex, args: []*node{of.left, e.leave(key)}}
	switch {
	case !of.known():
		if !n.args[0].isPath() {
			return result{refused(CastUnclear, "a property of `%s`, which isn't known yet", of.left), left}
		}
		return result{of.at(left), left}
	case !key.known() || key.open():
		if !of.compound() {
			return known(Null())
		}
		return e.stands(&node{op: opIndex}, of, key)
	case key.compound():
		return result{refused(CastUnclear, "a property whose name is a list or a map"), left}
	}
	if of.kind == workflowfile.KindList && of.list.filtered {
		if !e.spend(len(of.list.items)) {
			return result{tooMuch(), left}
		}
		var items []Value
		for _, item := range of.list.items {
			if v, there := item.get(key.Value, left); there {
				items = append(items, v)
			}
		}
		return result{filtered(items), left}
	}
	v, _ := of.get(key.Value, left)
	return result{v, left}
}

// isPath says that a node is a context, or a property of one.
func (n *node) isPath() bool {
	return n.op == opName || (n.op == opIndex || n.op == opStar) && n.args[0].isPath()
}

// at is a value that isn't known, as what was asked for is: the reason names it.
func (v Value) at(asked *node) Value {
	if v.kind == "" {
		return Value{kind: kindLater, later: &later{why: []Refusal{{Reason: ValueUnknown, Detail: "the twin doesn't know `" + asked.String() + "`"}}}}
	}
	return v
}

// get is a property or an item of a value, and whether it is there.
func (v Value) get(key Value, asked *node) (Value, bool) {
	switch v.kind {
	case "", kindLater:
		return v.at(asked), true
	case workflowfile.KindMap:
		name, _ := key.cast()
		if p, ok := v.object.property(name); ok {
			return p.at(asked), true
		}
		if v.object.rest != nil {
			return v.object.rest.at(asked), true
		}
	case workflowfile.KindList:
		i := math.Floor(key.asNumber())
		if i >= 0 && i < float64(len(v.list.items)) {
			return v.list.items[int(i)].at(asked), true
		}
	case workflowfile.KindNull, workflowfile.KindBool, workflowfile.KindNumber, workflowfile.KindText:
	}
	return Null(), false
}

func filtered(items []Value) Value {
	v := List(items...)
	v.list.filtered = true
	return v
}

// star is an object filter: the items of a list, the values of a map, or those of each
// thing another filter gave.
func (e *evaluator) star(n *node) result {
	of := e.eval(n.args[0], false)
	left := &node{op: opStar, args: []*node{of.left}}
	if !of.known() {
		if !n.args[0].isPath() {
			return result{refused(CastUnclear, "a filter of `%s`, which isn't known yet", of.left), left}
		}
		return result{of.at(left), left}
	}
	var items []Value
	from := []Value{of.Value}
	if of.kind == workflowfile.KindList && of.list.filtered {
		from = of.list.items
	}
	for _, v := range from {
		switch v.kind {
		case workflowfile.KindList:
			items = append(items, v.list.items...)
		case workflowfile.KindMap:
			for _, f := range v.object.fields {
				items = append(items, f.Value.at(left))
			}
			if v.object.rest != nil && !v.object.rest.known() { // one that is known is of no property that is there
				items = append(items, v.object.rest.at(left))
			}
		case "", kindLater:
			items = append(items, v)
		case workflowfile.KindNull, workflowfile.KindBool, workflowfile.KindNumber, workflowfile.KindText:
		}
		if !e.spend(len(items)) {
			return result{tooMuch(), left}
		}
	}
	return result{filtered(items), left}
}

func (e *evaluator) compare(n *node) result {
	a, b := e.eval(n.args[0], false), e.eval(n.args[1], false)
	if !a.known() || !b.known() {
		return e.stands(&node{op: opCompare, text: n.text}, a, b)
	}
	if !e.spend(len(a.text) + len(b.text)) {
		return result{tooMuch(), n}
	}
	var is bool
	switch n.text {
	case "==":
		is = equal(a.Value, b.Value)
	case "!=":
		is = !equal(a.Value, b.Value)
	default:
		is = ordered(n.text, a.Value, b.Value)
	}
	return known(Bool(is))
}

// ordered is <, <=, > and >=: of two texts by their characters, without their case
// (believed), else of numbers. With a NaN it is false.
func ordered(operator string, a, b Value) bool {
	below, same := a.asNumber() < b.asNumber(), a.asNumber() == b.asNumber()
	above := a.asNumber() > b.asNumber()
	if a.kind == workflowfile.KindText && b.kind == workflowfile.KindText {
		x, y := fold(a.text), fold(b.text)
		below, same, above = x < y, x == y, x > y
	}
	switch operator {
	case "<":
		return below
	case "<=":
		return below || same
	case ">":
		return above
	}
	return above || same
}

func (e *evaluator) call(n *node) result {
	if status, ok := e.status[n.text]; ok {
		return result{status, n}
	}
	if n.text == fnCase {
		return e.cases(n)
	}
	f := n.call
	args := make([]result, len(n.args))
	values := make([]Value, len(n.args))
	open := false
	for i, arg := range n.args {
		args[i] = e.eval(arg, false)
		values[i] = args[i].Value
		open = open || args[i].open()
	}
	if f.name == fnContains && args[0].known() && !args[1].open() && (args[0].kind == workflowfile.KindList || !open) {
		v := e.contains(values[0], values[1])
		if v.known() {
			return known(v)
		}
		if v.later.fails {
			return result{v, n}
		}
	} else if !open && f.call != nil {
		v := f.call(e, values)
		if v.known() && !v.compound() {
			return known(v)
		}
		return result{v, n}
	}
	left := e.stands(&node{op: opCall, text: n.text, call: n.call}, args...)
	left.later.fails = left.later.fails || !f.total
	return left
}

// cases is case(): the value of the first predicate that is true, else the last one. One
// that isn't true or false isn't converted by the page.
func (e *evaluator) cases(n *node) result {
	if len(n.args)%2 == 0 {
		return result{refused(ArgumentsWrong, "case has predicates, a value for each, and a default"), n}
	}
	var open []result
	last := len(n.args) - 1
	for i := 0; i < last; i += 2 {
		predicate := e.eval(n.args[i], false)
		switch {
		case !predicate.known():
			open = append(open, predicate, e.eval(n.args[i+1], false))
			continue
		case predicate.kind != workflowfile.KindBool:
			return result{refused(CastUnclear, "case has a predicate that is %s", predicate.kind), n}
		case !predicate.truth:
			continue
		}
		last = i + 1
	}
	value := e.eval(n.args[last], false)
	if open == nil {
		return value
	}
	left := e.stands(&node{op: opCall, text: fnCase, call: n.call}, append(open, value)...)
	left.later.fails = true
	return left
}

// text works out a text with expressions in it. One that is a single expression is what
// that gives; else each is converted to a text.
func (e *evaluator) text(text string) Value {
	parts, why := pieces(text)
	switch {
	case why != nil:
		return refused(why.Reason, "%s", why.Detail)
	case len(parts) == 1 && parts[0].expr != nil:
		return e.eval(parts[0].expr, false).Value
	}
	out, missing := "", &later{fails: true}
	for _, part := range parts {
		if part.expr == nil {
			out += part.text
			continue
		}
		v := e.eval(part.expr, false).Value
		s, ok := v.cast()
		switch {
		case !v.known():
			missing.add(v)
		case !ok:
			missing.add(refused(CastUnclear, "a list or a map in a text, to which they aren't converted"))
		case len(out)+len(s) > maxText || !e.spend(len(out)+len(s)):
			return tooMuch()
		}
		out += s
	}
	if missing.why != nil {
		return Value{kind: kindLater, later: missing}
	}
	return Text(out)
}

// file is a value of the file with its expressions worked out.
func (e *evaluator) file(v workflowfile.Value) Value {
	switch v.Kind {
	case workflowfile.KindText:
		return e.text(v.Text)
	case workflowfile.KindList:
		items := make([]Value, len(v.Items))
		for i, item := range v.Items {
			items[i] = e.file(item)
		}
		return List(items...)
	case workflowfile.KindMap:
		return Map(e.fields(v.Fields)...)
	case workflowfile.KindBool:
		return Bool(v.Text == nameTrue)
	case workflowfile.KindNumber:
		n, ok := FromJSON(v.Text)
		if !ok {
			return refused(ValueUnusable, "%q isn't a number", v.Text)
		}
		return n
	case workflowfile.KindNull:
	}
	return Null()
}

func (e *evaluator) fields(from []workflowfile.Field) []Field {
	out := make([]Field, len(from))
	for i, f := range from {
		out[i] = Field{Name: f.Name, Value: e.file(f.Value)}
	}
	return out
}
