package prproj

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/typetable"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Cell is one of the cells of the event type table that say whether systems run.
type Cell struct {
	Type   eventlog.Type
	Column string
}

// Columns are those cells' columns, each with what a row says of it.
func Columns() map[string]func(typetable.Row) bool {
	return map[string]func(typetable.Row) bool{
		"gate":  func(r typetable.Row) bool { return r.Gate },
		"size":  func(r typetable.Row) bool { return r.Size },
		"rules": func(r typetable.Row) bool { return r.Rules },
	}
}

// columnOf is the column that says when a system runs, "" for one without.
func columnOf(system string) string {
	return map[string]string{"checks_gate": "gate", "repo_size": "size", "effective_rules": "rules", "branch_layers": "rules", "reviews": "rules"}[system]
}

// Seen is what modules of EverywhereSeen have seen: which types there were, which cells'
// systems changed something after an event, and which events had changed something that those
// systems read, by the time they ran.
type Seen struct {
	Met            map[eventlog.Type]bool
	Changed, Moved map[Cell]Sight
}

// Sight is the first event that something was seen after, in which world, and of which
// tables.
type Sight struct {
	World  string
	Seq    int64
	Tables string
}

// NewSeen has seen nothing.
func NewSeen() *Seen {
	return &Seen{Met: map[eventlog.Type]bool{}, Changed: map[Cell]Sight{}, Moved: map[Cell]Sight{}}
}

// watch is what a column's systems read or write of a table: every row made or gone, and
// where columns are named, only those of a row that is changed.
type watch struct {
	table   string
	columns []string
	// of is which of the table's rows, as SQL on row, for not all.
	of string
}

// reads is what the systems of a column read that an event can change. What never changes
// once it is there, as a commit, isn't in it.
func reads(column string) []watch {
	switch column {
	case "gate":
		return []watch{
			{"pulls", []string{"base_branch", "head_sha", "base_in_head", "before_head_sha", "before_base_branch", "before_base_in_head"}, ""},
			{"issues", []string{"state"}, "row.pull_id IS NOT NULL"},
			{"commit_statuses", nil, ""},
			{"check_runs", []string{"status", "conclusion", "stale_at", "superseded", "replaced"}, ""},
			{"workflow_runs", []string{"workflow_id"}, ""},
			{"branch_layers", nil, ""},
			{"review_threads", []string{"is_resolved"}, ""},
			{"review_comments", []string{"review_id"}, ""},
			{"reviews", []string{"state"}, ""},
			{"pull_commits", nil, ""},
			{"pull_commits_before", nil, ""},
		}
	case "size":
		return []watch{{"repo_blobs", nil, ""}, {"git_files", nil, ""}, {"repos", []string{"network_id"}, ""}}
	}
	return []watch{
		{"branch_rules", nil, ""},
		{"rulesets", nil, ""},
		{"git_branches", []string{"name", "tip_sha"}, "row.name NOT LIKE 'gh-readonly-queue/%'"}, // whose layers merge_queue works out
		{"pulls", []string{"base_branch", "before_base_branch"}, ""},
		{"repos", []string{"default_branch", "visibility", "name"}, ""},
		{"reviews", []string{"state", "dismissed"}, "row.state IN ('approved', 'changes_requested')"},
		{"repo_permissions", []string{"permission"}, "row.actor_id > 0"}, // not a token's own,
		{"installations", []string{"selection"}, ""},
		{"installation_repos", nil, ""},
		{"installation_permissions", nil, ""},
		{"pull_moves", nil, ""},
		{"pull_files", nil, ""},
		{"teams", []string{"slug", "slug_key", "parent_id", "privacy"}, ""},
		{"team_members", nil, ""},
		{"team_repos", nil, ""},
		{"emails", []string{"email_key", "verified"}, ""},
		{"actors", []string{"login"}, ""},
		{"orgs", []string{"plan_name"}, ""},
	}
}

// writes is what they write.
func writes(column string) []watch {
	switch column {
	case "gate":
		return []watch{{"pulls", []string{
			"checks_gate", "checks_behind", "conversations_open", "base_locked", "signatures",
			"before_checks_gate", "before_checks_behind", "before_conversations_open", "before_base_locked", "before_signatures",
		}, ""}}
	case "size":
		return []watch{{"repos", []string{"size"}, ""}}
	}
	return []watch{
		{"effective_rules", nil, ""},
		{"branch_layers", nil, ""},
		{"pulls", []string{"review_decision", "review_asked", "review_unknown"}, ""},
		{"reviews", []string{"dismissed"}, ""},
	}
}

// EverywhereSeen is Everywhere, which notes in seen what happens in a world.
func EverywhereSeen(seen *Seen, world string) projection.Module {
	return seeing{Everywhere(), seen, world}
}

// Turned is New with one cell of the table that says yes turned to no.
func Turned(cell Cell) projection.Module { return turned{New(), cell} }

type turned struct {
	*Module

	cell Cell
}

func (m turned) Systems() []projection.System {
	systems := m.Module.Systems()
	for i, s := range systems {
		if columnOf(s.Name) == m.cell.Column {
			systems[i].Runs = maps.Clone(s.Runs)
			systems[i].Runs[m.cell.Type] = false
		}
	}
	return systems
}

func readsOf(column string) string  { return "reads " + column }
func writesOf(column string) string { return "writes " + column }

type seeing struct {
	*Module

	seen  *Seen
	world string
}

// Schema has a table and triggers beside the module's own: what an event has touched so far.
func (m seeing) Schema() []string {
	tables := append(m.Module.Schema(), `CREATE TABLE seen_touched (what TEXT NOT NULL, name TEXT NOT NULL, PRIMARY KEY (what, name)) STRICT, WITHOUT ROWID`)
	for _, column := range slices.Sorted(maps.Keys(Columns())) {
		for _, w := range reads(column) {
			tables = append(tables, w.triggers(readsOf(column), column+"_read")...)
		}
		for _, w := range writes(column) {
			tables = append(tables, w.triggers(writesOf(column), column+"_written")...)
		}
	}
	return tables
}

// triggers note in seen_touched, as what, that a row was touched.
func (w watch) triggers(what, name string) []string {
	made := func(event, row, changed string) string {
		var when []string
		if w.of != "" {
			when = append(when, strings.ReplaceAll(w.of, "row.", row+"."))
		}
		if changed != "" {
			when = append(when, "("+changed+")")
		}
		cond := ""
		if len(when) > 0 {
			cond = " WHEN " + strings.Join(when, " AND ")
		}
		return `CREATE TRIGGER seen_` + name + `_` + w.table + `_` + event[:6] + ` AFTER ` + event + ` ON ` + w.table + cond + ` BEGIN
			INSERT INTO seen_touched (what, name) SELECT '` + what + `', '` + w.table + `' WHERE NOT EXISTS (SELECT 1 FROM seen_touched WHERE what = '` + what + `' AND name = '` + w.table + `'); END`
	}
	changed := make([]string, len(w.columns))
	for i, c := range w.columns {
		changed[i] = `old.` + c + ` IS NOT new.` + c
	}
	update := "UPDATE"
	if len(changed) > 0 {
		update += " OF " + strings.Join(w.columns, ", ")
	}
	return []string{made("INSERT", "new", ""), made("DELETE", "old", ""), made(update, "new", strings.Join(changed, " OR "))}
}

// Systems notes what is read of what has changed before each system with a column, and
// whether it changed something.
func (m seeing) Systems() []projection.System {
	systems := m.Module.Systems()
	for i, s := range systems {
		column := columnOf(s.Name)
		if column == "" {
			continue
		}
		systems[i].Run = func(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
			m.seen.Met[ev.Type()] = true
			if err := m.touched(ctx, tx, ev, column, readsOf(column), m.seen.Moved); err != nil {
				return err
			}
			if err := exec(ctx, tx, `DELETE FROM seen_touched WHERE what = ?`, writesOf(column)); err != nil {
				return err
			}
			if err := s.Run(ctx, tx, ev); err != nil {
				return err //nolint:wrapcheck // a system of the module's own
			}
			return m.touched(ctx, tx, ev, column, writesOf(column), m.seen.Changed)
		}
	}
	return append(systems, projection.System{Name: "seen", Run: func(ctx context.Context, tx projection.Tx, _ eventlog.Event) error {
		return exec(ctx, tx, `DELETE FROM seen_touched`)
	}})
}

// touched notes the first event after which something was, by its tables.
func (m seeing) touched(ctx context.Context, tx projection.Tx, ev eventlog.Event, column, what string, in map[Cell]Sight) error {
	cell := Cell{ev.Type(), column}
	if _, seen := in[cell]; seen {
		return nil
	}
	tables, err := one[string](ctx, tx, `SELECT coalesce(group_concat(name, ', '), '') FROM seen_touched WHERE what = ?`, what)
	if tables != "" {
		in[cell] = Sight{m.world, ev.Seq, tables}
	}
	return err
}
