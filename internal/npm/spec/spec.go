// Package spec reads the two descriptions of npm's API as one: npm's own, and ours of
// what it lacks and says otherwise than was seen (specs/npm/, docs/npm.md, "The
// description"). It is for the generator of the route table and for tests: the twin
// itself reads no description.
package spec

import (
	"cmp"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/restdesc"
)

// The origins npm has, as the descriptions name them.
const (
	Registry  = "https://registry.npmjs.org"
	Downloads = "https://api.npmjs.org"
)

// ErrOverlay means ours has an endpoint of npm's under another operationId, or that
// nothing says where one of them comes from.
var ErrOverlay = errors.New("the two descriptions don't go together")

// Operation is an endpoint of npm's. Either description may have it, or both: then what
// ours says of it holds, status by status, and npm's the rest.
type Operation struct {
	Origin, Method, Path, ID string
	// Docs is the address of the page or the source it is known from.
	Docs string
	// RawSlash is whether a package's name may have the slash of its scope as it is.
	RawSlash bool
	// NPM and Ours are what each has of it, or nil.
	NPM, Ours *restdesc.Operation
}

// API is the two descriptions.
type API struct {
	NPM, Ours  *restdesc.Description
	Operations []Operation // by origin, path and method
}

// Load reads npm.json and ours.yaml in a directory, and checks that each is OpenAPI.
func Load(dir string) (*API, error) {
	npm, err := restdesc.Load(filepath.Join(dir, "npm.json"))
	if err != nil {
		return nil, fmt.Errorf("npm.json: %w", err)
	}
	ours, err := restdesc.Load(filepath.Join(dir, "ours.yaml"))
	if err != nil {
		return nil, fmt.Errorf("ours.yaml: %w", err)
	}
	return Join(npm, ours)
}

var param = regexp.MustCompile(`\{[^}]*\}`)

// blank is a path without its parameters' names, which the two don't share.
func blank(path string) string { return param.ReplaceAllString(path, "{}") }

// Join makes one API of the two.
func Join(npm, ours *restdesc.Description) (*API, error) {
	api := &API{NPM: npm, Ours: ours}
	at := map[string]int{}
	for i, op := range npm.Operations {
		o := Operation{Origin: Registry, Method: op.Method, Path: op.Path, ID: op.ID, NPM: &npm.Operations[i]}
		o.Docs = "https://api-docs.npmjs.com/#tag/" + tag(op) + "/operation/" + op.ID
		at[o.Method+" "+o.Origin+blank(o.Path)] = len(api.Operations)
		api.Operations = append(api.Operations, o)
	}
	for i, op := range ours.Operations {
		o := Operation{Origin: origin(ours, op.Path), Method: op.Method, Path: op.Path, ID: op.ID, Ours: &ours.Operations[i], RawSlash: rawSlash(ours, op.Path)}
		o.Docs = api.Source(text(op.Node, "x-from"))
		j, both := at[o.Method+" "+o.Origin+blank(o.Path)]
		switch {
		case both && api.Operations[j].ID != o.ID:
			return nil, fmt.Errorf("%w: %s %s is %s in npm's and %s in ours", ErrOverlay, o.Method, o.Path, api.Operations[j].ID, o.ID)
		case both:
			o.NPM, o.Docs = api.Operations[j].NPM, api.Operations[j].Docs
			api.Operations[j] = o
			continue
		case slices.ContainsFunc(api.Operations, func(p Operation) bool { return p.ID == o.ID }):
			return nil, fmt.Errorf("%w: %s names two endpoints", ErrOverlay, o.ID)
		}
		api.Operations = append(api.Operations, o)
	}
	slices.SortFunc(api.Operations, func(a, b Operation) int {
		return cmp.Or(-strings.Compare(a.Origin, b.Origin), strings.Compare(a.Path, b.Path), strings.Compare(a.Method, b.Method))
	})
	return api, nil
}

// tag is the page's section of an operation of npm's.
func tag(op restdesc.Operation) string {
	tags, _ := op.Node["tags"].([]any)
	if len(tags) == 0 {
		return ""
	}
	return fmt.Sprint(tags[0])
}

func text(n restdesc.Node, key string) string {
	s, _ := n[key].(string)
	return s
}

// PathItem is what a description says of a path for all its methods.
func PathItem(desc *restdesc.Description, path string) restdesc.Node {
	paths, _ := desc.Extension("paths").(restdesc.Node)
	item, _ := paths[path].(restdesc.Node)
	return item
}

// origin is the server a path is on: its own, or the description's.
func origin(desc *restdesc.Description, path string) string {
	servers, ok := PathItem(desc, path)["servers"].([]any)
	if !ok {
		servers, _ = desc.Extension("servers").([]any)
	}
	if len(servers) == 0 {
		return ""
	}
	server, _ := servers[0].(restdesc.Node)
	return text(server, "url")
}

// rawSlash is whether a parameter of a path says that it may have a slash in it.
func rawSlash(desc *restdesc.Description, path string) bool {
	return slices.ContainsFunc(Parameters(desc, path, nil), func(p restdesc.Node) bool { raw, _ := p["x-raw-slash"].(bool); return raw })
}

// Parameters are those of a path and of an operation of it, if one is given.
func Parameters(desc *restdesc.Description, path string, op *restdesc.Operation) []restdesc.Node {
	list, _ := PathItem(desc, path)["parameters"].([]any)
	if op != nil {
		own, _ := op.Node["parameters"].([]any)
		list = slices.Concat(list, own)
	}
	out := make([]restdesc.Node, 0, len(list))
	for _, p := range list {
		n, _ := p.(restdesc.Node)
		out = append(out, desc.Resolve(n))
	}
	return out
}

// Source is the address of a source as x-from has it: letters of x-sources, and where in
// it, after a space or beginning with #. It is "" for letters nobody has.
func (a *API) Source(from string) string {
	sources, _ := a.Ours.Extension("x-sources").(restdesc.Node)
	label, where := from, ""
	if i := strings.IndexAny(from, " #"); i >= 0 {
		label, where = from[:i], strings.TrimPrefix(from[i:], " ")
	}
	base := text(sources, label)
	if base == "" {
		return ""
	}
	return base + where
}

// Response is what an operation answers with a status, and which description says so:
// ours if it has that status, and npm's if not. It is nil if neither has.
func (a *API) Response(op Operation, status string) (*restdesc.Description, restdesc.Node) {
	if op.Ours != nil {
		if r := a.Ours.Response(*op.Ours, status); r != nil {
			return a.Ours, r
		}
	}
	if op.NPM != nil {
		if r := a.NPM.Response(*op.NPM, status); r != nil {
			return a.NPM, r
		}
	}
	return nil, nil
}

// Content is the schema of a response, or of a request's body, in a media type, with
// whether it has that type at all.
func Content(holder restdesc.Node, media string) (restdesc.Node, bool) {
	content, _ := holder["content"].(restdesc.Node)
	of, ok := content[media].(restdesc.Node)
	schema, _ := of["schema"].(restdesc.Node)
	return schema, ok
}

// Find is the operation of an ID.
func (a *API) Find(id string) (Operation, bool) {
	i := slices.IndexFunc(a.Operations, func(op Operation) bool { return op.ID == id })
	if i < 0 {
		return Operation{}, false
	}
	return a.Operations[i], true
}

// Check says how an answer differs from what its operation is described to answer: nothing
// if it fits. The media type is without its parameters, and body is decoded JSON; an
// answer with none has the media type "".
func (a *API) Check(op Operation, status int, media string, body any, see func(component, property string, v any)) []string {
	desc, response := a.Response(op, strconv.Itoa(status))
	if response == nil {
		return []string{fmt.Sprintf("%s: a %d isn't described", op.ID, status)}
	}
	if content, _ := response["content"].(restdesc.Node); media == "" {
		if len(content) > 0 {
			return []string{fmt.Sprintf("%s: a %d has no body, and one is described", op.ID, status)}
		}
		return nil
	}
	schema, ok := Content(response, media)
	if !ok {
		return []string{fmt.Sprintf("%s: a %d isn't described as %s", op.ID, status, media)}
	}
	if text(schema, "format") == "binary" {
		return nil
	}
	return desc.Check(schema, body, see)
}
