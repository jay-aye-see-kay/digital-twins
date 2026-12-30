package server

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// queueStep is something done to a queue, and what the App lander is owed for it.
type queueStep struct {
	name string
	do   func()
	want func() []string
}

func (h *queueHooks) steps(steps []queueStep) {
	h.t.Helper()
	for _, step := range steps {
		if got, want := h.told(step.do), step.want(); !slices.Equal(got, want) {
			h.t.Errorf("%s: told\n%s\nwant\n%s", step.name, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}

const (
	byBot   = " by github-merge-queue"
	asksFor = "merge_group checks_requested %d" + byBot
)

// TestMergeQueueJumpWebhooks: one that jumps the queue has every group destroyed, as
// invalidated, and built again, so a CI is asked for each once more. Under HEADGREEN
// a failure in front takes nothing out and sends nothing while one behind it may pass,
// and a landing is one push of main, the ones that failed or never reported in it.
// Then a failure that nothing can save is out, by the bot, whoever reported it, and so
// is one that passed and has lost its approval.
// Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#merge_group
// https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/configuring-pull-request-merges/managing-a-merge-queue
func TestMergeQueueJumpWebhooks(t *testing.T) {
	t.Parallel()
	h := newQueueHooks(t, world.ReviewerHookURL, `["merge_group","pull_request","push"]`)
	h.rest(world.Owner, http.MethodPut, queueAPI+"/rulesets/"+h.ruleset, strings.Replace(queueRules("SQUASH", testRequired), "ALLGREEN", "HEADGREEN", 1))
	n := make([]int, 3)
	for i := range n {
		var head string
		n[i], head = h.open(fmt.Sprintf("queued-%d", i), fmt.Sprintf("queued-%d.txt", i))
		h.report(head, "success")
	}
	const suite, pushed, gone = "check_suite requested W36", "push group %d created of 1" + byBot, "push group %d deleted of 0" + byBot
	at := func(format string, i int) string { return fmt.Sprintf(format, n[i]) }
	destroyed := func(i int, why string) string { return at("merge_group destroyed %d ", i) + why + byBot }
	h.enqueue(world.Alice, n[0])
	h.enqueue(world.Bob, n[1])
	h.steps([]queueStep{
		{"an owner jumps", func() {
			h.f.tell(eventlog.By("owen", prdomain.PREnqueued{Repo: "acme/api", Number: n[2], Jump: true}))
		}, func() []string {
			return []string{
				at(gone, 0), at(gone, 1), at(pushed, 2), "push W51", "push W51", at("pull_request enqueued #%d by owen", 2),
				destroyed(0, "invalidated"), destroyed(1, "invalidated"), at(asksFor, 2), at(asksFor, 0), at(asksFor, 1), suite, suite, suite,
			}
		}},
		{"the front fails", func() { h.report(h.groups()[n[2]], "failure") }, func() []string { return nil }},
		{"the one behind it passes", func() { h.report(h.groups()[n[0]], "success") }, func() []string {
			return []string{
				"push main of 2" + byBot, at(gone, 2), at(gone, 0),
				at("pull_request closed #%d", 0) + byBot, at("pull_request dequeued #%d MERGE", 0) + byBot,
				at("pull_request closed #%d", 2) + byBot, at("pull_request dequeued #%d MERGE", 2) + byBot,
				destroyed(2, "merged"), destroyed(0, "merged"),
			}
		}},
		{"the last fails", func() { h.report(h.groups()[n[1]], "failure") }, func() []string {
			return []string{at(gone, 1), at("pull_request dequeued #%d CI_FAILURE", 1) + byBot, destroyed(1, "dequeued")}
		}},
		{"it is queued again, and passes with its approval gone", func() {
			h.enqueue(world.Bob, n[1])
			reviews := h.as(world.Token(world.Owner))
			path := fmt.Sprintf("%s/pulls/%d/reviews", queueAPI, n[1])
			review := reviews.list(reviews.do(http.MethodGet, path, ""))[0]
			h.rest(world.Owner, http.MethodPut, fmt.Sprintf("%s/%.0f/dismissals", path, review["id"]), `{"message":"Look again"}`)
			h.report(h.groups()[n[1]], "success")
		}, func() []string {
			return []string{
				at(pushed, 1), at("pull_request enqueued #%d by bob", 1), at(asksFor, 1), suite,
				at(gone, 1), at("pull_request dequeued #%d BRANCH_PROTECTIONS", 1) + byBot, destroyed(1, "dequeued"),
			}
		}},
	})
}

// TestAutoMergeEnqueuesWebhooks: a pull request that waits by auto-merge is added to
// the queue as its check passes, and enqueued is sent by who enabled auto-merge, not
// by who reported. Whether auto_merge_disabled is sent too is withheld by name (Q83).
// One that is ready is queued as it is enabled, with no auto-merge to end. Offline and
// believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#pull_request
// https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/incorporating-changes-from-a-pull-request/merging-a-pull-request-with-a-merge-queue
func TestAutoMergeEnqueuesWebhooks(t *testing.T) {
	t.Parallel()
	h := newQueueHooks(t, world.ReviewerHookURL, `["merge_group","pull_request"]`)
	h.rest(world.Owner, http.MethodPatch, queueAPI, `{"allow_auto_merge":true}`)
	enable := func(number int) {
		h.mutate(fmt.Sprintf(`enablePullRequestAutoMerge(input: {pullRequestId: "%v"})`, h.pull("acme/api", number)["node_id"]))
	}
	waits, head := h.open("waits", "waits.txt")
	ready, passed := h.open("ready", "ready.txt")
	h.report(passed, "success")
	at := fmt.Sprintf
	h.steps([]queueStep{
		{"alice enables it on one that waits", func() { enable(waits) }, func() []string { return []string{at("pull_request auto_merge_enabled #%d by alice", waits)} }},
		{"bob reports", func() { h.report(head, "success") }, func() []string {
			return []string{at("pull_request enqueued #%d by alice", waits), "pull_request auto_merge_disabled Q83", at(asksFor, waits), "check_suite requested W36"}
		}},
		{"alice enables it on one that is ready", func() { enable(ready) }, func() []string {
			return []string{at("pull_request enqueued #%d by alice", ready), at(asksFor, ready), "check_suite requested W36"}
		}},
	})
}
