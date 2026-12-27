package catalogue

import (
	"fmt"
	"go/ast"
	"go/doc"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const module = "github.com/jay-aye-see-kay/digital-twins/"

// asides are what a comment says of the work and of the evidence, in brackets, which a reader
// of the catalogue has no use for: the source has it.
var asides = regexp.MustCompile(`\s*\([^()]*\b(?:cards? \d|captured|believed|observed)[^()]*\)`)

// source is what the Go files say of a payload's types: their comments, and the values that
// a type of text has.
type source struct {
	root     string
	packages map[string]*goPackage
}

type goPackage struct {
	docs, files map[string]string   // by a type's name
	values      map[string][]string // by a type's name, in order
}

func newSource(root string) *source { return &source{root: root, packages: map[string]*goPackage{}} }

func name(typ reflect.Type) string {
	n, _, _ := strings.Cut(typ.Name(), "[") // a generic type's
	return n
}

// says is the first sentence of a type's comment, without the type's own name, and the file
// that has it.
func (s *source) says(typ reflect.Type) (is, file string, err error) {
	p, err := s.in(typ.PkgPath())
	if err != nil {
		return "", "", err
	}
	text := asides.ReplaceAllString(new(doc.Package).Synopsis(p.docs[name(typ)]), "")
	text = strings.TrimPrefix(text, name(typ)+" ")
	for _, verb := range []string{"is ", "are ", "means "} {
		text = strings.TrimPrefix(text, verb)
	}
	if text == "" {
		return "", "", fmt.Errorf("%w: %s has no comment that says what it is", ErrCatalogue, typ)
	}
	first, size := utf8.DecodeRuneInString(text)
	text = string(unicode.ToUpper(first)) + text[size:]
	return strings.TrimRight(text, ".:;,") + ".", p.files[name(typ)], nil
}

// values are the constants of a type of text, quoted, or none.
func (s *source) values(typ reflect.Type) []string {
	if !strings.HasPrefix(typ.PkgPath(), module) {
		return nil
	}
	p, err := s.in(typ.PkgPath())
	if err != nil {
		return nil
	}
	return p.values[name(typ)]
}

func (s *source) in(importPath string) (*goPackage, error) {
	if p, ok := s.packages[importPath]; ok {
		return p, nil
	}
	dir := strings.TrimPrefix(importPath, module)
	entries, err := os.ReadDir(filepath.Join(s.root, dir))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrCatalogue, err)
	}
	p := &goPackage{docs: map[string]string{}, files: map[string]string{}, values: map[string][]string{}}
	files := token.NewFileSet()
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(files, filepath.Join(s.root, dir, e.Name()), nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrCatalogue, err)
		}
		p.read(f, path.Join(dir, e.Name()))
	}
	s.packages[importPath] = p
	return p, nil
}

func (p *goPackage) read(f *ast.File, file string) {
	for _, decl := range f.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gen.Specs {
			switch spec := spec.(type) {
			case *ast.TypeSpec:
				comment := spec.Doc
				if comment == nil && len(gen.Specs) == 1 {
					comment = gen.Doc
				}
				p.docs[spec.Name.Name], p.files[spec.Name.Name] = comment.Text(), file
			case *ast.ValueSpec:
				of, named := spec.Type.(*ast.Ident)
				if gen.Tok != token.CONST || !named {
					continue
				}
				for _, v := range spec.Values {
					if text, ok := v.(*ast.BasicLit); ok && text.Kind == token.STRING && text.Value != `""` {
						p.values[of.Name] = append(p.values[of.Name], "`"+text.Value+"`")
					}
				}
			}
		}
	}
}
