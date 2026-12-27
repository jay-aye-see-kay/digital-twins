package prproj_test

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/fidelity/lab"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/hookproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The reasons a column may hold a time after the event that wrote it.
const (
	readRule = "a read shows it, or what it hides, only once the clock reaches it"
	anEnd    = "a time still to come, and said to be: an expiry or a due date"
	realDate = "GitHub's own account or App, dated as on GitHub whatever the world's clock"
	inTheSHA = "the initial commit's date is in its SHA, so no read-time rule can hold it back (docs/consistency.md)"
	hiddenBy = "a test merge, which no read names before mergeable_hidden_until"
)

// mayBeLater are the columns that may hold a time after the event that wrote
// them, each with why no read shows the time early as something that happened.
// TestNoReadIsLater in internal/world reads them through the APIs.
func mayBeLater() map[string]string {
	return map[string]string{
		"repos.set_up_at":              readRule,
		"labels.made_at":               readRule,
		"labels.made_visible_at":       readRule,
		"issue_types.made_at":          readRule,
		"reviews.dismissed_at":         readRule,
		"issue_events.lands_at":        readRule,
		"issues.pending_updated_at":    readRule,
		"issues.pending_visible_at":    readRule,
		"issues.search_visible_at":     readRule,
		"pulls.before_visible_at":      readRule,
		"pulls.mergeable_hidden_until": readRule,
		"star_index.indexed_at":        readRule,

		"check_runs.stale_at":            anEnd,
		"installation_tokens.expires_at": anEnd,
		"invitation_changes.ends_at":     anEnd,
		"milestones.due_on":              anEnd,
		"repo_invitations_sent.ends_at":  anEnd,
		"user_statuses.expires_at":       anEnd,
		"workflow_artifacts.expires_at":  anEnd,

		"actors.created_at": realDate,
		"actors.updated_at": realDate,
		"apps.created_at":   realDate,
		"apps.updated_at":   realDate,

		"git_commits.authored_at":  inTheSHA,
		"git_commits.committed_at": inTheSHA,
		"test_merges.authored_at":  hiddenBy,
		"test_merges.committed_at": hiddenBy,
	}
}

// delayed is the consistency module of a world whose settings start as the
// ones the lab uses, with no event of its own: one would move the sequence of
// every later event, which payloads name.
type delayed struct{ consistproj.Module }

// Schema implements projection.Module.
func (d delayed) Schema() []string {
	return append(d.Module.Schema(), `UPDATE consistency SET updated_at_delay = 10, mergeable_delay = 3, mergeable_push_delay = 1, push_visibility_delay = 2, search_delay = 5`)
}

// TestNoStoredTimeIsLater: after every event of the base world, every story and
// the lab (which has GitHub's delays on), and of the first two with the delays on
// too, no column holds a time after the
// event but those of mayBeLater, and no row's updated_at has gone back.
func TestNoStoredTimeIsLater(t *testing.T) {
	t.Parallel()

	all, err := world.TellAll()
	if err != nil {
		t.Fatal(err)
	}
	recorded, err := lab.Tell()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name   string
		world  *story.World
		delays bool
	}{{"stories", all, false}, {"stories with delays", all, true}, {"lab", recorded, false}} {
		events, err := c.world.Events()
		if err != nil {
			t.Fatal(err)
		}
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			checkStoredTimes(t, events, c.delays)
		})
	}
}

func checkStoredTimes(t *testing.T, events []eventlog.Event, delays bool) {
	t.Helper()
	blobs := blob.InlineOnly{}
	l, err := eventlog.New(nil, domains.With(blobs))
	if err != nil {
		t.Fatal(err)
	}
	var settings projection.Module = consistproj.New()
	if delays {
		settings = delayed{consistproj.New()}
	}
	p, err := projection.New(orgproj.New(), settings, prproj.New(), faultproj.New(), hookproj.New(), pkgproj.New(blobs), projection.Tableless("runners", runners.Types()...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Error(err)
		}
	})
	l.Subscribe(p)
	now := events[0].At
	p.Bind(func() (time.Time, error) { return now, nil })
	scan := newTimeScan(t, p)
	found := map[string]string{}
	updated := map[string]string{}
	for _, ev := range events {
		if _, err := l.Append(eventlog.Draft{Actor: ev.Actor, Installation: ev.Installation, Job: ev.Job, At: ev.At, Payload: ev.Payload}); err != nil {
			t.Fatalf("event %d (%s): %v", ev.Seq, ev.Type(), err)
		}
		now = ev.At
		for col, at := range scan.later(projection.FormatTime(ev.At)) {
			if _, ok := found[col]; !ok {
				found[col] = fmt.Sprintf("%s after event %d (%s) at %s", at, ev.Seq, ev.Type(), projection.FormatTime(ev.At))
			}
		}
		for row, at := range scan.updated() {
			if was := updated[row]; at < was {
				t.Errorf("event %d (%s): %s went back from %s to %s", ev.Seq, ev.Type(), row, was, at)
			}
			updated[row] = at
		}
	}
	for _, col := range slices.Sorted(maps.Keys(found)) {
		if _, ok := mayBeLater()[col]; !ok {
			t.Errorf("%s holds %s", col, found[col])
		}
	}
}

// timeScan are the statements that look at every time the projection holds.
type timeScan struct {
	t       *testing.T
	p       *projection.Projection
	all     string // each text column's name and its largest time after ?1, if it has one
	updates string // each row's ID and updated_at, of each table with both
}

func newTimeScan(t *testing.T, p *projection.Projection) timeScan {
	t.Helper()
	s := timeScan{t: t, p: p}
	columns := s.pairs(`SELECT m.name || '.' || c.name, m.name FROM sqlite_master m JOIN pragma_table_info(m.name) c WHERE m.type = 'table' AND c.type = 'TEXT'`)
	all, updates := make([]string, 0, len(columns)), []string{}
	for _, col := range slices.Sorted(maps.Keys(columns)) {
		table := columns[col]
		name := strings.TrimPrefix(col, table+".")
		all = append(all, fmt.Sprintf(`SELECT '%s', max(%s) FROM %s WHERE %s > ?1 AND %s GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]T[0-9][0-9]:[0-9][0-9]:[0-9][0-9]Z' HAVING count(*) > 0`,
			col, name, table, name, name))
		if name == "updated_at" {
			updates = append(updates, fmt.Sprintf(`SELECT '%s ' || id, updated_at FROM %s`, table, table))
		}
	}
	s.all, s.updates = strings.Join(all, ` UNION ALL `), strings.Join(updates, ` UNION ALL `)
	return s
}

func (s timeScan) later(than string) map[string]string {
	s.t.Helper()
	return s.pairs(s.all, than)
}

func (s timeScan) updated() map[string]string {
	s.t.Helper()
	return s.pairs(s.updates)
}

// pairs runs a statement of two text columns.
func (s timeScan) pairs(query string, args ...any) map[string]string {
	s.t.Helper()
	db, err := s.p.Read(context.Background())
	if err != nil {
		s.t.Fatal(err)
	}
	rows, err := projection.QueryAll(context.Background(), db, func(r *sql.Rows) ([2]string, error) {
		var x [2]string
		return x, r.Scan(&x[0], &x[1])
	}, query, args...)
	if err != nil {
		s.t.Fatalf("%s: %v", query, err)
	}
	out := map[string]string{}
	for _, x := range rows {
		out[x[0]] = x[1]
	}
	return out
}
