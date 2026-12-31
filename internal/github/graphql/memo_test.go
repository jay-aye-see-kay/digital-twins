package graphql

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
)

// TestOneMemoAnswersEveryQuery: gh's queries, answered from one Memo that goes on from each
// to the next, answer as each does by itself. So what a Memo keeps is right for whoever asks
// next, and nobody who was given it changed it.
func TestOneMemoAnswersEveryQuery(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	alice := projectReader(f, "read:project")
	memo := prdb.WithMemo(t.Context())
	for _, q := range ghQueries(t) {
		if strings.Contains(q.Query, "mutation") {
			continue
		}
		body, err := json.Marshal(map[string]any{"query": q.Query, "variables": q.Variables})
		if err != nil {
			t.Fatal(err)
		}
		ask := func(ctx context.Context) string {
			r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/graphql", strings.NewReader(string(body)))
			r.Header.Set("Authorization", "Bearer "+token(alice))
			w := httptest.NewRecorder()
			if err := f.tw.Exclusive(func() error { f.h.ServeHTTP(w, r); return nil }); err != nil {
				t.Fatal(err)
			}
			return w.Body.String()
		}
		want := ask(t.Context())
		for range 2 {
			if got := ask(memo); got != want {
				t.Fatalf("%s\n from the Memo %s\n     by itself %s", q.Commands[0], got, want)
			}
		}
	}
}
