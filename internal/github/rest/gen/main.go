// Command gen prepares GitHub's REST description for the twin. Run it through
// `go generate ./internal/github/rest/...` (or `mise run gen`), not directly.
//
// It writes two files:
//
//   - the route table (routes_gen.go): every operation in GitHub's REST API, so
//     the twin answers each one GitHub has with "not implemented" until it is
//     built, and anything else with GitHub's 404;
//   - the trimmed description (openapi.json) that ogen generates the server
//     from: only the operations in the operations table (optable), the components they
//     reach, with each schema in fields.txt cut down to the fields the twin
//     serves (so a field it doesn't model can't be zero-filled), and query
//     parameters loosened to plain strings, because GitHub ignores malformed
//     query values rather than rejecting them.
//
// It writes a file only when its content changes (internal/genfile), so a
// regeneration with nothing changed leaves every modification time alone.
//
// See docs/rest-codegen.md.
package main

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/genfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/optable"
)

var (
	ErrVersionsDiffer   = errors.New("the REST API versions have different operations")
	ErrUnknownOperation = errors.New("operation is not in GitHub's REST description")
	ErrDuplicate        = errors.New("schema listed twice")
	ErrBadRef           = errors.New("unsupported $ref")
	ErrUnknownField     = errors.New("field is not in GitHub's schema")
	ErrUnlisted         = errors.New("schema reached by a served response is not in fields.txt")
	ErrBadFieldsLine    = errors.New("fields.txt line is not `schema: a b c`")
	ErrNullableRef      = errors.New("only a scalar or a $ref property can be marked nullable")
	ErrMediaBranches    = errors.New("a response's anyOf isn't the default representation and the star media type's")
)

// versions are the REST API versions whose descriptions are pinned in
// specs/github. The first is the default, and the trimmed description is
// generated from it.
func versions() []string { return []string{"2022-11-28", "2026-03-10"} }

// methods in the order the route table lists them.
func methods() []string { return []string{"get", "head", "post", "put", "patch", "delete"} }

type route struct {
	method, path, id, docs string
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
}

func run() error {
	specs := flag.String("specs", "../../../specs/github", "directory holding the pinned REST descriptions")
	specOut := flag.String("spec", "openapi.json", "trimmed description to write")
	routesOut := flag.String("routes", "routes_gen.go", "route table to write")
	fieldsFile := flag.String("fields", "fields.txt", "schemas and the fields the twin serves")
	omittedOut := flag.String("omitted", "omitted_gen.go", "table of the fields the twin omits, to write")
	overlayFile := flag.String("overlay", "overlay.txt", "properties GitHub sends that its description lacks")
	flag.Parse()

	docs, err := loadOverlaid(*specs, *overlayFile)
	if err != nil {
		return err
	}

	routes, err := routesOf(docs[0])
	if err != nil {
		return err
	}
	if err := checkSameOperationsAcross(docs, routes); err != nil {
		return err
	}

	ids, err := implemented(routes)
	if err != nil {
		return err
	}
	fields, err := readFields(*fieldsFile)
	if err != nil {
		return err
	}
	if err := writeOmitted(*omittedOut, docs, routes, ids, fields); err != nil {
		return err
	}
	trimmed, err := trim(docs[0], docs[1:], routes, ids, fields)
	if err != nil {
		return err
	}
	spec, err := marshalIndent(trimmed)
	if err != nil {
		return err
	}
	if _, err := genfile.Write(*specOut, spec, 0o600); err != nil {
		return err //nolint:wrapcheck // genfile names the file
	}
	table, err := routeTable(routes, ids)
	if err != nil {
		return err
	}
	if _, err := genfile.Write(*routesOut, table, 0o600); err != nil {
		return err //nolint:wrapcheck // genfile names the file
	}
	return nil
}

// loadOverlaid reads every version's pinned description and adds the
// overlay's properties to each.
func loadOverlaid(specs, overlay string) ([]*object, error) {
	docs, err := loadAll(specs)
	if err != nil {
		return nil, err
	}
	adds, err := readOverlay(overlay)
	if err != nil {
		return nil, err
	}
	if err := applyOverlay(docs, adds); err != nil {
		return nil, err
	}
	return docs, nil
}

// loadAll reads the pinned description of every version, in versions() order.
func loadAll(specs string) ([]*object, error) {
	docs := make([]*object, len(versions()))
	for i, v := range versions() {
		doc, err := load(filepath.Join(specs, "api.github.com."+v+".json"))
		if err != nil {
			return nil, fmt.Errorf("%w (run specs/github/refresh.sh to fetch the pinned descriptions)", err)
		}
		docs[i] = doc
	}
	return docs, nil
}

// checkSameOperationsAcross fails if a later version has other operations than
// the first, whose routes are given.
func checkSameOperationsAcross(docs []*object, routes []route) error {
	for i, doc := range docs[1:] {
		other, err := routesOf(doc)
		if err != nil {
			return err
		}
		if !sameOperations(routes, other) {
			return fmt.Errorf("%w: %s and %s; route versions separately", ErrVersionsDiffer, versions()[0], versions()[i+1])
		}
	}
	return nil
}

// writeOmitted writes the table of omitted fields. It reads the descriptions
// before trim cuts the first one down.
func writeOmitted(path string, docs []*object, routes []route, ids []string, fields []fieldSet) error {
	omit, err := omitted(docs, routes, ids, fields)
	if err != nil {
		return err
	}
	table, err := omittedTable(omit)
	if err != nil {
		return err
	}
	if _, err := genfile.Write(path, table, 0o600); err != nil {
		return err //nolint:wrapcheck // genfile names the file
	}
	return nil
}

func load(path string) (*object, error) {
	f, err := os.Open(path) //nolint:gosec // G304: the path is a generator flag, not user input
	if err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}
	defer func() { _ = f.Close() }()
	doc, err := decodeObject(bufio.NewReader(f))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return doc, nil
}

// routesOf lists every operation, sorted by path then method.
func routesOf(doc *object) ([]route, error) {
	paths, err := doc.child("paths")
	if err != nil {
		return nil, err
	}
	keys := slices.Clone(paths.keys)
	slices.Sort(keys)
	var routes []route
	for _, p := range keys {
		item, err := paths.child(p)
		if err != nil {
			return nil, err
		}
		for _, m := range methods() {
			op, err := item.child(m)
			if errors.Is(err, ErrMissingKey) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", m, p, err)
			}
			r := route{method: strings.ToUpper(m), path: p, id: op.str("operationId")}
			if ext, err := op.child("externalDocs"); err == nil {
				r.docs = ext.str("url")
			}
			routes = append(routes, r)
		}
	}
	return routes, nil
}

func sameOperations(a, b []route) bool {
	return slices.EqualFunc(a, b, func(x, y route) bool {
		return x.method == y.method && x.path == y.path && x.id == y.id
	})
}

// implemented is the IDs of the operations to generate a server for: the REST
// rows of the operations table, checked against GitHub's operations.
func implemented(routes []route) ([]string, error) {
	table, err := optable.Load()
	if err != nil {
		return nil, err //nolint:wrapcheck // optable names the table and the row
	}
	methods := map[string]string{}
	for _, r := range routes {
		methods[r.id] = r.method
	}
	if err := table.CheckOperations(methods); err != nil {
		return nil, err //nolint:wrapcheck // as above
	}
	return table.REST(), nil
}

// fieldSet is a schema's served properties, in the order fields.txt lists them
// (which isn't used: the schema keeps GitHub's order).
type fieldSet struct {
	// schema is a component schema's name, or a path into one to an inline
	// object ("pull-request.head", "commit.commit.tree"): each step is a
	// property, and an array's items are stepped into.
	schema string
	names  []string
	// nullable are the names marked `name?`: GitHub sends null where its
	// description says the value can't be (observed), so the trimmed
	// description allows it.
	nullable []string
}

// readFields reads fields.txt: one `schema: a b c` per line, where schema may
// be a dotted path to an inline object and a name may end in `?` (nullable);
// blank lines and # comments are ignored.
func readFields(path string) ([]fieldSet, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: the path is a generator flag, not user input
	if err != nil {
		return nil, fmt.Errorf("read: %w", err)
	}
	var out []fieldSet
	for n, line := range strings.Split(string(data), "\n") {
		line, _, _ = strings.Cut(line, "#")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		schema, rest, ok := strings.Cut(line, ":")
		names := strings.Fields(rest)
		if !ok || strings.TrimSpace(schema) == "" || len(names) == 0 {
			return nil, fmt.Errorf("%w: line %d", ErrBadFieldsLine, n+1)
		}
		schema = strings.TrimSpace(schema)
		if slices.ContainsFunc(out, func(f fieldSet) bool { return f.schema == schema }) {
			return nil, fmt.Errorf("%w: %s listed twice", ErrDuplicate, schema)
		}
		f := fieldSet{schema: schema}
		for _, name := range names {
			if n, ok := strings.CutSuffix(name, "?"); ok {
				f.nullable = append(f.nullable, n)
				name = n
			}
			f.names = append(f.names, name)
		}
		out = append(out, f)
	}
	return out, nil
}

func routeTable(routes []route, generated []string) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString("// Code generated by internal/github/rest/gen from GitHub's REST descriptions; DO NOT EDIT.\n\n")
	b.WriteString("package rest\n\n")
	fmt.Fprintf(&b, "// operations is every operation in GitHub's REST API, the same in versions %s.\n", strings.Join(versions(), " and "))
	// The comment below names the list the operations table replaced (card 159): the
	// table kept the generated code byte for byte.
	b.WriteString("// generated marks the ones ogen serves (operations.txt); the rest answer \"not implemented\".\n")
	b.WriteString("var operations = []operation{\n")
	for _, r := range routes {
		fmt.Fprintf(&b, "\t{method: %q, path: %q, id: %q, docs: %q, generated: %t},\n",
			r.method, r.path, r.id, r.docs, slices.Contains(generated, r.id))
	}
	b.WriteString("}\n")
	out, err := format.Source(b.Bytes())
	if err != nil {
		return nil, fmt.Errorf("format: %w", err)
	}
	return out, nil
}
