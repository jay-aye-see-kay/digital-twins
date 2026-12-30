package graphql

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// hungUp is a body whose sender goes away as its last byte is read.
type hungUp struct {
	io.Reader

	leave context.CancelFunc
}

func (h hungUp) Read(p []byte) (int, error) {
	n, err := h.Reader.Read(p)
	if err != nil {
		h.leave()
	}
	return n, err //nolint:wrapcheck // the reader it stands for
}

// TestAskedAndGone: a query or a mutation whose sender has gone before it is run isn't, which is no
// fault of the twin's.
func TestAskedAndGone(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)
	seq := f.tw.Status().Seq
	for _, query := range []string{
		`{"query":"{ viewer { login } }"}`,
		`{"query":"mutation { updateRepository(input: {repositoryId: \"x\"}) { clientMutationId } }"}`,
	} {
		ctx, leave := context.WithCancel(t.Context())
		r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/graphql", hungUp{strings.NewReader(query), leave})
		r.Header.Set("Authorization", "Bearer "+token("alice"))
		rec := httptest.NewRecorder()
		if err := f.tw.Exclusive(func() error { f.h.ServeHTTP(rec, r); return nil }); err != nil {
			t.Fatal(err)
		}
		if ctx.Err() == nil || rec.Body.Len() != 0 {
			t.Errorf("%v: answered %s", ctx.Err(), rec.Body)
		}
	}
	if f.tw.Status().Seq != seq {
		t.Error("it was run")
	}
}
