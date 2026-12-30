// Package budget connects a request to its rate-limit budget: it works out
// whose budget a viewer spends, and gives the REST and GraphQL handlers a
// Meter to spend it and report it in GitHub's headers (card 025,
// docs/rate-limits.md). The budgets themselves are internal/ratelimit's.
package budget

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/faults"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
)

// Subjects says who a viewer is for rate limits. *orgproj.Reader implements
// it.
type Subjects interface {
	RateLimitSubject(ctx context.Context, v orgproj.Viewer) (string, int64, error)
}

// Clock gives the simulated time.
type Clock interface {
	Now() time.Time
}

// Limits are the budgets, read at the clock's now: the twin's (twin.Limits,
// which records each read in the request's read trace, card 060), or a
// limiter of a handler's own (ratelimit.Limiter.On, in tests).
type Limits interface {
	// Covers says whether s has cost left of r.
	Covers(s ratelimit.Subject, r ratelimit.Resource, cost int) (bool, error)
	// Spend takes cost from s's budget of r (ratelimit.Limiter.Spend).
	Spend(s ratelimit.Subject, r ratelimit.Resource, cost int) (ratelimit.Budget, error)
	// Budget is s's budget of r.
	Budget(s ratelimit.Subject, r ratelimit.Resource) (ratelimit.Budget, error)
	// Overview is every budget s has.
	Overview(s ratelimit.Subject) ([]ratelimit.Budget, error)
	// Limit is a kind of caller's limit for a resource.
	Limit(k ratelimit.Kind, r ratelimit.Resource) (int, bool)
	// Reported says the response shows a budget's numbers.
	Reported()
}

// Meters makes each request's Meter. Like the limiter, it must only be used
// while the server holds the twin.
type Meters struct {
	subjects Subjects
	limits   Limits
	clock    Clock
}

// New returns Meters spending from limits.
func New(subjects Subjects, limits Limits, clock Clock) *Meters {
	return &Meters{subjects: subjects, limits: limits, clock: clock}
}

// Meter is one request's view of its caller's budgets.
type Meter struct {
	limits  Limits
	clock   Clock
	subject ratelimit.Subject
	caller  faults.Caller
	// requestID is the X-GitHub-Request-Id the response will carry, which
	// GitHub's rate-limit messages quote.
	requestID string
}

// For is the meter of a request whose credentials resolved to c (the zero one for
// anonymous). An anonymous caller is budgeted by its address, as on GitHub.
// A user spends their own budget and a bot its installation's (keyed by the
// bot, since the twin's token names no installation). A GitHub Actions job's token
// spends its repository's.
func (ms *Meters) For(ctx context.Context, r *http.Request, c orgproj.Credential) (*Meter, error) {
	m := &Meter{limits: ms.limits, clock: ms.clock, requestID: RequestID(ctx)}
	ip, v := auth.ClientIP(r), c.Viewer
	if v == "" {
		m.subject = ratelimit.Subject{Kind: ratelimit.Anonymous, Key: ip}
		m.caller = faults.Caller{Kind: faults.KindAnonymous, IP: ip}
		return m, nil
	}
	kind, id, err := ms.subjects.RateLimitSubject(ctx, v)
	switch {
	case errors.Is(err, orgproj.ErrNotFound):
		// A token whose actor isn't a user or bot: budgeted as its address.
		m.subject = ratelimit.Subject{Kind: ratelimit.Anonymous, Key: ip}
		m.caller = faults.Caller{Kind: faults.KindAnonymous, IP: ip}
		return m, nil
	case err != nil:
		return nil, fmt.Errorf("rate-limit subject: %w", err)
	case kind == orgproj.KindBot:
		m.subject = ratelimit.Subject{Kind: ratelimit.Installation, Key: string(v)}
		if g := c.Installation; g != nil && g.Job != 0 {
			m.subject = ratelimit.Subject{Kind: ratelimit.JobToken, Key: fmt.Sprint(g.Repos)}
		}
		m.caller = faults.Caller{Kind: faults.KindBot, ID: id}
	default:
		m.subject = ratelimit.Subject{Kind: ratelimit.User, Key: string(v)}
		m.caller = faults.Caller{Kind: faults.KindUser, ID: id}
	}
	return m, nil
}

// Anonymous reports whether the caller has no token.
func (m *Meter) Anonymous() bool { return m.subject.Kind == ratelimit.Anonymous }

// Caller is who a rate-limit message names.
func (m *Meter) Caller() faults.Caller { return m.caller }

// Now is the twin's clock.
func (m *Meter) Now() time.Time { return m.clock.Now() }

// Budget is the caller's budget for a resource now.
func (m *Meter) Budget(r ratelimit.Resource) (ratelimit.Budget, error) {
	b, err := m.limits.Budget(m.subject, r)
	if err != nil {
		return b, fmt.Errorf("budget: %w", err)
	}
	return b, nil
}

// Spend takes cost from the caller's budget for a resource. A cost over what
// is left wraps ratelimit.ErrExceeded and spends nothing.
func (m *Meter) Spend(r ratelimit.Resource, cost int) (ratelimit.Budget, error) {
	b, err := m.limits.Spend(m.subject, r, cost)
	if err != nil {
		return b, fmt.Errorf("spend: %w", err)
	}
	return b, nil
}

// Overview is every budget the caller has, for GET /rate_limit.
func (m *Meter) Overview() ([]ratelimit.Budget, error) {
	return m.limits.Overview(m.subject) //nolint:wrapcheck // it says what it is
}

// Reported says the response shows the budget's numbers (GraphQL's
// rateLimit), which depend on every request the twin has served: a read
// trace of the request can't be verified.
func (m *Meter) Reported() { m.limits.Reported() }

// Limit is the caller's limit for a resource: what a scripted primary rate
// limit reports as used up.
func (m *Meter) Limit(r ratelimit.Resource) int {
	n, _ := m.limits.Limit(m.subject.Kind, r)
	return n
}

// RefuseExhausted writes GitHub's primary rate limit, with the budget's
// headers, if the caller has less than cost left of the resource, and
// reports whether it did. GraphQL answers in its own shape.
func (m *Meter) RefuseExhausted(w http.ResponseWriter, r ratelimit.Resource, cost int) (bool, error) {
	ok, err := m.limits.Covers(m.subject, r, cost)
	if err != nil {
		return false, fmt.Errorf("budget: %w", err)
	}
	if ok {
		return false, nil
	}
	b, err := m.Budget(r)
	if err != nil {
		return false, err
	}
	faults.WritePrimary(w, faults.Request{
		GraphQL: r == ratelimit.GraphQL, Caller: m.caller, Now: m.clock.Now(), RequestID: m.requestID,
	}, b, http.StatusForbidden)
	return true, nil
}

type (
	meterKey     struct{}
	requestIDKey struct{}
)

// WithRequestID returns ctx carrying the request's X-GitHub-Request-Id, which
// the server chooses and the meter's messages quote.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, id)
}

// RequestID is the request ID WithRequestID put in ctx, or "".
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// With returns ctx carrying m, for a handler further down.
func With(ctx context.Context, m *Meter) context.Context {
	return context.WithValue(ctx, meterKey{}, m)
}

// From is the meter With put in ctx, or nil.
func From(ctx context.Context) *Meter {
	m, _ := ctx.Value(meterKey{}).(*Meter)
	return m
}
