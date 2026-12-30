package prproj_test

import (
	"database/sql"
	"regexp"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj/prtest"
)

// onDelete is a REFERENCES clause, and the ON DELETE action it names, if any.
var onDelete = regexp.MustCompile(`(?is)REFERENCES\s+"?\w+"?\s*\([^)]*\)(\s+ON\s+DELETE\s+(?:SET\s+NULL|SET\s+DEFAULT|CASCADE|RESTRICT|NO\s+ACTION))?`)

// TestEveryForeignKeySaysWhatDeleteDoes: in a projection with every module,
// as the twin builds it, each foreign key names its ON DELETE action, and one
// to a table whose rows events delete with their children in place (repos by
// repo_deleted, pulls with their repository, labels when deleted) takes them
// with it (CASCADE or SET NULL). SQLite's default, NO ACTION, fails the tick
// instead: a lag table referencing pulls without CASCADE made repo_deleted
// fail while a push was on its way.
func TestEveryForeignKeySaysWhatDeleteDoes(t *testing.T) {
	t.Parallel()

	// What may stay NO ACTION although it references one of those tables,
	// and why.
	allowed := map[string]string{
		"repos.parent_id": "the domain refuses deleting a repository with forks",
	}
	cascading := map[string]bool{"repos": true, "pulls": true, "issues": true, "labels": true}
	tables := schemaTables(t)
	keys := 0
	for _, tb := range tables {
		clauses := onDelete.FindAllStringSubmatch(tb.sql, -1)
		for _, c := range clauses {
			if c[1] == "" {
				t.Errorf("%s: %q has no ON DELETE action", tb.name, strings.Join(strings.Fields(c[0]), " "))
			}
		}
		for _, k := range tb.fks {
			col := tb.name + "." + k.from
			if cascading[k.parent] && k.onDelete != "CASCADE" && k.onDelete != "SET NULL" && allowed[col] == "" {
				t.Errorf("%s references %s ON DELETE %s: deleting a %s row would fail the tick", col, k.parent, k.onDelete, k.parent)
			}
		}
		if len(tb.fks) != len(clauses) {
			t.Errorf("%s: %d foreign keys but %d REFERENCES clauses read from its SQL", tb.name, len(tb.fks), len(clauses))
		}
		keys += len(tb.fks)
	}
	if keys < 40 {
		t.Errorf("only %d foreign keys over %d tables: is the schema read?", keys, len(tables))
	}
}

type schemaTable struct {
	name, sql string
	fks       []foreignKey // one per key, by its first column
}

type foreignKey struct{ parent, from, onDelete string }

// schemaTables reads a fresh projection's tables with every module, their
// SQL and their foreign keys.
func schemaTables(t *testing.T) []schemaTable {
	t.Helper()
	p, err := projection.New(orgproj.New(), consistproj.New(), prproj.New(blob.InlineOnly{}), faultproj.New(), pkgproj.New(blob.InlineOnly{}), prproj.RunnerRules(blob.InlineOnly{}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Error(err)
		}
	})
	p.Bind(prtest.Start)
	ctx := t.Context()
	db, err := p.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tables, err := projection.QueryAll(ctx, db, func(r *sql.Rows) (schemaTable, error) {
		var tb schemaTable
		return tb, r.Scan(&tb.name, &tb.sql)
	}, `SELECT name, sql FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	for i := range tables {
		// seq 0 is a key's first column: a composite key is one row here.
		tables[i].fks, err = projection.QueryAll(ctx, db, func(r *sql.Rows) (foreignKey, error) {
			var k foreignKey
			return k, r.Scan(&k.parent, &k.from, &k.onDelete)
		}, `SELECT "table", "from", on_delete FROM pragma_foreign_key_list(?) WHERE seq = 0 ORDER BY id`, tables[i].name)
		if err != nil {
			t.Fatal(err)
		}
	}
	return tables
}
