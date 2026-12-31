package builddomain_test

import (
	"cmp"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// TestWhichAgentGetsAJob: of random agents a rule gives its job to the one that a look at each of
// them finds, from when that one is free.
func TestWhichAgentGetsAJob(t *testing.T) { //nolint:gocognit // one story
	t.Parallel()
	type agent struct {
		name      string
		priority  *int
		can, busy bool
		free      time.Time
		succeeded int // when a job of its ended well last
	}
	pauses, ties := 0, 0
	for seed := range 150 {
		r := rng.New(uint64(seed))
		w, acme := world("steps: [{command: a, agents: {os: linux}}]", pipedomain.Options{})
		w.Step(0)
		all := make([]*agent, 2+r.IntN(6))
		for n := range all {
			a := &agent{name: fmt.Sprintf("ci-%d", n), can: r.IntN(5) > 0}
			if r.IntN(3) > 0 {
				a.priority = new(r.IntN(3) - 1)
			}
			tags := []string{"os=mac"}
			if a.can {
				tags = []string{"arch=arm64", "os=linux"}
			}
			if r.IntN(8) == 0 {
				a.name, a.can = fmt.Sprintf("other-%d", n), false
			}
			w.Do(ann, builddomain.AgentConnected{Organization: "acme", Name: a.name, Cluster: "Linux", Tags: tags, Priority: a.priority})
			all[n] = a
		}
		for n := range 6 {
			if a := all[r.IntN(len(all))]; a.can && !a.busy {
				b := acme.Build("p", "main", "HEAD", "before").By(a.name).Accept(0)
				switch r.IntN(4) {
				case 0:
					a.busy = true
				case 1:
					b.Start(0).Finish(0, 1)
				default:
					b.Start(0).Finish(0, 0)
					a.succeeded = n + 1
				}
			}
		}
		made := w.Writes()[len(w.Writes())-1].At
		for _, a := range all {
			if a.free = made; r.IntN(3) == 0 {
				minutes := 1 + r.IntN(3)
				a.free = made.Add(time.Duration(minutes) * time.Minute)
				w.Do(ann, builddomain.AgentPaused{Organization: "acme", Agent: a.name, TimeoutInMinutes: &minutes})
			}
		}
		var could []*agent
		for _, a := range all {
			if a.can && !a.busy {
				could = append(could, a)
			}
		}
		slices.SortStableFunc(could, func(a, b *agent) int { // and then the first that connected
			has := func(a *agent) int {
				if a.priority == nil {
					return -100
				}
				return *a.priority
			}
			return cmp.Or(a.free.Compare(b.free), cmp.Compare(has(b), has(a)), cmp.Compare(b.succeeded, a.succeeded))
		})
		want := "nobody"
		if len(could) > 0 {
			want = fmt.Sprint(could[0].name, " after ", could[0].free.Sub(made))
			if could[0].free.After(made) {
				pauses++
			}
			if len(could) > 1 && could[1].free.Equal(could[0].free) {
				ties++
			}
		}

		w.Do(write.HarnessActor, runners.Scripted[builddomain.Outcome]{Runner: "ci-*"})
		acme.Build("p", "main", "HEAD", "Try")
		w.Wait(time.Hour).User("late@acme.test", "Late")
		if err := w.Err(); err != nil {
			t.Fatal(err)
		}
		got := "nobody"
		for _, wr := range w.All() {
			if wr.Type() == builddomain.TypeJobAccepted && wr.Seq > w.Writes()[len(w.Writes())-2].Seq {
				got = fmt.Sprint(builddomain.AgentName("acme", wr.Actor), " after ", wr.At.Sub(made))
			}
		}
		if got != want {
			t.Errorf("seed %d: %s has it, want %s", seed, got, want)
		}
	}
	if pauses < 5 || ties < 20 {
		t.Errorf("%d waited for a pause, and %d were between agents that were free at once", pauses, ties)
	}
}
