package agreement

import (
	"flag"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Each comparison has a twin to itself (twins lends them out). Every request
// holds the twin's one lock (docs/server.md), so comparisons sharing a twin
// wait in line for it, and waking the waiters cost more than the reads (card
// 055); on twins of their own they run on every core.

// The tests each shard runs on its entities (shards.go), as its package's
// tests of the same names: TestBaseWorldAgrees, TestAgreementUnderChange,
// TestAgreementAtTheSameClockTime and TestRESTVersionsAgree.

// BaseWorldAgrees is TestBaseWorldAgrees: it compares each of the shard's
// entities in the base world, over every variant and page size, and fails on
// a declared difference that never applies (which is only stale over the
// whole matrix of the entity, and an entity is in one shard). (Splitting an
// entity's variants over parallel subtests didn't shorten it: the run is
// bound by the work, not by its longest entity.)
func BaseWorldAgrees(t *testing.T) {
	t.Helper()
	t.Parallel()
	pool := newTwins(t, nil)
	for _, e := range shardEntities(t) {
		t.Run(e.name, func(t *testing.T) {
			t.Parallel()
			en, c := pool.borrow(t, 0)
			defer pool.giveBack(en, 0)
			en.asked = newAsked(e)
			e.check(t, en, c, true, true, nil)
			en.asked.check(t, e.name)
			en.asked = nil
		})
	}
}

// A step is one change to the world, made over the control plane: its
// events appended (JSONL; the clock stamps a line with no "at") and then the
// clock moved on by advance. then asserts what must be visible after it (nil
// for nothing more than agreement).
type step struct {
	name   string
	events string
	// late makes more events once events are appended, for those that name
	// what the first made by its ID (nil for none).
	late    func(en *env) string
	advance time.Duration
	then    func(en *env)
	// thenOnly says nothing becomes visible at the step, so only its then
	// checks run after it, not the comparison of the whole world (the
	// exhaustive matrix still compares it, as verify doesn't: recorder.go).
	// A step whose every response is byte-identical to the step before's
	// learns nothing from a comparison that is a function of the responses.
	thenOnly bool
}

// make makes the step on a twin.
func (s step) make(en *env) {
	if s.events != "" {
		en.appendEvents(s.events)
	}
	if s.late != nil {
		en.appendEvents(s.late(en))
	}
	en.advance(s.advance)
}

// canarySeed seeds the canary: the few cells check (-short) compares after a
// change although their read traces held (traces.go, cellfile.Canary). A
// failure under -short logs the seed; run the test again with
// -agreement.seed=N to replay it.
var canarySeed = flag.Uint64("agreement.seed", 1, "the seed of the canary: which cells -short compares after a change although their read traces held")

// checkThrough makes the changes in order and, after each (but a thenOnly
// step), compares each of the entities (its first variant in pages of 100:
// entity.check) as every viewer, each entity in its own parallel subtest.
// What each step must make visible is asserted once, by this package's own
// change tests (checkThen), not by every shard.
//
// Each entity first compares the state before the changes, the base world
// (on the memo the base world's own comparison fills, so it costs no
// requests), to record what each of its cells asks (traces.go). After each
// step, a cell whose read traces still hold has the answers it had: with
// -short (mise run check) it is skipped, but for the seeded canary, and
// mise run verify compares it and checks its answers are byte-identical.
func checkThrough(t *testing.T, steps []step, entities []entity) {
	t.Helper()
	if testing.Short() {
		t.Logf("-short: cells whose read traces hold are skipped but for a canary seeded %d (replay with -agreement.seed=%d)", *canarySeed, *canarySeed)
	}
	pool := newTwins(t, steps)
	t.Cleanup(func() {
		for n, s := range pool.states {
			countStatements(topTest(t.Name()), n, s.seen.Len())
		}
	})
	for _, ent := range entities {
		t.Run(ent.name, func(t *testing.T) {
			t.Parallel()
			ch := newChain()
			t.Run("before the changes", func(t *testing.T) {
				en, c := pool.borrow(t, 0)
				defer pool.giveBack(en, 0)
				ent.record(t, en, c, ch)
			})
			if *exhaustive && recording() && !*afresh {
				t.Run("before the changes, beyond verify", func(t *testing.T) {
					en, c := pool.borrow(t, 0)
					defer pool.giveBack(en, 0)
					ent.recordBeyond(t, en, c, ch)
				})
			}
			for i, s := range steps {
				if s.thenOnly && !*exhaustive {
					continue
				}
				t.Run(s.name, func(t *testing.T) {
					en, c := pool.borrow(t, i+1)
					defer pool.giveBack(en, i+1)
					if s.thenOnly {
						// Compared only by the exhaustive matrix, and not by
						// check, whose records it leaves as they are.
						ent.check(t, en, c, false, false, ch)
						return
					}
					ent.check(t, en, c, false, true, ch)
				})
			}
		})
	}
}

// checkThen makes the changes in order and asserts what each must make
// visible (step.then), each on a twin after that step.
func checkThen(t *testing.T, steps []step) {
	t.Helper()
	pool := newTwins(t, steps)
	t.Run("what each change shows", func(t *testing.T) {
		t.Parallel()
		for i, s := range steps {
			t.Run(s.name, func(t *testing.T) {
				if s.then == nil {
					return
				}
				en, _ := pool.borrow(t, i+1)
				defer pool.giveBack(en, i+1)
				s.then(en)
			})
		}
	})
}

// AgreementUnderChange is TestAgreementUnderChange: events appended through
// the control plane and the clock moved, and after each change both APIs
// must still agree on each of the shard's entities. Each step is a cause the
// twin models (underChangeSteps).
func AgreementUnderChange(t *testing.T) {
	t.Helper()
	t.Parallel()
	steps := underChangeSteps()
	if running == shardChecks {
		// Read traces must notice staleness even though no event or row changes.
		steps = append(steps, step{name: "unfinished runs go stale", advance: checkRunStaleAge})
	}
	checkThrough(t, steps, shardEntities(t))
}

// AgreementAtTheSameClockTime is TestAgreementAtTheSameClockTime: an event
// dated in the future is in neither API until the clock reaches it, and in
// both the second it does (sameClockSteps), for each of the shard's
// entities.
func AgreementAtTheSameClockTime(t *testing.T) {
	t.Helper()
	t.Parallel()
	checkThrough(t, sameClockSteps(), shardEntities(t))
}

// removedIn20260310 are the columns REST 2026-03-10 removes (docs/domain.md,
// REST API versions).
var removedIn20260310 = []string{"merge_commit_sha"}

// compareVersions compares an entity's REST rows under the two versions.
func compareVersions(t *testing.T, en *env, e entity, c cast) {
	t.Helper()
	old, next := en.client(t, "2022-11-28", 100), en.client(t, "2026-03-10", 100)
	variants := e.variants
	if len(variants) == 0 {
		variants = []variant{{}}
	}
	for _, v := range world.Viewers() {
		if e.viewers != nil && !e.viewers(v) {
			continue
		}
		for _, s := range e.subjects(c) {
			for _, vr := range variants {
				a, b := e.rest(old, v, s, vr), e.rest(next, v, s, vr)
				if k := dropRemoved(a, b); k != "" {
					t.Errorf("%s as %s of %s [%s]: 2026-03-10 has %s", e.name, v.Login, s, vr.name, k)
				}
				if d := diffResults(a, b); d != "" {
					t.Errorf("%s as %s of %s [%s]: %s", e.name, v.Login, s, vr.name, d)
				}
			}
		}
	}
}

// dropRemoved takes the columns 2026-03-10 removes out of the 2022-11-28
// rows, and names one the 2026-03-10 rows still have.
func dropRemoved(old, next result) string {
	for _, row := range next.rows {
		for _, k := range removedIn20260310 {
			if _, ok := row[k]; ok {
				return k
			}
		}
	}
	for _, row := range old.rows {
		for _, k := range removedIn20260310 {
			delete(row, k)
		}
	}
	return ""
}

// RESTVersionsAgree is TestRESTVersionsAgree: both REST versions render the
// same projection, so every column of each of the shard's entities is the
// same under 2022-11-28 and 2026-03-10, except those the later version
// removes, which it must not have.
func RESTVersionsAgree(t *testing.T) {
	t.Helper()
	t.Parallel()
	en := newEnv(t)
	en.prepareRESTVersions()
	c := readCast(en)
	en.memo = newMemo() // the state changes no more (memo.go)
	for _, e := range shardEntities(t) {
		if e.rest == nil {
			continue // no REST side yet (restPending)
		}
		t.Run(e.name, func(t *testing.T) {
			t.Parallel()
			compareVersions(t, en, e, c)
		})
	}
}

const restVersionAdvance = 70 * 24 * time.Hour

// prepareRESTVersions moves past the new version's release date and returns
// the fresh queued run's subject if this shard has check-run fixtures.
func (en *env) prepareRESTVersions() string {
	en.t.Helper()
	// 2026-03-10 isn't a version until the simulated clock reaches its
	// release date (docs/domain.md, REST API versions).
	en.advance(restVersionAdvance)
	if en.checks.head == "" {
		return ""
	}
	// The older retry is now stale. Queue another on the same ref and suite
	// so both versions also compare queued rows and their explicit nulls.
	fresh, _ := queueCheckRun(en.client(en.t, "", 100), world.RepoAPI, "build", en.checks.head)
	return fresh
}
