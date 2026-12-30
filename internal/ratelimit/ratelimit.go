// Package ratelimit is the twin's model of GitHub's primary rate limits: a
// budget per caller and resource, spent by requests and reset on the
// simulated clock (card 025, docs/rate-limits.md).
//
// A budget's window opens with the first request that spends from it and
// lasts the resource's period (an hour for core and graphql): until then
// GitHub reports the whole limit and a reset one period from now, and once
// the period is over the next spend opens a new window (observed: the first
// call of a run shows used 1 and a reset an hour later, captures/).
//
// The budgets depend on requests, not on writes: they are rows that requests use up
// (Module, engine.Held.UseUp), in the order the twin serialises them, which is what makes the same
// requests come to the same.
package ratelimit

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/limits"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Sentinel errors.
var (
	// ErrExceeded means a request costs more than the budget has left.
	// Nothing is spent.
	ErrExceeded = errors.New("rate limit exceeded")
	// ErrNoResource means a kind of caller has no budget for a resource.
	ErrNoResource = errors.New("no such rate-limit resource")
)

// Kind is the kind of caller a budget belongs to, which sets its limits.
type Kind int

// Caller kinds.
const (
	// Anonymous is a call with no token, budgeted by its address.
	Anonymous Kind = iota
	// User is a user's token.
	User
	// Installation is an App's installation token (the twin's bots).
	Installation
	// JobToken is the tokens of a repository's GitHub Actions jobs, GITHUB_TOKEN, which
	// share one budget.
	JobToken
)

// Subject is whose budget a request spends.
type Subject struct {
	Kind Kind
	// Key tells subjects of one kind apart: a login, or an anonymous
	// caller's address.
	Key string
}

// Resource is one of GitHub's rate-limit resources, as X-RateLimit-Resource
// and GET /rate_limit name them.
type Resource string

// Resources, in the order GET /rate_limit lists them for a user (observed).
const (
	Core                      Resource = "core"
	Search                    Resource = "search"
	GraphQL                   Resource = "graphql"
	IntegrationManifest       Resource = "integration_manifest"
	SourceImport              Resource = "source_import"
	CodeScanningAutofix       Resource = "code_scanning_autofix"
	ActionsRunnerRegistration Resource = "actions_runner_registration"
	SCIM                      Resource = "scim"
	DependencySnapshots       Resource = "dependency_snapshots"
	DependencySBOM            Resource = "dependency_sbom"
	AuditLog                  Resource = "audit_log"
	AuditLogStreaming         Resource = "audit_log_streaming"
	CodeSearch                Resource = "code_search"
	CopilotUsageRecords       Resource = "copilot_usage_records"
	EnterpriseTokenInventory  Resource = "enterprise_token_inventory"
)

// rule is a resource's limit and period for one kind of caller. alias names
// another resource whose counter this one reads: an anonymous caller's
// code_search is its core budget (observed: the same limit, used and reset).
type rule struct {
	resource Resource
	limit    int
	period   time.Duration
	alias    Resource
}

// rules are each kind's resources, in GitHub's order, from GET /rate_limit
// (captures/20261129T034940Z-reads/048 for a user, 049 anonymous). A
// period of a minute is the resources whose reset was a minute away when
// unspent; the rest were an hour away.
//
// An installation's are believed: GitHub's docs give an installation at
// least 5,000 core requests an hour (more with many repositories or users,
// which the twin doesn't model), and the same GraphQL points. Its other
// resources are taken to be a user's. None is recorded: the capture scripts
// have no App persona yet.
func rules(k Kind) []rule {
	const minute, hour = time.Minute, time.Hour
	switch k {
	case Anonymous:
		return []rule{
			{resource: CodeSearch, limit: 60, period: hour, alias: Core},
			{resource: Core, limit: 60, period: hour},
			{resource: GraphQL, limit: 0, period: hour},
			{resource: IntegrationManifest, limit: 5000, period: hour},
			{resource: Search, limit: 10, period: minute},
		}
	case JobToken:
		// "1,000 requests per hour per repository", and as many points of GraphQL
		// (documented). The rest are an installation's (believed).
		out := rules(Installation)
		for i, x := range out {
			if x.resource == Core || x.resource == GraphQL {
				out[i].limit = 1000
			}
		}
		return out
	case User, Installation:
	}
	return []rule{
		{resource: Core, limit: 5000, period: hour},
		{resource: Search, limit: 30, period: minute},
		{resource: GraphQL, limit: 5000, period: hour},
		{resource: IntegrationManifest, limit: 5000, period: hour},
		{resource: SourceImport, limit: 100, period: minute},
		{resource: CodeScanningAutofix, limit: 10, period: minute},
		{resource: ActionsRunnerRegistration, limit: 10000, period: hour},
		{resource: SCIM, limit: 15000, period: hour},
		{resource: DependencySnapshots, limit: 100, period: minute},
		{resource: DependencySBOM, limit: 100, period: minute},
		{resource: AuditLog, limit: 1750, period: hour},
		{resource: AuditLogStreaming, limit: 15, period: hour},
		{resource: CodeSearch, limit: 10, period: minute},
		{resource: CopilotUsageRecords, limit: 1750, period: hour},
		{resource: EnterpriseTokenInventory, limit: 1750, period: hour},
	}
}

// Override replaces GitHub's limit for one kind of caller and resource: for
// a harness that makes more requests in an hour of twin time than GitHub
// allows, or one that wants a small budget to run out. A resource GitHub
// doesn't list for the kind is ignored.
type Override struct {
	Kind     Kind
	Resource Resource
	Limit    int
}

// Raised is overrides that set every kind of caller's core, GraphQL and
// search limits to limit: for a harness that reads far more than GitHub
// allows in an hour (or, for search, a minute) of twin time and isn't
// testing the budgets.
func Raised(limit int) []Override {
	out := make([]Override, 0, 12)
	for _, k := range []Kind{Anonymous, User, Installation, JobToken} {
		for _, r := range []Resource{Core, GraphQL, Search} {
			out = append(out, Override{Kind: k, Resource: r, Limit: limit})
		}
	}
	return out
}

// rules are a kind's rules with the limiter's overrides.
func (l *Limiter) rules(k Kind) []rule {
	rs := rules(k)
	for i, x := range rs {
		for _, o := range l.overrides {
			if o.Kind == k && o.Resource == x.resource {
				rs[i].limit = o.Limit
			}
		}
	}
	// An alias has its counter's limit, overridden or not.
	for i, x := range rs {
		for _, y := range rs {
			if x.alias != "" && y.resource == x.alias {
				rs[i].limit = y.limit
			}
		}
	}
	return rs
}

func (l *Limiter) ruleFor(k Kind, r Resource) (rule, bool) {
	for _, x := range l.rules(k) {
		if x.resource == r {
			return x, true
		}
	}
	return rule{}, false
}

// Limit is a kind of caller's limit for a resource, and false if GitHub
// doesn't list the resource for that kind.
func (l *Limiter) Limit(k Kind, r Resource) (int, bool) {
	x, ok := l.ruleFor(k, r)
	return x.limit, ok
}

// Budget is a resource's budget as GitHub reports it.
type Budget struct {
	Resource Resource
	Limit    int
	Used     int
	// Reset is when the window ends, in whole seconds.
	Reset time.Time
}

// Remaining is what the budget has left.
func (b Budget) Remaining() int { return max(0, b.Limit-b.Used) }

// Exhausted is a budget with nothing left: what a primary rate limit
// reports, whether it ran out or a fault says so.
func Exhausted(limit int, r Resource, reset time.Time) Budget {
	return Budget{Resource: r, Limit: limit, Used: limit, Reset: reset}
}

// Table has the budgets that have a window open.
const Table = "budgets"

// Module is where they are, and the switch of all limits.
func Module() projection.Module {
	return projection.Module{Name: "rate limits", Schema: []string{limits.Table, `CREATE TABLE ` + Table + ` (
		kind INTEGER NOT NULL, -- a Subject, and a Resource
		subject TEXT NOT NULL,
		resource TEXT NOT NULL,
		opened TEXT NOT NULL,
		used INTEGER NOT NULL,
		PRIMARY KEY (kind, subject, resource)
	) STRICT, WITHOUT ROWID`}}
}

type window struct {
	opened time.Time
	used   int
}

// Limiter is the limits, of budgets that are a state's.
type Limiter struct{ overrides []Override }

// New returns a Limiter with GitHub's limits but for the overrides.
func New(overrides ...Override) *Limiter { return &Limiter{overrides: overrides} }

// open is the subject's window for a rule at now, or nil if none is open.
func open(db projection.DB, s Subject, x rule, now time.Time) *window {
	var w window
	if !db.Get(`SELECT opened, used FROM budgets WHERE kind = ? AND subject = ? AND resource = ?`, []any{int(s.Kind), s.Key, string(x.counter())}, projection.ScanTime(&w.opened), &w.used) ||
		!now.Before(w.opened.Add(x.period)) {
		return nil
	}
	return &w
}

func (x rule) counter() Resource {
	if x.alias != "" {
		return x.alias
	}
	return x.resource
}

// budget is the rule's with a window, nil for none.
func (x rule) budget(w *window, now time.Time) Budget {
	b := Budget{Resource: x.resource, Limit: x.limit, Reset: now.Add(x.period).Truncate(time.Second)}
	if w != nil {
		b.Used, b.Reset = w.used, w.opened.Add(x.period).Truncate(time.Second)
	}
	return b
}

// Budget is the subject's budget for a resource at now. A resource GitHub
// doesn't list for the subject's kind is an error: the twin has no rule for
// it.
func (l *Limiter) Budget(db projection.DB, s Subject, r Resource, now time.Time) (Budget, error) {
	x, ok := l.ruleFor(s.Kind, r)
	if !ok {
		return Budget{}, fmt.Errorf("%w: no %s budget for kind %d", ErrNoResource, r, s.Kind)
	}
	return x.budget(open(db, s, x, now), now), nil
}

// Overview is every budget the subject has, in GitHub's order, for
// GET /rate_limit.
func (l *Limiter) Overview(db projection.DB, s Subject, now time.Time) []Budget {
	rs := l.rules(s.Kind)
	out := make([]Budget, 0, len(rs))
	for _, x := range rs {
		out = append(out, x.budget(open(db, s, x, now), now))
	}
	return out
}

// Spend takes cost from the subject's budget at now and returns what's left.
// A cost of 0 spends nothing and opens no window, nor does any while the limits are off
// (limits.Off). A cost over what's left is ErrExceeded, with the budget as it stands, and
// spends nothing.
func (l *Limiter) Spend(tx projection.Tx, s Subject, r Resource, cost int, now time.Time) (Budget, error) {
	x, ok := l.ruleFor(s.Kind, r)
	if !ok {
		return Budget{}, fmt.Errorf("%w: no %s budget for kind %d", ErrNoResource, r, s.Kind)
	}
	w := open(tx.DB, s, x, now)
	b := x.budget(w, now)
	if cost <= 0 || limits.Off(tx.DB) {
		return b, nil
	}
	if cost > b.Remaining() {
		return b, ErrExceeded
	}
	if w == nil {
		w = &window{opened: now.Truncate(time.Second)}
	}
	tx.Exec(`INSERT OR REPLACE INTO budgets (kind, subject, resource, opened, used) VALUES (?, ?, ?, ?, ?)`,
		int(s.Kind), s.Key, string(x.counter()), projection.FormatTime(w.opened), w.used+cost)
	w.used += cost
	return x.budget(w, now), nil
}

// SetHeaders writes a budget as GitHub's X-RateLimit-* headers. GitHub
// writes them as X-RateLimit-*; Go canonicalises header names, so they go
// out as X-Ratelimit-*, which clients read the same.
func SetHeaders(h http.Header, b Budget) {
	h.Set("X-Ratelimit-Limit", strconv.Itoa(b.Limit))
	h.Set("X-Ratelimit-Remaining", strconv.Itoa(b.Remaining()))
	h.Set("X-Ratelimit-Reset", strconv.FormatInt(b.Reset.Unix(), 10))
	h.Set("X-Ratelimit-Used", strconv.Itoa(b.Used))
	h.Set("X-Ratelimit-Resource", string(b.Resource))
}

// Clock gives the time a Clocked limiter reads its windows at.
type Clock interface {
	Now() time.Time
}

// Rows are a state's budgets (engine.Held.UseUp).
type Rows interface {
	UseUp(fn func(tx projection.Tx) error) error
}

// On is l over a state's budgets, at c's now.
func (l *Limiter) On(rows Rows, c Clock) Clocked { return Clocked{l: l, rows: rows, c: c} }

// Clocked is a Limiter on budgets at a clock's now (On).
type Clocked struct {
	l    *Limiter
	rows Rows
	c    Clock
}

// Covers says whether s has cost left of r now, or the limits are off.
func (c Clocked) Covers(s Subject, r Resource, cost int) (ok bool, err error) {
	err = c.rows.UseUp(func(tx projection.Tx) error {
		b, err := c.l.Budget(tx.DB, s, r, c.c.Now())
		ok = err == nil && (cost <= b.Remaining() || limits.Off(tx.DB))
		return err
	})
	return ok, err //nolint:wrapcheck // it says what it is
}

// Spend is Limiter.Spend now.
func (c Clocked) Spend(s Subject, r Resource, cost int) (b Budget, err error) {
	var spent error // a refusal, and no fault of the rows'
	err = c.rows.UseUp(func(tx projection.Tx) error {
		b, spent = c.l.Spend(tx, s, r, cost, c.c.Now())
		return nil
	})
	return b, errors.Join(err, spent)
}

// Budget is Limiter.Budget now.
func (c Clocked) Budget(s Subject, r Resource) (b Budget, err error) {
	err = c.rows.UseUp(func(tx projection.Tx) (err error) {
		b, err = c.l.Budget(tx.DB, s, r, c.c.Now())
		return err
	})
	return b, err //nolint:wrapcheck // it says what it is
}

// Overview is Limiter.Overview now.
func (c Clocked) Overview(s Subject) (all []Budget, err error) {
	err = c.rows.UseUp(func(tx projection.Tx) error {
		all = c.l.Overview(tx.DB, s, c.c.Now())
		return nil
	})
	return all, err //nolint:wrapcheck // as above
}

// Limit is Limiter.Limit.
func (c Clocked) Limit(k Kind, r Resource) (int, bool) { return c.l.Limit(k, r) }

// Reported does nothing: nothing is traced.
func (Clocked) Reported() {}
