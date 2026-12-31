package prdb

import (
	"context"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
)

// Memo is what the reads of one request keep for each other: an env for each viewer, with
// the pull requests, the repositories, the accounts and the rest that a read of one field, or
// of one item of a list, asks for again after another did.
//
// A read depends on nothing but the state's ReadState and its arguments, so what is kept is
// gone on with only while the first stays: after a write, taken or refused, or once a clock
// that runs has moved, each thing is read afresh. A Memo is in a request's context (WithMemo)
// and goes with it. A request reads one thing at a time (GraphQL's fields too, by their gate),
// so it has no lock.
//
// What a read gives is a copy of what is kept, but for what its pointers and slices lead to,
// which nobody may change.
type Memo struct {
	state  int64
	readAt time.Time
	envs   map[string]*env // by orgdb.AccessKey
}

type memoCtxKey struct{}

// WithMemo returns ctx with a Memo for the reads made with it: a new one, unless it has one.
func WithMemo(ctx context.Context) context.Context {
	if memoOf(ctx) != nil {
		return ctx
	}
	return context.WithValue(ctx, memoCtxKey{}, &Memo{})
}

// memoOf is ctx's Memo, or nil (which keeps nothing).
func memoOf(ctx context.Context) *Memo {
	m, _ := ctx.Value(memoCtxKey{}).(*Memo)
	return m
}

// env is the viewer's env in the state that State.Read has just read, for that is what
// ReadState says.
func (m *Memo) env(ctx context.Context, r *Reader, v Viewer) *env {
	if m == nil {
		return &env{}
	}
	if state, at := r.p.ReadState(); m.envs == nil || state != m.state || !at.Equal(m.readAt) {
		*m = Memo{state: state, readAt: at, envs: map[string]*env{}}
	}
	k := orgdb.AccessKey(ctx, v)
	if m.envs[k] == nil {
		m.envs[k] = &env{}
	}
	return m.envs[k]
}

// kept is what is in m under k, or if there is nothing what read gives, which is then.
func kept[K comparable, V any](m *map[K]V, k K, read func() V) V {
	v, ok := (*m)[k]
	if !ok {
		v = read()
		keep(m, k, v)
	}
	return v
}

// found is kept where read may refuse, which keeps nothing.
func found[K comparable, V any](m *map[K]V, k K, read func() (V, error)) (V, error) {
	if v, ok := (*m)[k]; ok {
		return v, nil
	}
	v, err := read()
	if err == nil {
		keep(m, k, v)
	}
	return v, err
}

func keep[K comparable, V any](m *map[K]V, k K, v V) {
	if *m == nil {
		*m = map[K]V{}
	}
	(*m)[k] = v
}
