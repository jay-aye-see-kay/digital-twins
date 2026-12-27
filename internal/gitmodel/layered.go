package gitmodel

import (
	"maps"
	"slices"
)

// layered is a map that only grows, and that a copy shares: copying it freezes what it
// holds, and each goes on in a map of its own on top. Layers are joined as they are
// frozen, each at least twice as large as the next, so there are few of them, and an entry
// is moved few times.
type layered[V any] struct {
	frozen []map[string]V // the largest first
	top    map[string]V
}

func (l *layered[V]) get(k string) (V, bool) {
	if v, ok := l.top[k]; ok {
		return v, true
	}
	for _, m := range slices.Backward(l.frozen) {
		if v, ok := m[k]; ok {
			return v, true
		}
	}
	var none V
	return none, false
}

func (l *layered[V]) set(k string, v V) {
	if l.top == nil {
		l.top = map[string]V{}
	}
	l.top[k] = v
}

// share is the map for a copy, that sees nothing of what is set here afterwards, nor this
// of what is set there.
func (l *layered[V]) share() layered[V] {
	if len(l.top) > 0 {
		last, under := l.top, l.frozen
		for len(under) > 0 && len(under[len(under)-1]) < 2*len(last) {
			joined := make(map[string]V, len(under[len(under)-1])+len(last))
			maps.Copy(joined, under[len(under)-1])
			maps.Copy(joined, last)
			last, under = joined, under[:len(under)-1]
		}
		// A new list: another copy may have this one's.
		l.frozen, l.top = append(append(make([]map[string]V, 0, len(under)+1), under...), last), nil
	}
	return layered[V]{frozen: l.frozen}
}

// all yields every entry once, in no order.
func (l *layered[V]) all(yield func(string, V) bool) {
	for i := len(l.frozen); i >= 0; i-- {
		at := l.top
		if i < len(l.frozen) {
			at = l.frozen[i]
		}
		for k, v := range at {
			if !l.above(i, k) && !yield(k, v) {
				return
			}
		}
	}
}

// above is whether a layer over the i-th has the key.
func (l *layered[V]) above(i int, k string) bool {
	for j := i + 1; j < len(l.frozen); j++ {
		if _, ok := l.frozen[j][k]; ok {
			return true
		}
	}
	if i == len(l.frozen) {
		return false
	}
	_, ok := l.top[k]
	return ok
}

func (l *layered[V]) keys(yield func(string) bool) {
	for k := range l.all {
		if !yield(k) {
			return
		}
	}
}
