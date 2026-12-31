package prdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// Narrowed are the modules that have systems which look narrowly: the organisations' and this
// one.
type Narrowed struct{ Orgs, Pulls statedb.Module }

// Everywhere are the two with systems that skip nothing (scope.go).
func Everywhere() Narrowed {
	n := Narrowed{orgdb.Module(), module(true)}
	for _, m := range []statedb.Module{n.Orgs, n.Pulls} {
		for i := range m.Systems {
			m.Systems[i].Runs = nil
		}
	}
	return n
}

var errJobs = errors.New("the kept jobs of a run aren't what a load gives")

// CheckKeptJobs compares the jobs that are kept of every run that isn't over with its rows.
func CheckKeptJobs(db statedb.DB) error {
	for _, suite := range statedb.All(db, statedb.Column[int64], `SELECT suite_id FROM running`) {
		run, _ := runNow(db, suite, time.Time{})
		if kept, read := run.Jobs, readJobs(db, suite); !reflect.DeepEqual(kept, read) {
			return fmt.Errorf("%w: %d: %+v, want %+v", errJobs, suite, kept, read)
		}
	}
	return nil
}

var errGate = errors.New("a gate that leaves out what can't matter isn't that of all reports")

// CheckGates compares the gate of every open pull request's head with that of all that is reported on it.
func CheckGates(db statedb.DB) (required int, err error) {
	type head struct {
		repo      int64
		base, sha string
	}
	for _, h := range statedb.All(db, func(r *sql.Rows) (h head, err error) { return h, r.Scan(&h.repo, &h.base, &h.sha) }, `SELECT repo_id, base_branch, head_sha FROM pulls WHERE `+pullIsOpen) {
		_, at := db.LastWrite()
		now := statedb.FormatTime(at)
		all := prdomain.Gate(gateRequired(db, h.repo, h.base), statedb.Must(gateReports(db.Context(), db, h.repo, h.sha, now, nil)))
		if got := gateOf(db, h.repo, h.base, h.sha, now); !reflect.DeepEqual(got, all) {
			return required, fmt.Errorf("%w: %s: %+v, want %+v", errGate, h.sha, got, all)
		}
		required += len(all.Required)
	}
	return required, nil
}

var errStores = errors.New("a kept store isn't what a load gives")

// unkept is a database that nothing is kept of, so that whoever loads from it loads
// everything.
type unkept struct{ statedb.Querier }

// CheckStores compares the git store that is kept of every repository with one loaded from
// the rows alone, and finds none of a repository that is no more.
func CheckStores(ctx context.Context, p *statedb.State, lastSeq int64) error {
	db, err := p.Read(ctx)
	if err != nil {
		return err
	}
	repos, err := queryAll(ctx, db, statedb.Column[int64], `SELECT id FROM repos ORDER BY id`)
	if err != nil {
		return err
	}
	for id := range lastSeq + 1 {
		if !slices.Contains(repos, id) {
			if err := noneKept(db, id); err != nil {
				return err
			}
			continue
		}
		kept, err := loadStore(ctx, db, id)
		if err != nil {
			return err
		}
		fresh, err := loadStore(ctx, unkept{db}, id)
		if err != nil {
			return err
		}
		if err := sameRefs(ctx, db, id, fresh); err != nil {
			return fmt.Errorf("repository %d: %w", id, err)
		}
		if err := sameStore(kept, fresh); err != nil {
			return fmt.Errorf("repository %d: %w", id, err)
		}
		if err := sameTestMerges(ctx, db, id, fresh); err != nil {
			return fmt.Errorf("repository %d: %w", id, err)
		}
	}
	return nil
}

// sameRefs compares the refs of a store with those that there are.
func sameRefs(ctx context.Context, db statedb.Querier, id int64, store *gitmodel.Store) error {
	want := map[string]string{}
	if _, err := queryAll(ctx, db, func(r *sql.Rows) (none struct{}, err error) {
		var name, sha string
		err = r.Scan(&name, &sha)
		want[name] = sha
		return none, err
	}, `SELECT name, sha FROM all_refs WHERE repo_id = ?`, id); err != nil {
		return err
	}
	if got := store.RefMap(); !maps.Equal(got, want) {
		return fmt.Errorf("%w: refs %v, want %v", errStores, got, want)
	}
	return nil
}

func noneKept(db statedb.Querier, id int64) error {
	made := false
	fresh := func() *keptStore { made = true; return newKeptStore() }
	err := statedb.KeptBy(db, storeKey(id), fresh, func(*keptStore) error { return errStores }) // which keeps none
	if !made {
		return fmt.Errorf("%w: repository %d is gone, and its store is kept", errStores, id)
	}
	if !errors.Is(err, errStores) {
		return err
	}
	return nil
}

func sameStore(kept, fresh *gitmodel.Store) error {
	if a, b := kept.RefMap(), fresh.RefMap(); !reflect.DeepEqual(a, b) {
		return fmt.Errorf("%w: refs %v, want %v", errStores, a, b)
	}
	if a, b := kept.Commits(), fresh.Commits(); !slices.Equal(a, b) {
		return fmt.Errorf("%w: commits %v, want %v", errStores, a, b)
	}
	if a, b := kept.LooseObjects(), fresh.LooseObjects(); !reflect.DeepEqual(a, b) {
		return fmt.Errorf("%w: %d loose objects, want %d", errStores, len(a), len(b))
	}
	for _, sha := range fresh.Commits() {
		a, _ := kept.Commit(sha)
		b, _ := fresh.Commit(sha)
		if !reflect.DeepEqual(plain(a), plain(b)) {
			return fmt.Errorf("%w: commit %+v, want %+v", errStores, a, b)
		}
		for o := range b.Objects {
			if got, ok := kept.Object(o.SHA); !ok || !reflect.DeepEqual(got, o) {
				return fmt.Errorf("%w: %s %s of commit %s", errStores, o.Kind, o.SHA, sha)
			}
		}
	}
	return nil
}

// sameTestMerges compares each test merge as a read's store finds it, by its ID, its tree's
// and an object that only it may have, with the one made from its row.
func sameTestMerges(ctx context.Context, db statedb.Querier, id int64, store *gitmodel.Store) error {
	all, err := testMergeCommits(ctx, db, id, store, `TRUE`)
	if err != nil {
		return err
	}
	rows, err := queryAll(ctx, db, statedb.Column[string], `SELECT sha FROM test_merges WHERE repo_id = ? ORDER BY sha`, id)
	if err != nil {
		return err
	}
	if len(all) != len(rows) {
		return fmt.Errorf("%w: %d test merges, want %d", errStores, len(all), len(rows))
	}
	for i, c := range all[max(0, len(all)-3):] {
		read := store.Clone()
		withPullRefs(ctx, db, id, read)
		asked := []string{c.SHA, c.Tree, leafOf(c)}[i]
		if got, ok := read.Object(asked); !ok || got.SHA != asked {
			return fmt.Errorf("%w: object %s of test merge %s isn't found", errStores, asked, c.SHA)
		}
		if got, ok := read.Commit(c.SHA); !ok || !reflect.DeepEqual(plain(got), plain(c)) {
			return fmt.Errorf("%w: test merge %+v, want %+v", errStores, got, c)
		}
	}
	return nil
}

// leafOf is the first object that a commit has, a file or a tree of its tree's.
func leafOf(c *gitmodel.Commit) string {
	for o := range c.Objects {
		return o.SHA
	}
	return c.Tree
}

// plain is a commit by what anybody can read of it.
func plain(c *gitmodel.Commit) []any {
	raw, objects := c.Raw()
	modes := map[string]gitmodel.Mode{} // of every file, as a plain one's needn't be in c.Modes
	for path := range c.Files {
		modes[path] = c.ModeOf(path)
	}
	return []any{c.SHA, c.Tree, c.Parents, c.Author, c.Committer, c.Message, modes, fmt.Sprint(c.Files), raw, objects}
}

// PayloadUnknown are the members of `github.event` that nobody here knows, for an event.
func PayloadUnknown(event string) []string { return payloadUnknown(event) }
