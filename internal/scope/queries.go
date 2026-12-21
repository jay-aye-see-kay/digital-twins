package scope

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// FieldQuery is one field-by-field read of a type: a GraphQL document that
// selects every field of the type a milestone covers, reached through a path
// from the query root to an object the capture's fixtures made. The capture
// script (scripts/capture/issues-fields.sh) sends it as each of Personas; the
// twin answers each in-scope field or says it isn't implemented.
type FieldQuery struct {
	Type     string   `json:"Type"`
	Query    string   `json:"Query"` // a complete document, one operation named FieldsOf<Type>
	Vars     []string `json:"Vars"`  // the variables the document declares (see queryVars)
	Personas []string `json:"Personas"`
	Skipped  []string `json:"Skipped"` // fields left out of the selection, with why
}

// Variables the documents take, and their types.
const stringBang = "String!"

const (
	repositoryType = "Repository"
	bravoPersona   = "bravo"
	charliePersona = "charlie"
)

func queryVars() map[string]string {
	return map[string]string{
		"o": stringBang, "n": stringBang, "num": "Int!", "q": stringBang, "rid": "ID!",
		"sha": "GitObjectID!", "ref": stringBang, "ctx": stringBang,
	}
}

// pathFn wraps a selection in the path from the query root to its object.
type pathFn func(sel string) string

func repoPath(sel string) string {
	return "repository(owner: $o, name: $n) { " + sel + " }"
}

func issuePath(sel string) string {
	return repoPath("issue(number: $num) { " + sel + " }")
}

func orgPath(sel string) string { return "organization(login: $o) { " + sel + " }" }

// connectionPaths are the paths to each connection type's object, keyed by
// the connection's name; its Edge type takes the same path and `edges`.
func connectionPaths() map[string]pathFn {
	return map[string]pathFn{
		"IssueConnection":              func(s string) string { return repoPath("issues(first: 1) { " + s + " }") },
		"IssueCommentConnection":       func(s string) string { return issuePath("comments(first: 1) { " + s + " }") },
		"AssigneeConnection":           func(s string) string { return issuePath("assignees(first: 1) { " + s + " }") },
		"LabelConnection":              func(s string) string { return repoPath("labels(first: 1) { " + s + " }") },
		"MilestoneConnection":          func(s string) string { return repoPath("milestones(first: 1) { " + s + " }") },
		"IssueTypeConnection":          func(s string) string { return orgPath("issueTypes(first: 1) { " + s + " }") },
		"PinnedIssueConnection":        func(s string) string { return repoPath("pinnedIssues(first: 1) { " + s + " }") },
		"ReactionConnection":           func(s string) string { return issuePath("reactions(first: 1) { " + s + " }") },
		"ReactorConnection":            func(s string) string { return issuePath("reactionGroups { reactors(first: 1) { " + s + " } }") },
		"SearchResultItemConnection":   func(s string) string { return "search(type: ISSUE, query: $q, first: 1) { " + s + " }" },
		"IssueTimelineItemsConnection": func(s string) string { return issuePath("timelineItems(first: 1) { " + s + " }") },
		"UserContentEditConnection":    func(s string) string { return issuePath("userContentEdits(first: 1) { " + s + " }") },
		"IssueTimelineConnection":      func(s string) string { return issuePath("timeline(first: 1) { " + s + " }") },
	}
}

// typePaths are the paths to a type's object that no connection gives.
func typePaths() map[string]pathFn {
	return map[string]pathFn{
		"Query":                    func(s string) string { return s },
		repositoryType:             repoPath,
		"Organization":             orgPath,
		"User":                     func(s string) string { return `user(login: "ghtwin-bravo") { ` + s + ` }` },
		"Issue":                    issuePath,
		"IssueComment":             func(s string) string { return issuePath("comments(first: 1) { nodes { " + s + " } }") },
		"Label":                    func(s string) string { return repoPath("labels(first: 1) { nodes { " + s + " } }") },
		"Milestone":                func(s string) string { return repoPath("milestones(first: 1) { nodes { " + s + " } }") },
		"IssueType":                func(s string) string { return orgPath("issueTypes(first: 1) { nodes { " + s + " } }") },
		"PinnedIssue":              func(s string) string { return repoPath("pinnedIssues(first: 1) { nodes { " + s + " } }") },
		"PinnedIssueComment":       func(s string) string { return issuePath("pinnedIssueComment { " + s + " }") },
		"Reaction":                 func(s string) string { return issuePath("reactions(first: 1) { nodes { " + s + " } }") },
		"ReactionGroup":            func(s string) string { return issuePath("reactionGroups { " + s + " }") },
		"SubIssuesSummary":         func(s string) string { return issuePath("subIssuesSummary { " + s + " }") },
		"IssueDependenciesSummary": func(s string) string { return issuePath("issueDependenciesSummary { " + s + " }") },
		"UserContentEdit":          func(s string) string { return issuePath("userContentEdits(first: 1) { nodes { " + s + " } }") },
	}
}

// requiredArgs are the values for the arguments a field can't go without,
// keyed "Type.field.arg"; a pagination argument is always first: 2.
func requiredArgs() map[string]string {
	return map[string]string{
		"Repository.issue.number":              "$num",
		"Repository.issueOrPullRequest.number": "$num",
		"Repository.label.name":                `"bug"`,
		"Repository.milestone.number":          "1",
		"Repository.issueType.name":            `"Bug"`,
		"Query.search.query":                   "$q",
		"Query.search.type":                    "ISSUE",
		"IssueType.issues.repositoryId":        "$rid",
		"Status.context.name":                  "$ctx",
	}
}

// eventItemType is the IssueTimelineItemsItemType value of a timeline event
// type: its name in upper snake case ("LabeledEvent" is LABELED_EVENT).
func eventItemType(name string) string {
	var b strings.Builder
	for i, r := range name {
		if i > 0 && r >= 'A' && r <= 'Z' {
			b.WriteByte('_')
		}
		b.WriteRune(r)
	}
	return strings.ToUpper(b.String())
}

// FieldQueries makes one FieldQuery per type the milestone covers whose
// objects a read can reach (the mutations' payloads are read by the mutation
// steps, and Mutation is not read), from root, the repository's root. The
// document for a type selects each of its in-scope fields: scalars and enums
// as they are, anything else as a bare __typename (its own type has its own
// document), a connection as its totalCount where it has one. Types no path
// reaches are returned apart, with why.
func FieldQueries(root string, milestone int) (queries []FieldQuery, unreached []string, err error) {
	defs, err := schemaDefs(root)
	if err != nil {
		return nil, nil, err
	}
	fields, err := LoadFields(root)
	if err != nil {
		return nil, nil, err
	}
	byType := map[string][]string{}
	for _, f := range fields {
		if f.Milestone != milestone || f.Status != In {
			continue
		}
		typ, name, _ := strings.Cut(f.Coord, ".")
		if typ == "Mutation" || strings.HasSuffix(typ, "Payload") {
			continue
		}
		byType[typ] = append(byType[typ], name)
	}
	types := make([]string, 0, len(byType))
	for t := range byType {
		types = append(types, t)
	}
	sort.Strings(types)
	for _, typ := range types {
		wrap := pathFor(typ, defs["IssueTimelineItemsItemType"])
		if milestone == 5 {
			wrap = checkPathFor(typ)
		}
		if wrap == nil {
			unreached = append(unreached, typ)
			continue
		}
		q, ok := typeQuery(defs, typ, byType[typ], wrap)
		if !ok {
			unreached = append(unreached, typ+" (no field to select)")
			continue
		}
		if milestone == 5 {
			q.Personas = []string{"alpha", bravoPersona, charliePersona, "reader-app"}
		}
		queries = append(queries, q)
	}
	return queries, unreached, nil
}

// schemaDefs parses GitHub's pinned schema under root into its definitions.
func schemaDefs(root string) (map[string]*ast.Definition, error) {
	raw, err := os.ReadFile(filepath.Join(root, "specs", "github", "schema.docs.graphql")) //nolint:gosec // G304: the pinned spec
	if err != nil {
		return nil, fmt.Errorf("scope: %w", err)
	}
	doc, perr := parser.ParseSchema(&ast.Source{Name: "schema.docs.graphql", Input: string(raw)})
	if perr != nil {
		return nil, fmt.Errorf("scope: %w", perr)
	}
	defs := map[string]*ast.Definition{}
	for _, d := range doc.Definitions {
		defs[d.Name] = d
	}
	return defs, nil
}

// typeQuery makes the document for one type, or false if no field can be selected.
func typeQuery(defs map[string]*ast.Definition, typ string, names []string, wrap pathFn) (FieldQuery, bool) {
	var sel, skipped []string
	for _, name := range names {
		fd := defs[typ].Fields.ForName(name)
		if fd == nil {
			skipped = append(skipped, name+": not a field")
			continue
		}
		s, why := selectField(defs, typ, fd)
		if why != "" {
			skipped = append(skipped, name+": "+why)
			continue
		}
		sel = append(sel, s)
	}
	if len(sel) == 0 {
		return FieldQuery{}, false
	}
	body := wrap(strings.Join(sel, " "))
	vars := usedVars(body)
	decl := ""
	if len(vars) > 0 {
		parts := make([]string, len(vars))
		for i, v := range vars {
			parts[i] = "$" + v + ": " + queryVars()[v]
		}
		decl = "(" + strings.Join(parts, ", ") + ")"
	}
	return FieldQuery{
		Type:     typ,
		Query:    "query FieldsOf" + typ + decl + " { " + body + " }",
		Vars:     vars,
		Personas: personasFor(typ),
		Skipped:  skipped,
	}, true
}

func usedVars(body string) []string {
	var out []string
	for _, v := range []string{"o", "n", "num", "q", "rid", "sha", "ref", "ctx"} {
		if strings.Contains(body, "$"+v+")") || strings.Contains(body, "$"+v+",") || strings.Contains(body, "$"+v+" ") {
			out = append(out, v)
		}
	}
	return out
}

// personasFor says who reads a type: the types whose fields depend on the
// viewer by all of them, the rest as the owner, a collaborator and the
// flagged non-member. alpha and reader-app are left out by the script when
// they can't be used.
func personasFor(typ string) []string {
	switch typ {
	case "Issue", "IssueComment", repositoryType, "Label", "Milestone", "Reaction", "PinnedIssue", "PinnedIssueComment", "Organization", "User":
		return []string{"admin", bravoPersona, charliePersona, "alpha", "reader-app"}
	}
	return []string{"admin", bravoPersona, charliePersona}
}

// pathFor is the path to a type's objects, or nil if no read of the
// fixtures reaches one.
func pathFor(typ string, enum *ast.Definition) pathFn {
	if p, ok := typePaths()[typ]; ok {
		return p
	}
	if p, ok := connectionPaths()[typ]; ok {
		return p
	}
	if base, ok := strings.CutSuffix(typ, "Edge"); ok {
		if p, ok := connectionPaths()[base+"Connection"]; ok {
			return func(s string) string { return p("edges { " + s + " }") }
		}
		if typ == "IssueTimelineItemEdge" {
			return func(s string) string { return connectionPaths()["IssueTimelineConnection"]("edges { " + s + " }") }
		}
	}
	if before, ok := strings.CutSuffix(typ, "Edge"); ok {
		if base := before + "Connection"; connectionPaths()[base] != nil {
			return func(s string) string { return connectionPaths()[base]("edges { " + s + " }") }
		}
	}
	// a timeline event: the issue's timeline items of its kind
	if strings.HasSuffix(typ, "Event") && enum != nil {
		kind := eventItemType(typ)
		if enum.EnumValues.ForName(kind) != nil {
			return func(s string) string {
				return issuePath("timelineItems(first: 2, itemTypes: [" + kind + "]) { nodes { ... on " + typ + " { " + s + " } } }")
			}
		}
	}
	return nil
}

// selectField is the selection of one field, or why it can't be selected.
func selectField(defs map[string]*ast.Definition, typ string, fd *ast.FieldDefinition) (sel, why string) {
	var args []string
	for _, a := range fd.Arguments {
		switch {
		case a.Name == "first" && isConnection(defs, fd):
			args = append(args, "first: 2")
		case a.Type.NonNull && a.DefaultValue == nil:
			v, ok := requiredArgs()[typ+"."+fd.Name+"."+a.Name]
			if !ok {
				return "", "needs " + a.Name + ", no value known"
			}
			args = append(args, a.Name+": "+v)
		}
	}
	slices.Sort(args)
	head := fd.Name
	if len(args) > 0 {
		head += "(" + strings.Join(args, ", ") + ")"
	}
	rd := defs[fd.Type.Name()]
	if rd == nil || rd.Kind == ast.Scalar || rd.Kind == ast.Enum {
		return head, ""
	}
	if rd.Fields.ForName("totalCount") != nil {
		return head + " { totalCount }", ""
	}
	return head + " { __typename }", ""
}

// isConnection says a field returns a connection: its type has nodes or edges.
func isConnection(defs map[string]*ast.Definition, fd *ast.FieldDefinition) bool {
	rd := defs[fd.Type.Name()]
	return rd != nil && (rd.Fields.ForName("nodes") != nil || rd.Fields.ForName("edges") != nil)
}
