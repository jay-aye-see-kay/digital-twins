package agreement

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest"
)

// The write operations the suite's clients sent through the APIs, by the
// operations table's ID, a REST operationId or Mutation.<field>: a write is
// exempt from the coverage lists (coverage_test.go) because some writes test
// (writes_<domain>_test.go) sends it, and this is how the package checks that
// one does (Main's after-run check, main_test.go).
var sentWrites = struct {
	sync.Mutex
	ops map[string]bool
}{ops: map[string]bool{}}

// noteWrite records the write operation a request is, if it is one.
func noteWrite(method, path, body string) {
	if method == http.MethodGet || method == http.MethodHead || strings.HasPrefix(path, "/__control") {
		return
	}
	path, _, _ = strings.Cut(path, "?")
	var ops []string
	if path == "/graphql" {
		ops = mutationFields(body)
	} else if id, ok := rest.OperationID(method, path); ok {
		ops = []string{id}
	}
	sentWrites.Lock()
	defer sentWrites.Unlock()
	for _, op := range ops {
		sentWrites.ops[op] = true
	}
}

// mutationFields are the root fields of a GraphQL request's mutations, as
// Mutation.<field>; none for a query, or a body that doesn't parse.
func mutationFields(body string) []string {
	var req struct {
		Query string `json:"query"`
	}
	if json.Unmarshal([]byte(body), &req) != nil {
		return nil
	}
	doc, err := parser.ParseQuery(&ast.Source{Input: req.Query})
	if err != nil {
		return nil
	}
	var out []string
	for _, op := range doc.Operations {
		if op.Operation != ast.Mutation {
			continue
		}
		for _, sel := range op.SelectionSet {
			if f, ok := sel.(*ast.Field); ok {
				out = append(out, "Mutation."+f.Name)
			}
		}
	}
	return out
}

// SentWrites are the write operations the package's clients sent, sorted.
func SentWrites() []string {
	sentWrites.Lock()
	defer sentWrites.Unlock()
	out := make([]string, 0, len(sentWrites.ops))
	for op := range sentWrites.ops {
		out = append(out, op)
	}
	slices.Sort(out)
	return out
}
