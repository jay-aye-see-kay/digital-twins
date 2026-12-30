package graphql

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// askVars is ask with variables, for a query that takes them.
func (f *fixture) askVars(login, query string, vars map[string]any) reply {
	f.t.Helper()
	body, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		f.t.Fatal(err)
	}
	r := httptest.NewRequestWithContext(f.t.Context(), http.MethodPost, "/graphql", bytes.NewReader(body))
	if tok := token(login); tok != "" {
		r.Header.Set("Authorization", "Bearer "+tok)
	}
	rec := httptest.NewRecorder()
	if err := f.tw.Exclusive(func() error { f.h.ServeHTTP(rec, r); return nil }); err != nil {
		f.t.Fatal(err)
	}
	out := reply{Status: rec.Code, Raw: rec.Body.String()}
	var parsed struct {
		Data   any              `json:"data"`
		Errors []map[string]any `json:"errors"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		f.t.Fatalf("response is not JSON (%d): %s", rec.Code, rec.Body.String())
	}
	out.Data, out.Errors = parsed.Data, parsed.Errors
	return out
}

// payload is a pull request event type and the names of every field in it,
// nested ones included.
type payload struct {
	typ    string
	fields []string
}

func prPayloads() []payload {
	payloads := prdomain.Payloads()
	out := make([]payload, 0, len(payloads))
	for _, p := range payloads {
		out = append(out, payload{typ: string(p.EventType()), fields: fieldNames(reflect.TypeOf(p), map[reflect.Type]bool{})})
	}
	return out
}

func fieldNames(t reflect.Type, seen map[reflect.Type]bool) []string {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || seen[t] {
		return nil
	}
	seen[t] = true
	var names []string
	for f := range t.Fields() {
		names = append(names, f.Name)
		names = append(names, fieldNames(f.Type, seen)...)
	}
	return names
}

// keyString is a value read for a paging test as a string: a number as its
// digits.
func keyString(v any) string {
	if n, ok := v.(float64); ok {
		return strconv.FormatInt(int64(n), 10)
	}
	return str(v)
}
