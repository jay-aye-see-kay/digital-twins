// Package optable is the one table of the operations the twin serves: a row
// per REST operation and per GraphQL mutation, in a file per domain. To
// implement an operation, add its row; to implement a mutation, add its row
// and its line in graphql/fields.txt, which decides which fields are served.
//
// The REST generator (rest/gen), the REST handlers' headers and permission
// checks, the App write gate, the fidelity replay and its lab, and the
// agreement suite's coverage all read it. It depends only on eventlog, so
// that any of them can.
//
// # Rows
//
//	REST read:  operationId | scopes | scopes on a 404 | App permissions
//	REST write: operationId | scopes | scopes on a 404 | App permissions | App | events
//	Mutation:   Mutation.name | events
//
// The operationId is GitHub's; every operation in its REST API without a row
// still routes, and answers "not implemented". Run `mise run gen` after adding
// one (docs/rest-codegen.md). No cell is ever empty.
//
// Scopes is X-Accepted-OAuth-Scopes: what GitHub says would let a classic
// token call the operation, comma-separated, or "" for a header with no
// value, or (none) where GitHub sends no such header on any status. It isn't
// in GitHub's OpenAPI description, so every value is captured
// (captures/*-scopes and the earlier runs, card 028) with the persona tokens
// unless a comment says it is believed, and is the same for every viewer and
// outcome but a 404, which some operations answer differently. The operations
// that take an App's JWT have none: they need permissions, not scopes (card
// 081).
//
// Scopes on a 404 is = when a 404 sends the same, a value ("" included) when
// it sends another, and - when no 404 was captured: the twin then sends no
// header rather than guess.
//
// App permissions is X-Accepted-GitHub-Permissions, and what an App's
// installation token needs to call the operation (card 081): permissions as
// name=level, joined by "," when all are needed, sets joined by "; " when any
// one will do. A write level includes read. metadata=read is every App's
// (GitHub makes it mandatory), so it is always held. Believed, every row: from
// GitHub's "Permissions required for GitHub Apps" page and the header's format
// on "Troubleshooting the REST API", read 2026-12-08. No capture has an
// installation token (card 048 records them; backlog github-app-auth the
// narrower App that would show a refusal). An operation that needs no
// permission is permissionless, for which GitHub is believed to send
// "allows_permissionless_access=true" (the docs don't name it), and one that
// takes only the App's JWT is jwt.
//
// " or public" at the end of the cell says that the operation needs none of them for a
// public repository: its page's "fine-grained access tokens" part ends with "This endpoint
// can be used without authentication or the aforementioned permissions if only public
// resources are requested" (documented, each page read 2026-12-27). It is no part of the
// header.
//
// App is how a write treats an App: allowed, unmodelled, refused or own (the
// [App] constants).
//
// Events are the types of event the write's handler may append. They are how
// the replay and the lab share the work (docs/fidelity.md#writes): the replay
// sends every recorded write, and the lab leaves out an act when all its events
// are claimed by operations sent in the recording. A POST that appends nothing
// says "none" there, and is then compared, or listed as unmatched, as a read is. Shared review submissions
// additionally require the act's source operation to claim them (see
// fidelity/lab/review_sources.go). A write that only ever refuses has no row
// (fidelity.RefusingWrites).
//
// # Comments
//
// A comment says what the rows under it are, and the evidence for a column:
// what was captured and where, what is believed and why. The files merge as
// the union of both sides' lines (.gitattributes), so a row two branches both
// added is there twice, which [Load] refuses.
package optable

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// ErrTable means the table is malformed, or names something that doesn't
// exist. Every error names the row.
var ErrTable = errors.New("bad operations table (internal/github/optable)")

// App is how a write treats an App's credentials. The zero value is a read's.
type App string

// How a write treats an App (auth.BotWrite says what each one does).
const (
	AppAllowed    App = "allowed"    // the installation token may, with the permission
	AppUnmodelled App = "unmodelled" // GitHub allows it, the twin doesn't model it: not implemented
	AppRefused    App = "refused"    // a user's own write
	AppOwn        App = "own"        // the App's own write, about its tokens
)

// Row is one operation.
type Row struct {
	// ID is GitHub's operationId, or Mutation.name.
	ID          string
	Scopes      Scopes
	Permissions Permissions
	// App is how a REST write treats an App, and empty for a read and for a
	// mutation (graphql's mutationWrites has those).
	App App
	// Events are the event types a write may append; a read has none.
	Events []eventlog.Type
	// at is the row's file and line.
	at string
}

// Scopes is an operation's X-Accepted-OAuth-Scopes.
type Scopes struct {
	// None says the operation sends no such header, on any status.
	None  bool
	Value string
	// NotFound is the value on a 404; nil means none was captured, and the
	// twin sends no header.
	NotFound *string
}

// Accepted are the scopes the header names, any one of which GitHub says would
// let a classic token call the operation: none for a header with no value,
// and for no header. It is never the value on a 404.
func (s Scopes) Accepted() []string {
	var out []string
	for name := range strings.SplitSeq(s.Value, ",") {
		if name = strings.TrimSpace(name); name != "" {
			out = append(out, name)
		}
	}
	return out
}

// Permissions is an operation's X-Accepted-GitHub-Permissions.
type Permissions struct {
	// JWT says the operation takes only an App's JWT, so no token's answer has
	// the header.
	JWT    bool
	Header string
	// Sets are permission names to levels, any one of which will do; no sets
	// means no permission is needed.
	Sets []map[string]string
	// Public says that a public repository's is read without any of them.
	Public bool
}

// Table is every row by its ID.
type Table map[string]Row

//go:embed *.txt
var files embed.FS

var load = sync.OnceValues(func() (Table, error) { return parse(files) }) //nolint:gochecknoglobals // the embedded table, parsed once

// Load is the table, parsed once and shared: clone it before changing it. It
// refuses a malformed or duplicate row; CheckOperations and CheckEvents refuse
// the rest, for callers that know what exists.
func Load() (Table, error) { return load() }

// Must is Load for tests, where a bad table is a failure anyway.
func Must() Table {
	t, err := Load()
	if err != nil {
		panic(err)
	}
	return t
}

// REST is the ID of every REST operation, sorted.
func (t Table) REST() []string {
	return slices.DeleteFunc(slices.Sorted(maps.Keys(t)), isMutation)
}

// Effects is a new map of each write, mutations included, to its Events.
func (t Table) Effects() map[string][]eventlog.Type {
	out := map[string][]eventlog.Type{}
	for id, r := range t {
		if len(r.Events) > 0 {
			out[id] = r.Events
		}
	}
	return out
}

// CheckOperations refuses a row for an operation that isn't in methods (every
// REST operation GitHub has, to its HTTP method), a write without an App policy
// and events, and a read with them. Mutations are fidelity.CheckWriteEffects'.
func (t Table) CheckOperations(methods map[string]string) error {
	var errs []error
	for _, id := range t.REST() {
		r := t[id]
		method, ok := methods[id]
		read := method == http.MethodGet || method == http.MethodHead
		switch {
		case !ok:
			errs = append(errs, r.bad("not an operation in GitHub's REST description"))
		case !read && r.App == "":
			errs = append(errs, r.bad("a write (%s) must say how it treats an App and which events it appends", method))
		case !read && r.Permissions.Public:
			errs = append(errs, r.bad("a write (%s) needs its permission on a public repository too", method))
		case read && r.App != "":
			errs = append(errs, r.bad("a read (%s) has no App policy or events", method))
		}
	}
	return errors.Join(errs...)
}

// CheckEvents refuses an event type that none of the domains owns.
func (t Table) CheckEvents(domains []eventlog.Domain) error {
	known := map[eventlog.Type]bool{}
	for _, d := range domains {
		for _, p := range d.Payloads() {
			known[p.EventType()] = true
		}
	}
	var errs []error
	for _, id := range slices.Sorted(maps.Keys(t)) {
		for _, typ := range t[id].Events {
			if !known[typ] {
				errs = append(errs, t[id].bad("no domain has the event type %q", typ))
			}
		}
	}
	return errors.Join(errs...)
}

// NoEvents is the events cell of a REST write that appends nothing: a POST
// that only computes its answer (repos/generate-release-notes).
const NoEvents = "none"

func (r Row) bad(format string, args ...any) error {
	return fmt.Errorf("%w: %s: %s: %s", ErrTable, r.at, r.ID, fmt.Sprintf(format, args...))
}

func isMutation(id string) bool { return strings.HasPrefix(id, "Mutation.") }

// parse reads every .txt file in fsys, and reports every bad row.
func parse(fsys fs.FS) (Table, error) {
	names, err := fs.Glob(fsys, "*.txt")
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrTable, err)
	}
	t := Table{}
	var errs []error
	for _, name := range names {
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrTable, err)
		}
		n := 0
		for line := range strings.Lines(string(data)) {
			n++
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			r, err := parseRow(line, fmt.Sprintf("%s:%d", name, n))
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if first, dup := t[r.ID]; dup {
				errs = append(errs, r.bad("listed twice (first at %s): remove one", first.at))
				continue
			}
			t[r.ID] = r
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return t, nil
}

func parseRow(line, at string) (Row, error) {
	cols := strings.Split(line, "|")
	for i := range cols {
		cols[i] = strings.TrimSpace(cols[i])
	}
	r := Row{ID: cols[0], at: at}
	if slices.Contains(cols, "") {
		return r, r.bad("an empty cell")
	}
	if isMutation(r.ID) {
		if len(cols) != 2 {
			return r, r.bad("a mutation's row is `Mutation.name | events`")
		}
		err := setEvents(&r, cols[1])
		return r, err
	}
	if len(cols) != 4 && len(cols) != 6 {
		return r, r.bad("%d columns: a read has 4, and a write 6 (an App policy and events)", len(cols))
	}
	if err := errors.Join(setScopes(&r, cols[1], cols[2]), setPermissions(&r, cols[3])); err != nil || len(cols) == 4 {
		return r, err
	}
	switch r.App = App(cols[4]); r.App {
	case AppAllowed, AppUnmodelled, AppRefused, AppOwn:
	default:
		return r, r.bad("%q isn't how a write treats an App", cols[4])
	}
	err := setEvents(&r, cols[5])
	return r, err
}

// headerValue is a scopes cell: "" is written out, so that no cell is empty.
func headerValue(cell string) string {
	if cell == `""` {
		return ""
	}
	return cell
}

func setScopes(r *Row, value, notFound string) error {
	if value == "(none)" {
		if notFound != "-" {
			return r.bad("no scopes header, so none on a 404 (-), not %q", notFound)
		}
		r.Scopes = Scopes{None: true}
		return nil
	}
	r.Scopes = Scopes{Value: headerValue(value)}
	if notFound == "=" {
		notFound = value
	}
	if notFound != "-" {
		v := headerValue(notFound)
		r.Scopes.NotFound = &v
	}
	return nil
}

func setPermissions(r *Row, cell string) error {
	switch cell {
	case "jwt":
		r.Permissions = Permissions{JWT: true}
		return nil
	case "permissionless":
		r.Permissions = Permissions{Header: "allows_permissionless_access=true"}
		return nil
	}
	cell, public := strings.CutSuffix(cell, " or public")
	r.Permissions = Permissions{Header: cell, Public: public}
	for set := range strings.SplitSeq(cell, ";") {
		m := map[string]string{}
		for p := range strings.SplitSeq(set, ",") {
			name, level, _ := strings.Cut(strings.TrimSpace(p), "=")
			if name == "" || !slices.Contains([]string{"read", "write", "admin"}, level) {
				return r.bad("%q isn't a permission and its level", p)
			}
			m[name] = level
		}
		r.Permissions.Sets = append(r.Permissions.Sets, m)
	}
	return nil
}

func setEvents(r *Row, cell string) error {
	if cell == NoEvents && r.App != "" {
		return nil
	}
	for typ := range strings.SplitSeq(cell, ",") {
		t := eventlog.Type(strings.TrimSpace(typ))
		if t == "" || slices.Contains(r.Events, t) {
			return r.bad("an empty or repeated event type in %q", cell)
		}
		r.Events = append(r.Events, t)
	}
	return nil
}
