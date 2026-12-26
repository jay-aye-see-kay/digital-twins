// Package restdesc reads the description of a service's REST API that a twin's
// generators are given, in OpenAPI, and checks bodies against it. A description of our
// own says beside each operation and field where it is documented (x-page), or why it is
// there though nothing documents it (x-believed); what else it says, such as the scopes
// an operation asks for (x-scopes), is for the services that have it: npm's has names of its own (docs/npm.md). A twin itself
// doesn't read its description.
package restdesc

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/go-faster/yaml"
	"github.com/ogen-go/ogen"
	"github.com/ogen-go/ogen/openapi/parser"
)

var (
	// ErrInvalid means the description isn't OpenAPI.
	ErrInvalid = errors.New("the description is not valid OpenAPI")
	// ErrShape means a part of it isn't what this package reads.
	ErrShape = errors.New("the description has an unexpected shape")
	// ErrDuplicate means two operations share an operationId, or a route.
	ErrDuplicate = errors.New("described twice")
)

// Node is an object of the description.
type Node = map[string]any

// Operation is an endpoint of the API.
type Operation struct {
	Method, Path, ID string
	Page             string // where it is documented (x-page)
	Believed         string // why it is here though no page documents it, if so (x-believed)
	Scopes           []string
	HasScopes        bool // whether the page says which scopes it asks for
	Node             Node
}

// Description is the whole of it.
type Description struct {
	root       Node
	Operations []Operation // by path, then in the order of methods
}

// methods is the order the route table lists them in.
func methods() []string { return []string{"get", "head", "post", "put", "patch", "delete"} }

// Load reads a description and checks that it is valid OpenAPI, as ogen reads it.
func Load(file string) (*Description, error) {
	data, err := os.ReadFile(file) //nolint:gosec // G304: the path is a generator's flag or a test's constant
	if err != nil {
		return nil, fmt.Errorf("read: %w", err)
	}
	return Parse(data)
}

// Parse is Load of a description's bytes.
func Parse(data []byte) (*Description, error) {
	spec, err := ogen.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if _, err := parser.Parse(spec, parser.Settings{}); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	d := &Description{}
	if err := yaml.Unmarshal(data, &d.root); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return d, d.readOperations()
}

func (d *Description) readOperations() error {
	paths, ok := d.root["paths"].(Node)
	if !ok {
		return fmt.Errorf("%w: no paths", ErrShape)
	}
	ids, routes := map[string]bool{}, map[string]bool{}
	for _, p := range sortedKeys(paths) {
		item, ok := paths[p].(Node)
		if !ok {
			return fmt.Errorf("%w: %s", ErrShape, p)
		}
		for _, m := range methods() {
			node, ok := item[m].(Node)
			if !ok {
				continue
			}
			op := operationOf(strings.ToUpper(m), p, node)
			if route := m + " " + Blank(p); ids[op.ID] || routes[route] || op.ID == "" {
				return fmt.Errorf("%w: %s %s (operationId %q)", ErrDuplicate, op.Method, p, op.ID)
			}
			ids[op.ID], routes[m+" "+Blank(p)] = true, true
			d.Operations = append(d.Operations, op)
		}
	}
	return nil
}

func operationOf(method, path string, node Node) Operation {
	op := Operation{Method: method, Path: path, ID: str(node, "operationId"), Page: str(node, "x-page"), Believed: str(node, "x-believed"), Node: node}
	_, op.HasScopes = node["x-scopes"]
	op.Scopes = texts(node["x-scopes"])
	return op
}

// texts is a list of strings, or nothing.
func texts(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, s := range list {
		out = append(out, fmt.Sprint(s))
	}
	return out
}

// Blank is a path template without its parameters' names, which the pages
// don't always write the same way: /v2/organizations/{}.
func Blank(path string) string {
	segs := strings.Split(path, "/")
	for i, s := range segs {
		if strings.HasPrefix(s, "{") {
			segs[i] = "{}"
		}
	}
	return strings.Join(segs, "/")
}

// Extension is what the description says as a whole under a name such as
// x-every-response, or nil.
func (d *Description) Extension(name string) any { return d.root[name] }

// Schemas is the component schemas, by name.
func (d *Description) Schemas() Node {
	components, _ := d.root["components"].(Node)
	schemas, _ := components["schemas"].(Node)
	return schemas
}

// Query is the names of an operation's query parameters: branch, branch[], and
// meta_data[*] for one that takes any key.
func (d *Description) Query(op Operation) []string {
	list, _ := op.Node["parameters"].([]any)
	var names []string
	for _, p := range list {
		n, _ := p.(Node)
		n = d.Resolve(n)
		if str(n, "in") != "query" {
			continue
		}
		name := str(n, "name")
		if str(n, "style") == "deepObject" {
			name += "[*]"
		}
		names = append(names, name)
	}
	return names
}

// Response is what an operation answers with a status, or nil.
func (d *Description) Response(op Operation, status string) Node {
	responses, _ := op.Node["responses"].(Node)
	response, _ := responses[status].(Node)
	return d.Resolve(response)
}

// Resolve follows an object's $ref into the components, if it is one.
func (d *Description) Resolve(n Node) Node {
	ref, ok := strings.CutPrefix(str(n, "$ref"), "#/components/")
	if !ok {
		return n
	}
	kind, name, _ := strings.Cut(ref, "/")
	return d.Components(kind, name)
}

// Components is a component by its kind and name: headers, Link.
func (d *Description) Components(kind, name string) Node {
	components, _ := d.root["components"].(Node)
	all, _ := components[kind].(Node)
	n, _ := all[name].(Node)
	return n
}

// Component is a schema with its $ref followed, or the one that an allOf wraps to give
// it siblings, and the name of the component it is, or "".
func (d *Description) Component(schema Node) (name string, resolved Node) {
	name, resolved, _ = (&checker{schemas: d.Schemas()}).resolve("", schema)
	return name, resolved
}

// Answer is the schema of an operation's JSON answer with a status, or nil if
// the description has none.
func (d *Description) Answer(op Operation, status string) Node {
	return jsonSchema(d.Response(op, status))
}

// Messages is the error bodies the pages quote for a status (x-messages).
func (d *Description) Messages(op Operation, status string) []string {
	return texts(d.Response(op, status)["x-messages"])
}

// Statuses is the statuses an operation answers with, in order.
func (op Operation) Statuses() []string {
	responses, _ := op.Node["responses"].(Node)
	return sortedKeys(responses)
}

// Public says whether an operation needs no token.
func (op Operation) Public() bool {
	security, ok := op.Node["security"].([]any)
	return ok && len(security) == 0
}

// Uncounted says whether a request to an operation counts against no rate limit.
func (op Operation) Uncounted() bool {
	uncounted, _ := op.Node["x-uncounted"].(bool)
	return uncounted
}

// Body is the schema of the JSON an operation takes, or nil.
func (op Operation) Body() Node {
	body, _ := op.Node["requestBody"].(Node)
	return jsonSchema(body)
}

func jsonSchema(holder Node) Node {
	content, _ := holder["content"].(Node)
	media, _ := content["application/json"].(Node)
	schema, _ := media["schema"].(Node)
	return schema
}

func str(n Node, key string) string {
	s, _ := n[key].(string)
	return s
}

func sortedKeys(n Node) []string {
	keys := make([]string, 0, len(n))
	for k := range n {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
