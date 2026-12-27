// Package typetable is the one table of the event types the twin's log has: a
// row per type, in a file per domain. Whoever adds an event type adds its row,
// and with it makes the decisions that packages far from the domain need of
// every type. The handlers stay where they are: the table only says that each
// decision was made, and how.
//
// The webhook outbox (internal/webhook), REST's guard on its constants
// (internal/github/rest) and some of the projection's systems (prproj) read it. It depends only on eventlog, so that any
// package can.
//
// # Rows
//
//	type | constants | gate | size | rules | webhook
//
// The type is the event's, as its payload's EventType has it, and the file is
// its domain's: orgdomain's are in org.txt. No cell is ever empty.
//
// Constants is safe: the type was reviewed and changes none of the documented
// constants of REST's and GraphQL's bodies, for an account or a repository
// (rest/constants.go, which says what each constant is and why). There is no
// other value: an event that would change one makes it a field that reads the
// projection, and is then safe.
//
// Gate is whether the projection's checks_gate runs after such an event (gate), or not
// (no gate): the type can change what the checks, threads, commits or rules of a base branch
// say of an open pull request. Size is the same of repo_size (size, or no size): the type can
// give a repository a file version it hadn't. A type that has one of those two needs its case in
// prproj, gate.go or size.go, which fails the event without. A system that decides by itself
// what to do with every event has no column.
//
// Rules is whether effective_rules, branch_layers and reviews run (rules), or not (no rules):
// the type can move, make or delete a branch, change a rule, a ruleset or the default branch,
// open a pull request or change its base, files or reviews, or change who may write to a
// repository, who is in a team, or whom a CODEOWNERS file means by a name.
//
// A yes that nothing needs costs time after each such event, and a wrong no leaves a wrong
// answer. TestNarrowSystemsMissNothing of prproj finds both: each yes must be seen to matter
// in a story, and each no is of events that touch nothing the systems read, or has its reason
// there. When in doubt, say yes and tell the story it asks for. A domain that isn't
// orgdomain or prdomain has tables of its own, which none of these systems read, so its types
// say no.
//
// Webhook is family when a family of internal/webhook names the type as a
// cause of its webhook event (one type may be in several), or silent: and the
// reason, when it causes none of the webhook events the twin serves. The
// reasons are believed, from the list on GitHub's "Webhook events and
// payloads" (docs/webhooks.md, [S1]). A type whose reason names another
// webhook event becomes family when the twin serves that event.
//
// # Comments
//
// A comment says what the rows under it are and why they are safe, by card.
// The files merge as the union of both sides' lines (.gitattributes), so a row
// two branches both added is there twice, which [Load] refuses.
package typetable

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// ErrTable means the table is malformed, or doesn't have exactly the log's
// event types. Every error names the row.
var ErrTable = errors.New("bad event type table (internal/eventlog/typetable)")

// Row is one event type.
type Row struct {
	Type eventlog.Type
	// Silent is why the type causes no webhook event, and empty when a family
	// names it.
	Silent string
	// Gate, Size and Rules are whether the systems of each run for it.
	Gate, Size, Rules bool
	// file is the row's file, and at its file and line.
	file, at string
}

// Table is every row by its type.
type Table map[eventlog.Type]Row

//go:embed *.txt
var files embed.FS

var load = sync.OnceValues(func() (Table, error) { return parse(files) }) //nolint:gochecknoglobals // the embedded table, parsed once

// Load is the table, parsed once and shared: clone it before changing it. It
// refuses a malformed or duplicate row; Check refuses the rest, for callers
// that know the domains.
func Load() (Table, error) { return load() }

// Must is Load for tests, and for what is made as a twin is, where a bad table is a
// failure anyway.
func Must() Table {
	t, err := Load()
	if err != nil {
		panic(err)
	}
	return t
}

// Silent is a new map of each type that causes no webhook event to why.
func (t Table) Silent() map[eventlog.Type]string {
	out := map[eventlog.Type]string{}
	for typ, r := range t {
		if r.Silent != "" {
			out[typ] = r.Silent
		}
	}
	return out
}

// Runs is a new map of each type to one of its decisions.
func (t Table) Runs(decided func(Row) bool) map[eventlog.Type]bool {
	out := make(map[eventlog.Type]bool, len(t))
	for typ, r := range t {
		out[typ] = decided(r)
	}
	return out
}

// ConstantsSafe is every type reviewed as changing none of the documented
// constants, sorted: every row, as a row can say nothing else.
func (t Table) ConstantsSafe() []eventlog.Type {
	return slices.Sorted(maps.Keys(t))
}

// Check refuses a type of the domains without a row, a row for a type none of
// them has, and a row in another domain's file.
func (t Table) Check(domains []eventlog.Domain) error {
	var errs []error
	known := map[eventlog.Type]bool{}
	for _, d := range domains {
		for _, p := range d.Payloads() {
			typ := p.EventType()
			known[typ] = true
			want := fileOf(p)
			switch r, ok := t[typ]; {
			case !ok:
				errs = append(errs, fmt.Errorf("%w: event type %s has no row: add one to %s", ErrTable, typ, want))
			case r.file != want:
				errs = append(errs, r.bad("its domain's file is %s", want))
			}
		}
	}
	for _, typ := range slices.Sorted(maps.Keys(t)) {
		if !known[typ] {
			errs = append(errs, t[typ].bad("no domain has the event type"))
		}
	}
	return errors.Join(errs...)
}

// fileOf is the file of a payload's domain: org.txt for package orgdomain.
func fileOf(p eventlog.Payload) string {
	pkg := reflect.TypeOf(p).PkgPath()
	return strings.TrimSuffix(pkg[strings.LastIndex(pkg, "/")+1:], "domain") + ".txt"
}

func (r Row) bad(format string, args ...any) error {
	return fmt.Errorf("%w: %s: %s: %s", ErrTable, r.at, r.Type, fmt.Sprintf(format, args...))
}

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
			r, err := parseRow(line, name, n)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if first, dup := t[r.Type]; dup {
				errs = append(errs, r.bad("listed twice (first at %s): remove one", first.at))
				continue
			}
			t[r.Type] = r
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return t, nil
}

const (
	safe   = "safe"
	family = "family"
	silent = "silent:"
)

func parseRow(line, file string, n int) (Row, error) {
	cols := strings.Split(line, "|")
	for i := range cols {
		cols[i] = strings.TrimSpace(cols[i])
	}
	r := Row{Type: eventlog.Type(cols[0]), file: file, at: fmt.Sprintf("%s:%d", file, n)}
	if len(cols) != 6 || slices.Contains(cols, "") {
		return r, r.bad("a row is type | constants | gate | size | rules | webhook, with no cell empty")
	}
	if cols[1] != safe {
		return r, r.bad("constants is %q, and can only be safe: a type that changes a constant makes it read the projection (rest/constants.go)", cols[1])
	}
	for i, runs := range map[int]struct {
		name string
		to   *bool
	}{2: {"gate", &r.Gate}, 3: {"size", &r.Size}, 4: {"rules", &r.Rules}} {
		if *runs.to = cols[i] == runs.name; !*runs.to && cols[i] != "no "+runs.name {
			return r, r.bad("%s is %q: say %s, or no %s", runs.name, cols[i], runs.name, runs.name)
		}
	}
	reason, quiet := strings.CutPrefix(cols[5], silent)
	switch {
	case !quiet && cols[5] != family:
		return r, r.bad("webhook is %q: say family, or silent: and the reason", cols[5])
	case !quiet:
		return r, nil
	}
	if r.Silent = strings.TrimSpace(reason); r.Silent == "" {
		return r, r.bad("silent without a reason")
	}
	return r, nil
}
