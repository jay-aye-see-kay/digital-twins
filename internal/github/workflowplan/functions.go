package workflowplan

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
)

// function is one of GitHub's.
type function struct {
	name     string
	min, max int // arguments; a max of -1 is any number
	// where is the one place it can be used in; empty for all.
	where string
	// call gives its value, of arguments that are known whole. nil for those that the
	// evaluator does itself.
	call func(e *evaluator, args []Value) Value
	// total says that it can't fail, if its arguments are known or texts.
	total bool
}

const (
	fnAlways    = "always"
	fnCancelled = "cancelled"
	fnFailure   = "failure"
	fnSuccess   = "success"
	fnHashFiles = "hashFiles"
	fnCase      = "case"
	fnContains  = "contains"
	fnFromJSON  = "fromJSON"
)

func functions() []function {
	const onIf, onSteps = "if", "steps"
	return []function{
		{name: fnContains, min: 2, max: 2, total: true},
		{name: "startsWith", min: 2, max: 2, total: true, call: func(e *evaluator, args []Value) Value {
			return e.ofTexts("startsWith", args, strings.HasPrefix)
		}},
		{name: "endsWith", min: 2, max: 2, total: true, call: func(e *evaluator, args []Value) Value {
			return e.ofTexts("endsWith", args, strings.HasSuffix)
		}},
		{name: "format", min: 2, max: -1, call: (*evaluator).format},
		{name: "join", min: 1, max: 2, call: (*evaluator).join},
		{name: "toJSON", min: 1, max: 1, call: (*evaluator).toJSON},
		{name: fnFromJSON, min: 1, max: 1, call: (*evaluator).fromJSON},
		{name: fnCase, min: 3, max: -1},
		{name: fnHashFiles, min: 1, max: -1, where: onSteps},
		{name: fnAlways, where: onIf},
		{name: fnCancelled, where: onIf},
		{name: fnFailure, where: onIf},
		{name: fnSuccess, where: onIf},
	}
}

func functionNamed(name string) (function, bool) {
	for _, f := range functions() {
		if strings.EqualFold(f.name, name) {
			return f, true
		}
	}
	return function{}, false
}

// ofTexts asks something of two texts, without their case.
func (e *evaluator) ofTexts(name string, args []Value, ask func(s, part string) bool) Value {
	s, ok := args[0].cast()
	part, partOK := args[1].cast()
	if !ok || !partOK {
		return refused(CastUnclear, "%s of a list or a map, which aren't converted to a text", name)
	}
	if !e.spend(len(s) + len(part)) {
		return tooMuch()
	}
	return Bool(ask(fold(s), fold(part)))
}

// contains looks for an item in a list, or for a part of a text. In a list, the page has
// the item be an element, and has the function cast to a text: where the loose comparison
// and that of the texts differ, as for true and 'true', which it is isn't known.
func (e *evaluator) contains(in, item Value) Value {
	if in.kind != workflowfile.KindList {
		return e.ofTexts(fnContains, []Value{in, item}, strings.Contains)
	}
	var doubt Value
	for _, v := range in.list.items {
		if !v.known() {
			if doubt.kind == "" {
				doubt = Value{kind: kindLater, later: &later{}}
				doubt.later.add(v)
			}
			continue
		}
		if !e.spend(v.size() + item.size()) {
			return tooMuch()
		}
		loose := equal(v, item)
		text, ok := v.cast()
		itemText, itemOK := item.cast()
		if ok && itemOK && loose != (fold(text) == fold(itemText)) {
			doubt = refused(CastUnclear, "contains compares %s with %s", v.kind, item.kind)
			continue
		}
		if loose {
			return Bool(true)
		}
	}
	if doubt.kind != "" {
		return doubt
	}
	return Bool(false)
}

var placeholder = regexp.MustCompile(`\{\{|\}\}|\{[0-9]+\}|[{}]`)

func (e *evaluator) format(args []Value) Value {
	pattern, ok := args[0].cast()
	if !ok {
		return refused(CastUnclear, "format of a list or a map")
	}
	var problem Value
	size := len(pattern)
	out := placeholder.ReplaceAllStringFunc(pattern, func(m string) string {
		switch m {
		case "{{", "}}":
			return m[:1]
		case "{", "}":
			problem = refused(ArgumentsWrong, "format has a lone %q: write it twice", m)
			return ""
		}
		i, err := strconv.Atoi(m[1 : len(m)-1])
		if err != nil || i >= len(args)-1 {
			problem = refused(ArgumentsWrong, "format has %s, and %d values", m, len(args)-1)
			return ""
		}
		text, ok := args[i+1].cast()
		if !ok {
			problem = refused(CastUnclear, "format of a list or a map, which aren't converted to a text")
		}
		if size += len(text); size > maxText {
			return ""
		}
		return text
	})
	switch {
	case size > maxText, !e.spend(size):
		return tooMuch()
	case problem.kind != "":
		return problem
	}
	return Text(out)
}

func (e *evaluator) join(args []Value) Value {
	separator := ","
	if len(args) == 2 {
		var ok bool
		if separator, ok = args[1].cast(); !ok {
			return refused(CastUnclear, "join with a list or a map between the values")
		}
	}
	if args[0].kind != workflowfile.KindList {
		text, ok := args[0].cast()
		if !ok {
			return refused(CastUnclear, "join of a map")
		}
		return Text(text)
	}
	var b strings.Builder
	for i, item := range args[0].list.items {
		text, ok := item.cast()
		if !ok {
			return refused(CastUnclear, "join of values that are lists or maps, which aren't converted to a text")
		}
		if i > 0 {
			b.WriteString(separator)
		}
		b.WriteString(text)
		if b.Len() > maxText || !e.spend(len(separator)+len(text)) {
			return tooMuch()
		}
	}
	return Text(b.String())
}

func (e *evaluator) toJSON(args []Value) Value {
	size := args[0].size()
	if size > maxText || !e.spend(size) {
		return tooMuch()
	}
	var b strings.Builder
	args[0].writeJSON(&b, true, "")
	return Text(b.String())
}

func (e *evaluator) fromJSON(args []Value) Value {
	text, ok := args[0].cast()
	if !ok {
		return refused(CastUnclear, "fromJSON of a list or a map")
	}
	if !e.spend(8 * len(text)) {
		return tooMuch()
	}
	v, ok := FromJSON(text)
	if !ok {
		return refused(JSONInvalid, "fromJSON of %.40q", text)
	}
	return v
}

// maxText is how long a text that an expression makes may be, in bytes, and maxSpent what
// the expressions of a file may cost together: the twin's own numbers.
const (
	maxText  = 1 << 20
	maxSpent = 1 << 24
)

func refused(why Reason, format string, args ...any) Value {
	return Value{kind: kindLater, later: &later{why: []Refusal{{Reason: why, Detail: fmt.Sprintf(format, args...)}}, fails: true}}
}

func tooMuch() Value { return refused(TooMuch, "the file's expressions make too much") }
