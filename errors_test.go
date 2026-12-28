package twins

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// TestNoCustomErrorTypes fails on any hand-written type with an Error() string
// method. Generated code (with the standard "Code generated ... DO NOT EDIT."
// header) is skipped.
func TestNoCustomErrorTypes(t *testing.T) {
	t.Parallel()

	// The types allowed to implement the error interface, keyed by
	// "path:Type", each with the reason. Prefer sentinel errors
	// (var ErrX = errors.New(...)) wrapped with %w and checked with
	// errors.Is; err113 enforces that side.
	allowed := map[string]string{
		"internal/engine/refusal/refusal.go:refused":                              "wraps the log's sentinels and carries a domain's reasons across the append boundary, so that an API doesn't judge a write again",
		"internal/eventlog/prdomain/gate.go:requiredCheckError":                   "wraps ErrChecksRequired and carries the blocking message across the append boundary without re-reading changing state",
		"internal/eventlog/prdomain/events_deployment.go:deploymentContextsError": "wraps ErrDeploymentContexts and carries the commit's contexts as the refusal found them, which GitHub's 409 lists, as requiredCheckError does",
		"internal/eventlog/prdomain/update.go:protectedError":                     "wraps ErrBranchProtected and carries what the rule refused the change for, as requiredCheckError does",
	}

	fset := token.NewFileSet()
	walkErr := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != "." && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "testdata" || name == "specs") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		if ast.IsGenerated(file) {
			return nil
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || !isErrorMethod(fn) {
				continue
			}
			key := filepath.ToSlash(path) + ":" + receiverName(fn)
			if _, ok := allowed[key]; ok {
				continue
			}
			t.Errorf("%s: %s implements error; use a sentinel error wrapped with %%w instead, or add it to the allowed list in errors_test.go with a reason",
				fset.Position(fn.Pos()), receiverName(fn))
		}
		return nil
	})
	if walkErr != nil {
		t.Fatal(walkErr)
	}
}

func isErrorMethod(fn *ast.FuncDecl) bool {
	if fn.Name.Name != "Error" || fn.Type.Params.NumFields() != 0 || fn.Type.Results.NumFields() != 1 {
		return false
	}
	ident, ok := fn.Type.Results.List[0].Type.(*ast.Ident)
	return ok && ident.Name == "string"
}

func receiverName(fn *ast.FuncDecl) string {
	expr := fn.Recv.List[0].Type
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.IndexExpr: // generic receiver T[P]
		if id, ok := e.X.(*ast.Ident); ok {
			return id.Name
		}
	case *ast.IndexListExpr: // generic receiver T[P, Q]
		if id, ok := e.X.(*ast.Ident); ok {
			return id.Name
		}
	}
	return "?"
}
