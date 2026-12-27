package workflowplan

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
)

// maxMatrix is how many jobs a matrix can make: "a maximum of 256 jobs per workflow run".
const maxMatrix = 256

// matrix is a job's, with its expressions worked out.
type matrix struct {
	variables        []Field // each a list
	include, exclude []*object
}

const keyInclude, keyExclude = "include", "exclude"

// matrix works out a matrix's expressions. ok is false if something in it was refused.
func (p *planner) matrix(at string, m workflowfile.Matrix, e *evaluator) (matrix, bool) {
	var fields []Field
	if m.Expr != "" {
		v := e.text(m.Expr)
		if !p.usable(at, v, workflowfile.KindMap, "a map") {
			return matrix{}, false
		}
		fields = v.object.fields
	}
	for _, v := range m.Variables {
		values := make([]Value, len(v.Values))
		for i, item := range v.Values {
			values[i] = e.file(item)
		}
		f := Field{v.Name, List(values...)}
		if v.Expr != "" {
			f.Value = e.text(v.Expr)
		}
		fields = append(fields, f)
	}
	for _, part := range []struct {
		name string
		expr string
		list []workflowfile.Combination
	}{{keyInclude, m.IncludeExpr, m.Include}, {keyExclude, m.ExcludeExpr, m.Exclude}} {
		f := Field{Name: part.name}
		switch {
		case part.expr != "":
			f.Value = e.text(part.expr)
		case part.list != nil:
			entries := make([]Value, len(part.list))
			for i, entry := range part.list {
				entries[i] = Map(e.fields(entry)...)
			}
			f.Value = List(entries...)
		default:
			continue
		}
		fields = append(fields, f)
	}
	return p.sorted(at, fields)
}

// sorted takes include and exclude from among a matrix's variables.
func (p *planner) sorted(at string, fields []Field) (matrix, bool) {
	out, ok := matrix{}, true
	for _, f := range fields {
		here := at + "." + f.Name
		if !p.usable(here, f.Value, workflowfile.KindList, "a list") {
			ok = false
			continue
		}
		var entries *[]*object
		switch f.Name {
		case keyInclude:
			entries = &out.include
		case keyExclude:
			entries = &out.exclude
		default:
			out.variables = append(out.variables, f)
			if len(f.Value.list.items) == 0 {
				p.refuse(here, Refusal{Reason: MatrixEmpty, Detail: "a variable without a value"})
				ok = false
			}
			continue
		}
		for i, entry := range f.Value.list.items {
			if p.usable(fmt.Sprintf("%s[%d]", here, i), entry, workflowfile.KindMap, "a map") {
				*entries = append(*entries, entry.object)
			} else {
				ok = false
			}
		}
	}
	return out, ok
}

// usable refuses a value that isn't known whole, or that is of another kind.
func (p *planner) usable(at string, v Value, kind workflowfile.Kind, want string) bool {
	switch {
	case v.open():
		why := &later{}
		why.add(v)
		p.refuse(at, why.why...)
		return false
	case v.kind != kind:
		p.refuse(at, Refusal{Reason: ValueUnusable, Detail: fmt.Sprintf("it comes to %s, and has to be %s", v.kind, want)})
		return false
	}
	return true
}

// expand gives the combinations of a matrix, in the order the page has them: the first
// variable changes last, and those that only `include` has come after. ok is false if
// something was refused.
func (p *planner) expand(at string, m matrix, e *evaluator) (combinations []*object, ok bool) {
	originals, why := m.originals(e)
	var all [][]Field
	if why == nil {
		all, why = m.included(originals, e)
	}
	switch {
	case why != nil:
	case len(all) > maxMatrix:
		why = &Refusal{Reason: MatrixTooBig, Detail: fmt.Sprintf("it makes more than %d jobs", maxMatrix)}
	case len(all) == 0:
		why = &Refusal{Reason: MatrixEmpty, Detail: "it makes no job"}
	}
	if why != nil {
		p.refuse(at+why.At, *why)
		return nil, false
	}
	for _, combination := range all {
		combinations = append(combinations, Map(combination...).object)
	}
	return combinations, true
}

func (m matrix) variable(name string) bool {
	return slices.ContainsFunc(m.variables, func(f Field) bool { return fold(f.Name) == fold(name) })
}

func tooManyCombinations() *Refusal {
	return &Refusal{Reason: TooMuch, Detail: "it has too many combinations to go through"}
}

func unclear(where string) *Refusal {
	return &Refusal{Reason: MatchUnclear, At: "." + where, Detail: "a value of an entry is like one of the matrix, and not the same"}
}

// originals are the combinations of the variables' values, less what `exclude` takes out.
// It stops once there are too many.
func (m matrix) originals(e *evaluator) ([][]Field, *Refusal) {
	for _, entry := range m.exclude {
		if len(entry.fields) == 0 {
			return nil, &Refusal{Reason: ExcludeUnknown, At: "." + keyExclude, Detail: "an entry that names no variable"}
		}
		for _, f := range entry.fields {
			if !m.variable(f.Name) {
				return nil, &Refusal{Reason: ExcludeUnknown, At: "." + keyExclude, Detail: "`" + f.Name + "` is no variable of the matrix"}
			}
		}
	}
	if len(m.variables) == 0 {
		return nil, nil
	}
	var out [][]Field
	for next := make([]int, len(m.variables)); next != nil && len(out) <= maxMatrix; next = following(next, m.variables) {
		combination := make([]Field, len(next))
		for i, f := range m.variables {
			combination[i] = Field{f.Name, f.Value.list.items[next[i]]}
		}
		excluded, why := m.excludes(combination, e)
		if why != nil {
			return nil, why
		}
		if !excluded {
			out = append(out, combination)
		}
	}
	return out, nil
}

func (m matrix) excludes(combination []Field, e *evaluator) (bool, *Refusal) {
	if !e.spend(8 * len(combination) * (1 + len(m.exclude))) {
		return false, tooManyCombinations()
	}
	for _, entry := range m.exclude {
		switch matches(combination, entry.fields) {
		case matchNo:
		case matchUnclear:
			return false, unclear(keyExclude)
		case matchYes:
			return true, nil
		}
	}
	return false, nil
}

// included are the original combinations with what `include` adds to them, and those it
// makes itself. An entry is added to each original whose own values it doesn't change, over
// what an earlier entry added; one that fits none is a combination of its own.
func (m matrix) included(originals [][]Field, e *evaluator) ([][]Field, *Refusal) {
	all := slices.Clone(originals)
	for _, entry := range m.include {
		if len(all) > maxMatrix {
			break
		}
		var own, added []Field
		for _, f := range entry.fields {
			if m.variable(f.Name) {
				own = append(own, f)
			} else {
				added = append(added, f)
			}
		}
		fits := false
		for i, combination := range originals {
			if !e.spend(8 * (len(combination) + len(entry.fields))) {
				return nil, tooManyCombinations()
			}
			switch matches(combination, own) {
			case matchNo:
			case matchUnclear:
				return nil, unclear(keyInclude)
			case matchYes:
				fits = true
				all[i] = with(all[i], added)
			}
		}
		if !fits {
			all = append(all, entry.fields)
		}
	}
	return all, nil
}

// following is the next combination, by the place of each variable's value; nil after the
// last.
func following(places []int, variables []Field) []int {
	for i := len(places) - 1; i >= 0; i-- {
		if places[i]++; places[i] < len(variables[i].Value.list.items) {
			return places
		}
		places[i] = 0
	}
	return nil
}

// with sets fields of a combination, over any of the same name.
func with(combination, fields []Field) []Field {
	out := slices.Clone(combination)
	for _, f := range fields {
		i := slices.IndexFunc(out, func(other Field) bool { return fold(other.Name) == fold(f.Name) })
		if i < 0 {
			out = append(out, f)
		} else {
			out[i].Value = f.Value
		}
	}
	return out
}

type match int

const (
	matchNo match = iota
	matchYes
	matchUnclear
)

// matches says whether a combination has every one of the values given. Two values match
// if they are the same. Of two that are only alike, as 16 and '16' or a map and a part of
// it, no page says whether they do.
func matches(combination, entry []Field) match {
	out := matchYes
	for _, want := range entry {
		i := slices.IndexFunc(combination, func(f Field) bool { return fold(f.Name) == fold(want.Name) })
		switch {
		case same(combination[i].Value, want.Value):
		case alike(combination[i].Value, want.Value):
			out = matchUnclear
		default:
			return matchNo
		}
	}
	return out
}

func alike(a, b Value) bool {
	if a.compound() || b.compound() {
		return a.kind == b.kind
	}
	x, _ := a.cast()
	y, _ := b.cast()
	return equal(a, b) || fold(x) == fold(y)
}

// leaves are the texts of a combination's values, those inside others too, in their order.
// None is empty.
func leaves(v Value) []string {
	var out []string
	switch v.kind {
	case workflowfile.KindList:
		for _, item := range v.list.items {
			out = append(out, leaves(item)...)
		}
	case workflowfile.KindMap:
		for _, f := range v.object.fields {
			out = append(out, leaves(f.Value)...)
		}
	case workflowfile.KindNull, workflowfile.KindBool, workflowfile.KindNumber, workflowfile.KindText:
		if text, _ := v.cast(); text != "" {
			out = append(out, text)
		}
	}
	return out
}

// named puts the values in one, at any depth, by their names after the prefix. An item of a
// list has its place, from 0.
func named(out map[string]string, prefix string, v Value) {
	switch v.kind {
	case workflowfile.KindList:
		for i, item := range v.list.items {
			named(out, prefix+"."+strconv.Itoa(i), item)
		}
	case workflowfile.KindMap:
		for _, f := range v.object.fields {
			named(out, strings.TrimPrefix(prefix+"."+f.Name, "."), f.Value)
		}
	case workflowfile.KindNull, workflowfile.KindBool, workflowfile.KindNumber, workflowfile.KindText:
		out[prefix], _ = v.cast()
	}
}
