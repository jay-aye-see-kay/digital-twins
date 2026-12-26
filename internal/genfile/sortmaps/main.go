// Command sortmaps makes ogen's JSON encoders deterministic: ogen encodes
// additionalProperties and map types by ranging over Go maps, whose order
// is random, so the same answer could be different bytes (and a different
// ETag) each time. It sorts the keys of both generated map range forms
// and rejects unexpected loop headers for those forms. It runs after ogen
// (the generate.go of each twin's REST server); card 146 found it when the built-in
// GitHub Actions App's permissions put many entries in one map.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"strconv"
)

var (
	errUnsorted = errors.New("a map loop is left unsorted")
	errImport   = errors.New("cannot qualify sortmaps import")
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: sortmaps FILE")
		os.Exit(2)
	}
	if err := run(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "sortmaps:", err)
		os.Exit(1)
	}
}

func run(path string) error {
	src, err := os.ReadFile(path) //nolint:gosec // G304: the generator's own output, named by go:generate
	if err != nil {
		return fmt.Errorf("read: %w", err)
	}
	out, err := rewrite(src)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if bytes.Equal(out, src) {
		return nil
	}
	if err := os.WriteFile(path, out, 0o600); err != nil { //nolint:gosec // G703: the generated file go:generate names, rewritten in place
		return fmt.Errorf("write: %w", err)
	}
	return nil
}

// rewrite checks every candidate before rewriting and leaves files with no
// candidate byte-for-byte unchanged (including its own output).
func rewrite(src []byte) ([]byte, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}
	var loops []*ast.RangeStmt
	for n := range ast.Preorder(file) {
		r, ok := n.(*ast.RangeStmt)
		if !ok || mapTarget(r.X) == nil {
			continue
		}
		if r.Tok != token.DEFINE || !isIdent(r.Key, "k") || !isIdent(r.Value, "elem") {
			return nil, fmt.Errorf("line %d: %w", fset.Position(r.Pos()).Line, errUnsorted)
		}
		loops = append(loops, r)
	}
	if len(loops) == 0 {
		return src, nil
	}
	maps, err := ensureImport(file, "maps")
	if err != nil {
		return nil, err
	}
	slices, err := ensureImport(file, "slices")
	if err != nil {
		return nil, err
	}
	for _, r := range loops {
		sortLoop(r, maps, slices)
	}
	var out bytes.Buffer
	if err := format.Node(&out, fset, file); err != nil {
		return nil, fmt.Errorf("format: %w", err)
	}
	return out.Bytes(), nil
}

// mapTarget recognises the map operands in ogen's JSON templates. Slice
// encoders range over other fields or unwrapped values, not either operand.
func mapTarget(x ast.Expr) ast.Expr {
	switch x := ast.Unparen(x).(type) {
	case *ast.Ident:
		if x.Name == "s" {
			return ast.NewIdent("s")
		}
	case *ast.SelectorExpr:
		if isIdent(ast.Unparen(x.X), "s") && x.Sel.Name == "AdditionalProps" {
			return selector("s", "AdditionalProps")
		}
	}
	return nil
}

func isIdent(x ast.Expr, name string) bool {
	id, ok := x.(*ast.Ident)
	return ok && id.Name == name
}

func sortLoop(r *ast.RangeStmt, maps, slices string) {
	m := mapTarget(r.X)
	keys := &ast.CallExpr{Fun: selector(maps, "Keys"), Args: []ast.Expr{r.X}}
	r.Key = &ast.Ident{NamePos: r.Key.Pos(), Name: "_"}
	r.Value = &ast.Ident{NamePos: r.Value.Pos(), Name: "k"}
	r.X = &ast.CallExpr{Fun: selector(slices, "Sorted"), Args: []ast.Expr{keys}}
	r.Body.List = append([]ast.Stmt{&ast.AssignStmt{
		Lhs: []ast.Expr{ast.NewIdent("elem")}, Tok: token.DEFINE,
		Rhs: []ast.Expr{&ast.IndexExpr{X: m, Index: ast.NewIdent("k")}},
	}}, r.Body.List...)
}

func selector(pkg, name string) *ast.SelectorExpr {
	return &ast.SelectorExpr{X: ast.NewIdent(pkg), Sel: ast.NewIdent(name)}
}

// ensureImport adds just the missing import, or returns its existing name.
func ensureImport(file *ast.File, path string) (string, error) {
	quoted := strconv.Quote(path)
	for _, spec := range file.Imports {
		if spec.Path.Value != quoted && spec.Path.Value != "`"+path+"`" {
			continue
		}
		if spec.Name == nil {
			return path, nil
		}
		if spec.Name.Name == "." || spec.Name.Name == "_" {
			return "", fmt.Errorf("%w: %s %s", errImport, spec.Name.Name, path)
		}
		return spec.Name.Name, nil
	}
	spec := &ast.ImportSpec{Path: &ast.BasicLit{Kind: token.STRING, Value: quoted}}
	for _, decl := range file.Decls {
		if d, ok := decl.(*ast.GenDecl); ok && d.Tok == token.IMPORT && d.Lparen.IsValid() {
			if len(d.Specs) != 0 {
				spec.Path.ValuePos = d.Specs[0].Pos()
			}
			d.Specs = append([]ast.Spec{spec}, d.Specs...)
			return path, nil
		}
	}
	file.Decls = append([]ast.Decl{&ast.GenDecl{
		Tok: token.IMPORT, Lparen: file.Name.End(), Specs: []ast.Spec{spec},
	}}, file.Decls...)
	return path, nil
}
