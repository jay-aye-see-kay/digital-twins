package graphql

import (
	"context"
	"errors"
	"slices"

	gqlgen "github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// fieldPageInfo is the name of a connection's page-info field.
const fieldPageInfo = "pageInfo"

// maxPage is the most nodes GitHub returns for one `first` or `last`.
const maxPage = 100

// connArgs are the pagination arguments of a connection field.
type connArgs struct {
	first, last   *int
	after, before *string
	// field is the connection's name as GitHub words it in its errors.
	// named says whether the "excessive" and "first and last" errors may
	// name it: they do only when totalCount is selected, and say "on the
	// connection" otherwise. Recorded: with totalCount alone it is named
	// (captures/20261129T034940Z-reads 043 and 045, 20261201T083900Z-limits
	// 057), with nodes alone it isn't (20261202T041348Z-validation 020 and
	// 022). Believed: with both it is named (observed 2026-11-29 on files and
	// repositories, unrecorded), and Repository.collaborators never names
	// itself (observed with totalCount alone, unrecorded). The two other
	// errors name it everywhere.
	field string
	named bool
}

// page validates the arguments as GitHub does and returns the window to read.
//
// Observed 2026-11-29 on Organization.repositories, Organization.
// membersWithRole, User.repositories, User.organizations and Repository.
// collaborators:
//   - first and last together: an error with no type;
//   - below zero: INVALID_PAGINATION; above 100: EXCESSIVE_PAGINATION;
//   - none of the two, when a page of nodes is selected (edges, nodes or
//     pageInfo): MISSING_PAGINATION_BOUNDARIES. totalCount alone needs no page;
//   - a cursor that doesn't decode, or that doesn't suit the ordering:
//     INVALID_CURSOR_ARGUMENTS; an empty or null cursor means none; with no
//     page selected, any cursor is ignored (recorded).
//
// believed: the order those checks run in, as only single faults were tried.
func (a connArgs) page(ctx context.Context) (statedb.PageArgs, error) {
	var p statedb.PageArgs
	named := a.named && selects(ctx, "totalCount")
	if a.first != nil && a.last != nil {
		if named {
			return p, newError(ErrPagination, "", "Passing both `first` and `last` to paginate the `%s` connection is not supported.", a.field)
		}
		return p, newError(ErrPagination, "", "Passing both `first` and `last` to paginate the connection is not supported.")
	}
	for _, arg := range []struct {
		name string
		n    *int
	}{{"first", a.first}, {"last", a.last}} {
		if arg.n == nil {
			continue
		}
		if *arg.n < 0 {
			return p, newError(ErrPagination, typeInvalidPagination, "`%s` on the `%s` connection cannot be less than zero.", arg.name, a.field)
		}
		if *arg.n > maxPage {
			if named {
				return p, newError(ErrPagination, typeExcessivePagination, "Requesting %d records on the `%s` connection exceeds the `%s` limit of %d records.", *arg.n, a.field, arg.name, maxPage)
			}
			return p, newError(ErrPagination, typeExcessivePagination, "Requesting %d records on the connection exceeds the `%s` limit of %d records.", *arg.n, arg.name, maxPage)
		}
	}
	switch {
	case a.first != nil:
		p.Size = *a.first
	case a.last != nil:
		p.Size, p.Backward = *a.last, true
	case selectsPage(ctx):
		return p, newError(ErrPagination, typeMissingPaginationBounds, "You must provide a `first` or `last` value to properly paginate the `%s` connection.", a.field)
	}
	// A cursor only places a page: with no page selected (totalCount alone) GitHub ignores it,
	// even one that isn't a cursor (recorded, captures/20261129T034940Z-reads 046, found by the
	// fidelity replay). No page is read then, but for a timeline's counts of its own.
	if !selectsPage(ctx) {
		if !selects(ctx, "pageCount", "filteredCount") {
			p = statedb.PageArgs{}
		}
		return p, nil
	}
	if a.after != nil {
		p.After = *a.after
	}
	if a.before != nil {
		p.Before = *a.before
	}
	return p, nil
}

// selectsPage is true if the query selects any of the parts of a connection
// that hold a page of its nodes.
func selectsPage(ctx context.Context) bool {
	return selects(ctx, "edges", "nodes", fieldPageInfo)
}

// selects is true if the query selects any of these fields of the field
// being resolved.
func selects(ctx context.Context, fields ...string) bool {
	return slices.ContainsFunc(gqlgen.CollectAllFields(ctx), func(f string) bool { return slices.Contains(fields, f) })
}

// cursorError turns a failed read of a page into GitHub's error for a cursor
// it can't use: its own wording for one that isn't a cursor at all, and
// another for one that is a cursor but not of this ordering (both observed
// 2026-11-29). Any other error is returned as it is.
func cursorError(err error, p statedb.PageArgs) error {
	if !errors.Is(err, statedb.ErrCursor) {
		return err
	}
	for _, c := range []string{p.After, p.Before} {
		if c == "" {
			continue
		}
		if _, derr := statedb.DecodeCursor(c); derr != nil {
			return newError(ErrPagination, typeInvalidCursorArguments, "`%s` does not appear to be a valid cursor.", c)
		}
	}
	return newError(ErrPagination, typeInvalidCursorArguments, "The cursor does not appear to be a valid cursor.")
}

func pageInfo[T any](p statedb.Paged[T]) *model.PageInfo {
	info := &model.PageInfo{HasNextPage: p.HasNext, HasPreviousPage: p.HasPrevious}
	if p.StartCursor != "" {
		info.StartCursor, info.EndCursor = &p.StartCursor, &p.EndCursor
	}
	return info
}

// mapPage converts a page's items and cursors to model nodes and edges.
func mapPage[T, N, E any](p statedb.Paged[T], node func(T) *N, edge func(cursor string, n *N) *E) ([]*N, []*E) {
	nodes := make([]*N, len(p.Items))
	edges := make([]*E, len(p.Items))
	for i, it := range p.Items {
		nodes[i] = node(it)
		edges[i] = edge(p.Cursors[i], nodes[i])
	}
	return nodes, edges
}

// serve reads and builds a connection of the pull request domain.
//
// These connections decode their cursors lazily (observed 2026-11-29 on
// pullRequests, reviews and files): a cursor that can't be read doesn't
// fail the connection, only the parts that need a page, so `totalCount` still
// answers, and `edges` and `nodes` are null with the error at their own path.
// positional says the connection's cursors are positions, whose error has no
// type and a wording of its own. `pageInfo` is non-null, so a query that
// selects it as well gets the whole connection's error instead, on pageInfo
// itself, and nulls the connection (captured: issues-graphql 140).
//
// build makes the connection from a page; with fault set the page holds only
// the total and the connection must leave edges and nodes null.
func serve[T, C any](ctx context.Context, a connArgs, positional bool, read func(statedb.PageArgs) (statedb.Paged[T], error),
	build func(page statedb.Paged[T], fault bool) (*C, error)) (*C, error) {
	p, err := a.page(ctx)
	if err != nil {
		return nil, err
	}
	page, err := read(p)
	if !errors.Is(err, statedb.ErrCursor) {
		if err != nil {
			return nil, err
		}
		return build(page, false)
	}
	fault := cursorFault(err, p, positional)
	total, terr := read(statedb.PageArgs{})
	if terr != nil {
		return nil, terr
	}
	parts := selectedPageParts(ctx)
	switch {
	case len(parts) == 0:
		return build(total, true) // only totalCount: no cursor is read
	case slices.ContainsFunc(parts, func(s selection) bool { return s.name == fieldPageInfo }):
		// pageInfo is non-null, so its error nulls the connection, and
		// GitHub puts it on pageInfo itself (captured: issues-graphql 140,
		// path [repository, issues, pageInfo] at pageInfo's own position).
		i := slices.IndexFunc(parts, func(s selection) bool { return s.name == fieldPageInfo })
		return nil, partError(ctx, fault, parts[i])
	}
	for _, s := range parts {
		gqlgen.AddError(ctx, partError(ctx, fault, s))
	}
	return build(total, true)
}

// cursorFault is the error for a cursor the connection can't read.
func cursorFault(err error, p statedb.PageArgs, positional bool) *gqlerror.Error {
	if !positional {
		var gerr *gqlerror.Error
		if e := cursorError(err, p); errors.As(e, &gerr) {
			return gerr
		}
		return newError(ErrPagination, typeInvalidCursorArguments, "The cursor does not appear to be a valid cursor.")
	}
	for _, c := range []string{p.After, p.Before} {
		if c == "" {
			continue
		}
		if _, derr := statedb.DecodePosition(c); derr != nil {
			return newError(ErrPagination, "", "Invalid input: %q", c)
		}
	}
	return newError(ErrPagination, "", "Invalid input: %q", p.After)
}

// selection is a selected part of a connection, with where it is in the query.
type selection struct {
	name, alias string
	line, col   int
}

// selectedPageParts are the connection's selected edges, nodes and pageInfo,
// in document order.
func selectedPageParts(ctx context.Context) []selection {
	fc := gqlgen.GetFieldContext(ctx)
	var out []selection
	for _, f := range gqlgen.CollectFields(gqlgen.GetOperationContext(ctx), fc.Field.Selections, nil) {
		if f.Name != "edges" && f.Name != "nodes" && f.Name != fieldPageInfo {
			continue
		}
		s := selection{name: f.Name, alias: f.Alias}
		if f.Position != nil {
			s.line, s.col = f.Position.Line, f.Position.Column
		}
		out = append(out, s)
	}
	return out
}

// partError is the error placed on one part of the connection being resolved.
func partError(ctx context.Context, e *gqlerror.Error, s selection) *gqlerror.Error {
	out := *e
	out.Path = append(slices.Clone(gqlgen.GetFieldContext(ctx).Path()), ast.PathName(s.alias))
	if s.line > 0 {
		out.Locations = []gqlerror.Location{{Line: s.line, Column: s.col}}
	}
	return &out
}

// connModel says how the page of a connection becomes the generated
// connection type C: the node and edge types it holds and how they are put
// together. The generated types have no shape in common, so each resolver
// names its own.
type connModel[T, N, E, C any] struct {
	node     func(T) (*N, error)
	edge     func(cursor string, n *N) *E
	assemble func(nodes []*N, edges []*E, total int, info *model.PageInfo) *C
}

// infallible is a node conversion that can't fail, as one that can.
func infallible[T, N any](f func(T) *N) func(T) (*N, error) {
	return func(x T) (*N, error) { return f(x), nil }
}

// serveConn is serve for a connection described by m.
func serveConn[T, N, E, C any](ctx context.Context, a connArgs, positional bool, read func(statedb.PageArgs) (statedb.Paged[T], error), m connModel[T, N, E, C]) (*C, error) {
	return serve(ctx, a, positional, read, func(p statedb.Paged[T], fault bool) (*C, error) {
		if fault {
			return m.assemble(nil, nil, p.Total, pageInfo(p)), nil
		}
		nodes, edges, err := mapPageErr(p, m.node, m.edge)
		if err != nil {
			return nil, err
		}
		return m.assemble(nodes, edges, p.Total, pageInfo(p)), nil
	})
}

// mapPageErr is mapPage for a conversion that can fail.
func mapPageErr[T, N, E any](p statedb.Paged[T], node func(T) (*N, error), edge func(cursor string, n *N) *E) ([]*N, []*E, error) {
	nodes := make([]*N, len(p.Items))
	edges := make([]*E, len(p.Items))
	for i, it := range p.Items {
		n, err := node(it)
		if err != nil {
			return nil, nil, err
		}
		nodes[i], edges[i] = n, edge(p.Cursors[i], n)
	}
	return nodes, edges, nil
}

// genEdge is the shape of every generated edge type: a cursor and a node,
// with gqlgen's tags. The tags are part of the type, so a change to how gqlgen
// writes them fails to compile here rather than at run time.
type genEdge[N any] interface {
	~struct {
		Cursor string `json:"cursor"`
		Node   *N     `json:"node,omitempty"`
	}
}

// genConn is the shape of a generated connection type with nothing but edges,
// nodes, pageInfo and totalCount: most of them.
type genConn[N, E any] interface {
	~struct {
		Edges      []*E            `json:"edges,omitempty"`
		Nodes      []*N            `json:"nodes,omitempty"`
		PageInfo   *model.PageInfo `json:"pageInfo"`
		TotalCount int             `json:"totalCount"`
	}
}

// plainConn is the connModel of a connection of the plain shape (genConn), so
// a resolver names only its edge and connection types:
// plainConn[model.LabelEdge, model.LabelConnection](infallible(labelModel)).
func plainConn[E genEdge[N], C genConn[N, E], T, N any](node func(T) (*N, error)) connModel[T, N, E, C] {
	return connModel[T, N, E, C]{
		node: node,
		edge: func(cursor string, n *N) *E {
			e := E(struct {
				Cursor string `json:"cursor"`
				Node   *N     `json:"node,omitempty"`
			}{cursor, n})
			return &e
		},
		assemble: func(nodes []*N, edges []*E, total int, info *model.PageInfo) *C {
			c := C(struct {
				Edges      []*E            `json:"edges,omitempty"`
				Nodes      []*N            `json:"nodes,omitempty"`
				PageInfo   *model.PageInfo `json:"pageInfo"`
				TotalCount int             `json:"totalCount"`
			}{edges, nodes, info, total})
			return &c
		},
	}
}
