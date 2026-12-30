package twin

// Read traces (card 060, internal/readtrace): what one API request read, so
// a test can tell whether it would answer the same in a later state.
//
// The projection records the request's SQL (internal/projection). The twin
// records the rest, the inputs a request reads in Go, through the Clock (the
// engine's, internal/engine/trace.go) and Limits it hands the server: it is their
// only way in (a lint rule keeps the handlers off *clock.Clock and
// *ratelimit.Limiter, .golangci.yml). Each read is recorded as a condition that
// Verify asks again:
//
//   - Clock.Before(at) as "now is before at" (or not): REST's version
//     selection, so a request isn't tied to the moment it was made;
//   - Clock.Now() as "now is exactly this": every other use of the time;
//   - a budget that covers a cost, as "the caller has cost left";
//   - the budget's numbers themselves (GET /rate_limit, GraphQL's
//     rateLimit), a fault rule matching the request, a budget that
//     refuses it, or a random draw (Draws: GET /zen) make the trace
//     incomplete: those depend on every request the twin has served, which
//     no state of the log holds.
//
// A new Go-side input a handler reads must come through here too, recorded
// the same way, or the verify tier's cross-check fails on the first step it
// changes (docs/api-agreement.md, "Read traces").

import (
	"context"
	"encoding/binary"
	"fmt"
	"strconv"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/readtrace"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// Verify says whether tr holds now: "" if every statement it ran returns the
// rows it read and every condition on the clock and the budgets holds, or
// the first input that doesn't. seen holds the rows of statements already
// run in this state, and gets those Verify runs (it must be of this twin's
// state).
func (t *Twin) Verify(ctx context.Context, tr *readtrace.Trace, seen *readtrace.Seen) (string, error) {
	var miss string
	err := t.Exclusive(func() error {
		var err error
		miss, err = tr.Verify(verifier{t: t, ctx: ctx, seen: seen})
		return err //nolint:wrapcheck // wrapped below
	})
	if err != nil {
		return "", fmt.Errorf("verify trace: %w", err)
	}
	return miss, nil
}

// verifier is a state of the twin, as Verify asks it. The caller holds the
// twin.
type verifier struct {
	t    *Twin
	ctx  context.Context //nolint:containedctx // lives for one Verify call
	seen *readtrace.Seen
}

func (v verifier) Rows(query string, args []any) ([]readtrace.Row, error) {
	return v.seen.Rows(query, args, func() ([]readtrace.Row, error) { //nolint:wrapcheck // the projection's own error
		return v.t.state.Rows(v.ctx, query, args)
	})
}

func (v verifier) Now() time.Time { return v.t.held.Clock().Now() }

func (v verifier) Covers(b readtrace.Budget) (bool, error) {
	got, err := v.t.limits().Budget(ratelimit.Subject{Kind: ratelimit.Kind(b.Kind), Key: b.Key}, ratelimit.Resource(b.Resource))
	if err != nil {
		return false, fmt.Errorf("budget: %w", err)
	}
	return b.Cost <= got.Remaining(), nil
}

// limits are the budgets at the clock's now, which nothing records.
func (t *Twin) limits() ratelimit.Clocked { return t.limiter.On(t, t.held.Clock()) }

// Limits are the twin's rate-limit budgets as API handlers spend them
// (internal/github/budget), at the clock's now, each read recorded in the
// request's trace. Only use them inside Exclusive: requests spend them in
// the order the twin serialises them.
type Limits struct{ t *Twin }

func (l Limits) subject(s ratelimit.Subject, r ratelimit.Resource, cost int) readtrace.Budget {
	return readtrace.Budget{Kind: int(s.Kind), Key: s.Key, Resource: string(r), Cost: cost}
}

// Covers says whether s has cost left of r, recorded as that condition, or
// as making the trace incomplete if it hasn't (the refusal shows the
// budget's numbers).
func (l Limits) Covers(s ratelimit.Subject, r ratelimit.Resource, cost int) (bool, error) {
	b, err := l.t.limits().Budget(s, r)
	if err != nil {
		return false, fmt.Errorf("budget: %w", err)
	}
	ok := cost <= b.Remaining()
	if tr := l.t.held.Trace(); tr != nil {
		if ok {
			tr.Covers(l.subject(s, r, cost))
		} else {
			tr.Incomplete(fmt.Sprintf("the %s budget refused the request", r))
		}
	}
	return ok, nil
}

// Spend takes cost from s's budget of r (ratelimit.Limiter.Spend), recorded
// as needing the budget to cover it. The budget it returns goes into the
// response's headers, which a comparison doesn't read; a handler that puts
// it in the body says so (Reported).
func (l Limits) Spend(s ratelimit.Subject, r ratelimit.Resource, cost int) (ratelimit.Budget, error) {
	b, err := l.t.limits().Spend(s, r, cost)
	if tr := l.t.held.Trace(); tr != nil {
		switch {
		case err != nil:
			tr.Incomplete(fmt.Sprintf("spending %s failed: %v", r, err))
		case cost > 0:
			tr.Covers(l.subject(s, r, cost))
		}
	}
	return b, err //nolint:wrapcheck // the limiter's own answer, as budget wraps it
}

// Budget is s's budget of r now. Its numbers depend on every request
// served, so a request that reads them can't be verified.
func (l Limits) Budget(s ratelimit.Subject, r ratelimit.Resource) (ratelimit.Budget, error) {
	l.Reported()
	return l.t.limits().Budget(s, r) //nolint:wrapcheck // as Spend
}

// Overview is every budget s has, for GET /rate_limit: as Budget.
func (l Limits) Overview(s ratelimit.Subject) ([]ratelimit.Budget, error) {
	l.Reported()
	return l.t.limits().Overview(s) //nolint:wrapcheck // as Spend
}

// Limit is a kind of caller's limit for a resource: configuration, the same
// in every state.
func (l Limits) Limit(k ratelimit.Kind, r ratelimit.Resource) (int, bool) {
	return l.t.limiter.Limit(k, r)
}

// Reported records that the response shows a budget's numbers.
func (l Limits) Reported() {
	if tr := l.t.held.Trace(); tr != nil {
		tr.Incomplete("the response shows the rate-limit budget")
	}
}

// Draws is the twin's seeded random source as API handlers draw from it:
// GitHub's own random choices, such as GET /zen's phrase. Each draw is the
// next from the stream, so it depends on every draw before it, and a request
// that draws can't be verified. Only draw inside Exclusive.
type Draws struct{ t *Twin }

// Draws is the API's random source (Draws).
func (t *Twin) Draws() Draws { return Draws{t: t} }

// From has fn draw from a stream of the twin's, by its name, recorded as making the trace
// incomplete.
func (d Draws) From(stream string, fn func(from *rng.Source)) error {
	if tr := d.t.held.Trace(); tr != nil {
		tr.Incomplete("the response is a random draw")
	}
	return d.t.held.Draw(stream, fn) //nolint:wrapcheck // it says what it is
}

// api is the stream of the API's own random answers.
const api = "api"

// IntN returns a number in [0, n).
func (d Draws) IntN(n int) (drawn int, err error) {
	err = d.From(api, func(from *rng.Source) { drawn = from.IntN(n) })
	return drawn, err
}

// Seed is 32 bytes for a name, of the twin's seed and the name alone, and not from the
// stream: the same whenever it is asked, so a request that reads it can be verified. The
// key that a repository's secrets are sealed for is made of it
// (docs/actions-config.md#secrets).
func (d Draws) Seed(name string) [32]byte {
	from := d.t.Rand().Fork(api).Fork("seed " + name)
	var out [32]byte
	for i := 0; i < len(out); i += 8 {
		binary.BigEndian.PutUint64(out[i:], from.Uint64())
	}
	return out
}

// Token draws the string of an installation token that no token has or had. It is drawn for
// the number of the event that will issue it, and not from the stream, so a twin whose
// seed has another's tokens goes on with others than those. A seed whose events have moved
// can hold the number's: the next is drawn then.
func (d Draws) Token(ctx context.Context) (string, error) {
	if tr := d.t.held.Trace(); tr != nil {
		tr.Incomplete("the response is a random draw")
	}
	draws := d.t.Rand().Fork(api).Fork("token " + strconv.FormatInt(d.t.held.Seq()+1, 10))
	for {
		token := orgdomain.NewToken(draws.IntN)
		taken, err := d.t.reader.TokenTaken(ctx, token)
		if err != nil {
			return "", fmt.Errorf("whether a token is taken: %w", err)
		}
		if !taken {
			return token, nil
		}
	}
}
