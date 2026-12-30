package prproj

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Card 222: a pull request's auto-merge (docs/domain-pull-requests.md#auto-merge).
// Enabling it makes the row, and the auto_merge system takes it away for what
// ends it, which only an open pull request's can be: a merged one keeps its own.
// The merge itself is a pr_merged like any other (prdomain.Domain.Follow).

// The REST names of auto-merge's events: enabling's depends on the method.
const (
	evAutoMergeEnabled  = "auto_merge_enabled"
	evAutoSquashEnabled = "auto_squash_enabled"
	evAutoRebaseEnabled = "auto_rebase_enabled"
	evAutoMergeDisabled = "auto_merge_disabled"
)

func autoMergeFeature() feature {
	believed := func(row string) rule {
		r := pull(false, row)
		r.Status = projection.Believed
		return r
	}
	return feature{
		Name: "auto-merge",
		Tables: []string{
			// title is '' and message NULL where none was given.
			`CREATE TABLE auto_merges (
		pull_id INTEGER PRIMARY KEY REFERENCES pulls (id) ON DELETE CASCADE,
		enabler_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		enabled_at TEXT NOT NULL,
		enabled_seq INTEGER NOT NULL, -- by which they are merged in turn
		method TEXT NOT NULL,
		title TEXT NOT NULL,
		message TEXT
	) STRICT`,
		},
		Writes: map[eventlog.Type]projection.Write{
			prdomain.TypeAutoMergeEnabled: projection.Checked(checkAutoMergeEnabled, applyAutoMergeEnabled),
			prdomain.TypeAutoMergeDisabled: projection.Checked(checkAutoMergeDisabled, func(context.Context, projection.Tx, eventlog.Event, prdomain.AutoMergeDisabled) error {
				return nil // runAutoMerge
			}),
		},
		Bumps: map[eventlog.Type]rule{
			prdomain.TypeAutoMergeEnabled:  believed("auto_merge_enabled"),
			prdomain.TypeAutoMergeDisabled: believed("auto_merge_disabled"),
		},
	}
}

func applyAutoMergeEnabled(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.AutoMergeEnabled) error {
	id, err := pullIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	enabler, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO auto_merges (pull_id, enabler_id, enabled_at, enabled_seq, method, title, message) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, enabler, ts(ev), ev.Seq, string(p.Method), p.CommitTitle, p.CommitMessage)
}

// autoMergeEnabledKind is the event enabling makes on the timeline.
func autoMergeEnabledKind(m gitmodel.MergeMethod) string {
	switch m {
	case gitmodel.Squash:
		return evAutoSquashEnabled
	case gitmodel.Rebase:
		return evAutoRebaseEnabled
	case gitmodel.MergeCommit:
	}
	return evAutoMergeEnabled
}

// runAutoMerge disables the auto-merges the event ended, as the domain does
// (prdomain's autoMergeEnded): of the pull request it names, or of those whose
// head it pushed, by someone who can't write to the base repository. It follows
// pull_git, whose moves say who pushed. Each has a timeline event, whose actor is
// who enabled it unless someone disabled it themselves.
func runAutoMerge(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
	end, named := prdomain.AutoMergeEnds(ev.Payload)
	if !named {
		end = prdomain.AutoMergePushed()
	}
	over, err := endedAutoMerges(ctx, tx, ev, named)
	if err != nil {
		return err
	}
	if len(over) == 0 {
		return nil
	}
	made, err := one[int](ctx, tx, `SELECT count(*) FROM issue_events WHERE seq = ?`, ev.Seq)
	if err != nil {
		return err
	}
	w := &eventWriter{ctx: ctx, tx: tx, ev: ev, n: made} // after those the cause made
	for _, x := range over {
		if err := execOne(ctx, tx, `DELETE FROM auto_merges WHERE pull_id = ?`, x.pull); err != nil {
			return err
		}
		row := issueEventRow{issueID: x.issue, kind: evAutoMergeDisabled, reason: end.Code, name: end.Reason}
		if _, asked := ev.Payload.(prdomain.AutoMergeDisabled); !asked {
			row.actor = x.enabler
		}
		if err := w.add(row); err != nil {
			return err
		}
	}
	return nil
}

// endedAutoMerge is a pull request whose auto-merge is over, and who enabled it.
type endedAutoMerge struct{ pull, issue, enabler int64 }

// endedAutoMerges are the ones the event ended: the pull request it names, or
// those whose head it pushed without write.
func endedAutoMerges(ctx context.Context, tx projection.Tx, ev eventlog.Event, named bool) ([]endedAutoMerge, error) {
	ends := func(cond string, args ...any) ([]endedAutoMerge, error) {
		return queryAll(ctx, tx, func(r *sql.Rows) (endedAutoMerge, error) {
			var x endedAutoMerge
			return x, scanErr(r.Scan(&x.pull, &x.issue, &x.enabler))
		}, `SELECT p.id, i.id, am.enabler_id FROM auto_merges am JOIN pulls p ON p.id = am.pull_id JOIN issues i ON i.pull_id = p.id
			WHERE `+cond+` ORDER BY p.id`, args...)
	}
	if named {
		repo, number := ev.Payload.(prdomain.IssueEvent).Issue() //nolint:forcetypeassert // each names its pull request
		id, err := pullIDOf(ctx, tx, repo, number)
		if err != nil {
			return nil, err
		}
		return ends(`p.id = ?`, id)
	}
	if orgdomain.IsMergeQueue(ev.Actor) {
		return nil, nil // the queue landed on the head
	}
	pushed, err := ends(`i.state = 'open' AND EXISTS (SELECT 1 FROM pull_moves m JOIN pull_moves was ON was.pull_id = m.pull_id AND was.pos = m.pos - 1
		WHERE m.pull_id = p.id AND m.seq = ? AND m.head_sha <> was.head_sha AND m.pos = (SELECT MAX(pos) FROM pull_moves WHERE pull_id = p.id))`, ev.Seq)
	if err != nil {
		return nil, err
	}
	var over []endedAutoMerge
	for _, x := range pushed {
		writes, err := writesToBase(ctx, tx, ev.Actor, x.pull)
		if err != nil {
			return nil, err
		}
		if !writes {
			over = append(over, x)
		}
	}
	return over, nil
}

// writesToBase says whether the actor may push to the pull request's base
// repository, as prdomain's voter.
func writesToBase(ctx context.Context, tx projection.Tx, actor string, pull int64) (bool, error) {
	var (
		bot            bool
		role, contents string
	)
	err := tx.QueryRowContext(ctx, `SELECT a.kind = 'Bot', COALESCE(rp.permission, ?), COALESCE(ip.level, '')
		FROM pulls p JOIN repos rs ON rs.id = p.repo_id JOIN actors a ON a.login_key = ?
		LEFT JOIN repo_permissions rp ON rp.repo_id = p.repo_id AND rp.actor_id = a.id
		LEFT JOIN installations i ON i.app_id = a.id AND i.org_id = rs.owner_id
			AND (i.selection = 'all' OR EXISTS (SELECT 1 FROM installation_repos ir WHERE ir.installation_id = i.id AND ir.repo_id = p.repo_id))
		LEFT JOIN installation_permissions ip ON ip.installation_id = i.id AND ip.name = 'contents'
		WHERE p.id = ?`, string(orgdomain.None), key(actor), pull).Scan(&bot, &role, &contents)
	if err != nil {
		return false, fmt.Errorf("%w: the pusher's role: %w", projection.ErrDatabase, err)
	}
	return prdomain.VoterOf(actor, bot, orgdomain.Permission(role), contents) == prdomain.VoterWriter, nil
}

// AutoMerge is a pull request's auto-merge, as it was enabled.
type AutoMerge struct {
	EnabledBy orgproj.Account
	EnabledAt time.Time
	Method    gitmodel.MergeMethod
	// Title and Message are the commit's as given, nil for neither.
	Title, Message *string
}

// autoMergeColumn is a pull request's (p) auto-merge, as autoMerge reads it.
const autoMergeColumn = `(SELECT json_object('by', am.enabler_id, 'at', am.enabled_at, 'method', am.method, 'title', NULLIF(am.title, ''), 'message', am.message)
	FROM auto_merges am WHERE am.pull_id = p.id)`

// autoMerge is what autoMergeColumn read, nil for none.
func (e *env) autoMerge(ctx context.Context, pull int64, column sql.NullString) (*AutoMerge, error) {
	if !column.Valid {
		return nil, nil //nolint:nilnil // it isn't enabled
	}
	var x struct {
		By      int64   `json:"by"`
		At      string  `json:"at"`
		Method  string  `json:"method"`
		Title   *string `json:"title"`
		Message *string `json:"message"`
	}
	if err := json.Unmarshal([]byte(column.String), &x); err != nil {
		return nil, fmt.Errorf("%w: auto-merge of pull request %d: %w", ErrInconsistent, pull, err)
	}
	by, err := e.account(ctx, x.By)
	if err != nil {
		return nil, err
	}
	at, err := parseTime(x.At, "auto-merge's enabled_at", pull)
	if err != nil {
		return nil, err
	}
	return &AutoMerge{EnabledBy: by, EnabledAt: at, Method: gitmodel.MergeMethod(x.Method), Title: x.Title, Message: x.Message}, nil
}
