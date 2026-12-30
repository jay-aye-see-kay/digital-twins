package server

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/appkey"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const (
	queueAPI  = "/repos/acme/api"
	landerApp = "lander" // tests what a merge queue builds
	landerMay = `{"checks":"write","contents":"read","merge_queues":"read","metadata":"read","pull_requests":"read"}`
)

// queueHooks is acme/api, whose main has a merge queue that asks for the check test,
// and the App lander on it, whose token h.token is.
type queueHooks struct {
	*pullHooks
	ruleset string
}

func queueRules(method string, extra string) string {
	return fmt.Sprintf(`{"name":"queue","enforcement":"active","conditions":{"ref_name":{"include":["~DEFAULT_BRANCH"],"exclude":[]}},"bypass_actors":[{"actor_id":1,"actor_type":"OrganizationAdmin","bypass_mode":"always"}],"rules":[%s
		{"type":"merge_queue","parameters":{"check_response_timeout_minutes":60,"grouping_strategy":"ALLGREEN","max_entries_to_build":5,"max_entries_to_merge":5,"merge_method":%q,"min_entries_to_merge":1,"min_entries_to_merge_wait_minutes":5}}]}`, extra, method)
}

const testRequired = `{"type":"required_status_checks","parameters":{"strict_required_status_checks_policy":false,"required_status_checks":[{"context":"test"}]}},`

func (h *queueHooks) register(slug, may, events, url string) string {
	h.t.Helper()
	h.f.tell(eventlog.By("owen", orgdomain.AppRegistered{Slug: slug, Name: slug, Owner: "acme", ClientID: world.WriterClientID(slug), URL: "https://acme.test/" + slug, PublicKey: appkey.PublicPEM(appkey.For(slug)), Permissions: twintest.JSON[map[string]string](h.t, may), Webhook: &orgdomain.Webhook{URL: url, ContentType: orgdomain.HookJSON, Secret: world.ReviewerHookSecret}, Events: twintest.JSON[[]string](h.t, events)}))
	h.f.tell(eventlog.By("owen", orgdomain.AppInstalled{App: slug, Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"api"}, Permissions: twintest.JSON[map[string]string](h.t, may)}))
	return issuerOn(h.t, h.f).Token(slug, world.Org, apptest.Ask{}).Token
}

func newQueueHooks(t *testing.T, hookURL, events string) *queueHooks {
	t.Helper()
	h := &queueHooks{pullHooks: newPullHooks(t, world.ReviewerHookURL)}
	h.token = h.register(landerApp, landerMay, events, hookURL)
	h.ruleset = idOf(h.rest(world.Owner, http.MethodPost, queueAPI+"/rulesets", queueRules("SQUASH", testRequired)))
	return h
}

// open opens a pull request that changes a file, approved, and is its number and head.
func (h *queueHooks) open(branch, file string) (number int, head string) {
	h.t.Helper()
	main := fmt.Sprint(asObject(h.rest(world.Alice, http.MethodGet, queueAPI+"/git/ref/heads/main", "")["object"])["sha"])
	h.rest(world.Alice, http.MethodPost, queueAPI+"/git/refs", fmt.Sprintf(`{"ref":"refs/heads/%s","sha":%q}`, branch, main))
	h.rest(world.Alice, http.MethodPut, queueAPI+"/contents/"+file, fmt.Sprintf(`{"message":"Add %s","content":"eAo=","branch":%q}`, branch, branch))
	p := h.rest(world.Alice, http.MethodPost, queueAPI+"/pulls", fmt.Sprintf(`{"title":"Add %[1]s","base":"main","head":%[1]q}`, branch))
	n, _ := p["number"].(float64)
	h.rest(world.Bob, http.MethodPost, fmt.Sprintf("%s/pulls/%v/reviews", queueAPI, n), `{"event":"APPROVE"}`)
	return int(n), fmt.Sprint(asObject(p["head"])["sha"])
}

func (h *queueHooks) enqueue(login string, number int) {
	h.t.Helper()
	h.f.tell(eventlog.By(login, prdomain.PREnqueued{Repo: "acme/api", Number: number}))
}

func (h *queueHooks) report(sha, state string) {
	h.t.Helper()
	h.rest(world.Bob, http.MethodPost, queueAPI+"/statuses/"+sha, fmt.Sprintf(`{"context":"test","state":%q}`, state))
}

// groups are the commits of the queue's branches, by pull request.
func (h *queueHooks) groups() map[int]string {
	h.t.Helper()
	var refs []map[string]any
	readerDecode(h.t, h.f.do(http.MethodGet, queueAPI+"/git/matching-refs/heads/gh-readonly-queue/main/", h.token, ""), http.StatusOK, &refs)
	out := map[int]string{}
	for _, ref := range refs {
		var number int
		if _, err := fmt.Sscanf(fmt.Sprint(ref["ref"]), "refs/heads/gh-readonly-queue/main/pr-%d-", &number); err != nil {
			h.t.Fatal(err)
		}
		out[number] = fmt.Sprint(asObject(ref["object"])["sha"])
	}
	return out
}

func (h *queueHooks) main() string {
	h.t.Helper()
	return fmt.Sprint(asObject(h.rest(world.Alice, http.MethodGet, queueAPI+"/git/ref/heads/main", "")["object"])["sha"])
}

// TestAppLandsAMergeQueue is an App that is the CI of a repository with a merge queue,
// driven by its webhook alone: it runs its check on a pull request's head as that is
// opened, and on the commit of each group that merge_group asks it to test. Two pull
// requests are queued, and both land, with no other help. A third fails its group's
// check, and is out of the queue. A handler that ignored merge_group would have none
// land, as GitHub's docs warn. Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#merge_group
// https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/configuring-pull-request-merges/managing-a-merge-queue
func TestAppLandsAMergeQueue(t *testing.T) {
	t.Parallel()
	app := newHookApp(t)
	h := newQueueHooks(t, app.srv.URL, `["merge_group","pull_request"]`)
	origin, verdict := h.f.srv.URL, "success"
	asked := "" // the last commit it was asked to test
	var left []string
	app.on(func(_ http.ResponseWriter, _ *http.Request, name string, p hookPayload) {
		check := func(sha, conclusion string) {
			var run struct{ ID int64 }
			app.call(http.MethodPost, origin+queueAPI+"/check-runs", h.token, fmt.Sprintf(`{"name":"test","head_sha":%q,"status":"in_progress"}`, sha), http.StatusCreated, &run)
			app.call(http.MethodPatch, fmt.Sprintf("%s%s/check-runs/%d", origin, queueAPI, run.ID), h.token, fmt.Sprintf(`{"conclusion":%q}`, conclusion), http.StatusOK, nil)
		}
		switch name {
		case "pull_request opened":
			check(p.PullRequest.Head.SHA, "success")
		case "merge_group checks_requested":
			var ref struct{ Object struct{ SHA string } }
			app.call(http.MethodGet, origin+queueAPI+"/git/"+strings.Replace(p.MergeGroup.HeadRef, "refs/", "ref/", 1), h.token, "", http.StatusOK, &ref)
			if ref.Object.SHA != p.MergeGroup.HeadSHA {
				t.Errorf("%s is at %s, and the group's commit is %s", p.MergeGroup.HeadRef, ref.Object.SHA, p.MergeGroup.HeadSHA)
			}
			asked = p.MergeGroup.HeadSHA
			check(asked, verdict)
		case "pull_request dequeued":
			left = append(left, fmt.Sprintf("#%d %s", p.PullRequest.Number, p.Reason))
		}
	})
	received := func() []string { // but for the checks it reports itself
		return slices.DeleteFunc(app.received(), func(name string) bool { return strings.HasPrefix(name, "check_") })
	}
	numbers := make([]int, 3)
	for i := range numbers {
		numbers[i], _ = h.open(fmt.Sprintf("landing-%d", i), fmt.Sprintf("landing-%d.txt", i))
	}
	deliver(t, h.f, "")
	app.received()

	h.enqueue(world.Alice, numbers[0])
	h.enqueue(world.Bob, numbers[1])
	out := deliver(t, h.f, "")
	if want := []string{
		"pull_request enqueued", "merge_group checks_requested", "pull_request enqueued", "merge_group checks_requested",
		"pull_request closed", "pull_request dequeued", "merge_group destroyed", "pull_request closed", "pull_request dequeued", "merge_group destroyed",
	}; !out.Settled || !slices.Equal(received(), want) {
		t.Errorf("the App was told otherwise than %q (settled %v)", want, out.Settled)
	}
	for i, by := range []string{world.Alice, world.Bob} {
		if p := h.pull("acme/api", numbers[i]); p["merged"] != true || asObject(p["merged_by"])["login"] != by {
			t.Errorf("#%d: merged %v by %v", numbers[i], p["merged"], p["merged_by"])
		}
	}
	if now := h.main(); now != asked {
		t.Errorf("main is at %s, and the last group's commit is %s", now, asked)
	}
	verdict = "failure"
	h.enqueue(world.Alice, numbers[2])
	deliver(t, h.f, "")
	want := []string{fmt.Sprintf("#%d MERGE", numbers[0]), fmt.Sprintf("#%d MERGE", numbers[1]), fmt.Sprintf("#%d CI_FAILURE", numbers[2])}
	if p := h.pull("acme/api", numbers[2]); p["merged"] != false || !slices.Equal(left, want) || len(h.groups()) != 0 {
		t.Errorf("left the queue: %q, want %q; the third is merged %v; groups %v", left, want, p["merged"], h.groups())
	}
}

// told runs a step and is what the App lander is owed, in short, each payload checked
// against the APIs' answers now.
func (h *queueHooks) told(step func()) []string {
	h.t.Helper()
	seq := h.f.twin.Status().Seq
	step()
	owed := slices.DeleteFunc(owedAfter(h.t, h.f, seq), func(d deliveryJSON) bool {
		return d.App != landerApp || d.Event == "check_run" || d.Event == "check_suite" && d.State != "withheld"
	})
	out := make([]string, 0, len(owed))
	last := map[any]deliveryJSON{}
	for _, d := range owed {
		name := strings.TrimSpace(d.Event + " " + d.Action)
		if d.State == "withheld" {
			_, question, _ := strings.Cut(d.Reason, "(open question ")
			out = append(out, name+" "+strings.TrimSuffix(question, ")"))
			continue
		}
		body := decodeBody(h.t, d)
		sender := strings.TrimSuffix(fmt.Sprint(asObject(body["sender"])["login"]), "[bot]")
		switch d.Event {
		case "pull_request":
			name += fmt.Sprintf(" #%v", body["number"])
			last[body["number"]] = d
		case "push":
			name += " " + shortRef(strings.TrimPrefix(fmt.Sprint(body["ref"]), "refs/heads/"))
			did := slices.DeleteFunc([]string{" created", " deleted", " forced"}, func(did string) bool { return body[did[1:]] != true })
			name += strings.Join(did, "")
			name += fmt.Sprintf(" of %d", len(list(body["commits"])))
			if pusher := asObject(body["pusher"])["name"]; pusher != asObject(body["sender"])["login"] {
				h.t.Errorf("%s: pushed by %v, sent by %v", name, pusher, sender)
			}
		case "merge_group":
			name += " " + h.group(body)
		}
		if why, ok := body["reason"]; ok {
			name += fmt.Sprintf(" %v", why)
		}
		out = append(out, name+" by "+sender)
	}
	for number, d := range last {
		samePull(h.t, d, h.pull("acme/api", number))
	}
	return out
}

// shortRef cuts the parent off the name of a group's branch.
func shortRef(name string) string {
	group, ok := strings.CutPrefix(name, "gh-readonly-queue/main/pr-")
	if !ok {
		return name
	}
	number, _, _ := strings.Cut(group, "-")
	return "group " + number
}

// group checks a merge_group's commit against REST's and is its pull request.
func (h *queueHooks) group(body map[string]any) string {
	h.t.Helper()
	g := asObject(body["merge_group"])
	head := asObject(g["head_commit"])
	var c map[string]any
	readerDecode(h.t, h.f.do(http.MethodGet, fmt.Sprintf("%s/git/commits/%v", queueAPI, g["head_sha"]), h.token, ""), http.StatusOK, &c)
	parents := list(c["parents"])
	number, _, _ := strings.Cut(strings.TrimPrefix(fmt.Sprint(g["head_ref"]), "refs/heads/gh-readonly-queue/main/pr-"), "-")
	if head["id"] != g["head_sha"] || head["tree_id"] != asObject(c["tree"])["sha"] || head["message"] != c["message"] ||
		asObject(head["author"])["email"] != asObject(c["author"])["email"] || head["timestamp"] != asObject(c["committer"])["date"] {
		h.t.Errorf("#%s: head_commit %v, and REST's %v", number, head, c)
	}
	if g["base_ref"] != "refs/heads/main" || len(parents) == 0 || parents[0]["sha"] != g["base_sha"] || !strings.HasSuffix(fmt.Sprint(g["head_ref"]), "-"+fmt.Sprint(g["base_sha"])) {
		h.t.Errorf("#%s: on %v at %v as %v, whose parents are %v", number, g["base_ref"], g["base_sha"], g["head_ref"], parents)
	}
	return number
}

// TestMergeQueueWebhooks is a merge queue as an App is told of it, step by step: what
// each way out of it sends, in order and by whom, a group built again, and one push of
// main for two that land. Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#merge_group
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#pull_request
func TestMergeQueueWebhooks(t *testing.T) { //nolint:funlen // one queue, step by step
	t.Parallel()
	h := newQueueHooks(t, world.ReviewerHookURL, `["create","delete","merge_group","pull_request","push"]`)
	n := make([]int, 5)
	for i := range n {
		var head string
		n[i], head = h.open(fmt.Sprintf("queued-%d", i), fmt.Sprintf("queued-%d.txt", i))
		h.report(head, "success")
	}
	const bot = " by github-merge-queue"
	at := func(format string, i int) string { return fmt.Sprintf(format, n[i]) }
	made := func(i int, front bool) (push, group string) {
		push = "push W51"
		if front {
			push = at("push group %d created of 1", i) + bot
		}
		return push, at("merge_group checks_requested %d", i) + bot
	}
	gone := func(i int, why string) (push, group string) {
		return at("push group %d deleted of 0", i) + bot, at("merge_group destroyed %d ", i) + why + bot
	}
	const suite, create, del = "check_suite requested W36", "create Q70", "delete Q70"
	push0, asked0 := made(0, true)
	push1, asked1 := made(1, false)
	push2, asked2 := made(2, false)
	front1, _ := made(1, true)
	front2, _ := made(2, true)
	for _, step := range []struct {
		name string
		do   func()
		want func() []string
	}{
		{"one queued", func() { h.enqueue(world.Alice, n[0]) }, func() []string {
			return []string{push0, at("pull_request enqueued #%d by alice", 0), asked0, suite, create}
		}},
		{"one behind it", func() { h.enqueue(world.Bob, n[1]) }, func() []string {
			return []string{push1, at("pull_request enqueued #%d by bob", 1), asked1, suite, create}
		}},
		{"and another", func() { h.enqueue(world.Alice, n[2]) }, func() []string {
			return []string{push2, at("pull_request enqueued #%d by alice", 2), asked2, suite, create}
		}},
		{"a check behind the front passes", func() { h.report(h.groups()[n[2]], "success") }, func() []string { return nil }},
		{"the front's fails", func() { h.report(h.groups()[n[0]], "failure") }, func() []string {
			d0, g0 := gone(0, "dequeued")
			d1, g1 := gone(1, "invalidated")
			d2, g2 := gone(2, "invalidated")
			return []string{d0, d1, d2, front1, push2, at("pull_request dequeued #%d CI_FAILURE", 0) + bot, g0, g1, g2, asked1, asked2, suite, suite, create, create, del, del, del}
		}},
		{"the front is dequeued", func() {
			h.f.tell(eventlog.By("bob", prdomain.PRDequeued{Repo: "acme/api", Number: n[1]}))
		}, func() []string {
			d1, g1 := gone(1, "dequeued")
			d2, g2 := gone(2, "invalidated")
			return []string{d1, d2, front2, at("pull_request dequeued #%d MANUAL by bob", 1), g1, g2, asked2, suite, create, del, del}
		}},
		{"an owner merges past the queue", func() {
			h.rest(world.Owner, http.MethodPut, fmt.Sprintf("%s/pulls/%d/merge", queueAPI, n[2]), `{"merge_method":"squash"}`)
		}, func() []string {
			d2, g2 := gone(2, "dequeued")
			return []string{"push main of 1 by owen", d2, at("pull_request closed #%d by owen", 2), at("pull_request dequeued #%d ALREADY_MERGED", 2) + bot, g2, del}
		}},
		{"two more", func() { h.enqueue(world.Alice, n[3]); h.enqueue(world.Alice, n[4]) }, func() []string {
			front3, asked3 := made(3, true)
			push4, asked4 := made(4, false)
			return []string{front3, at("pull_request enqueued #%d by alice", 3), asked3, suite, create, push4, at("pull_request enqueued #%d by alice", 4), asked4, suite, create}
		}},
		{"both pass", func() {
			groups := h.groups()
			h.report(groups[n[4]], "success")
			h.report(groups[n[3]], "success")
		}, func() []string {
			d3, g3 := gone(3, "merged")
			d4, g4 := gone(4, "merged")
			return []string{
				"push main of 2" + bot, d3, d4,
				at("pull_request closed #%d", 3) + bot, at("pull_request dequeued #%d MERGE", 3) + bot,
				at("pull_request closed #%d", 4) + bot, at("pull_request dequeued #%d MERGE", 4) + bot, g3, g4, del, del,
			}
		}},
		{"nobody reports", func() {
			h.enqueue(world.Alice, n[0])
			h.f.do(http.MethodPost, "/__control/clock", "", `{"advance":"2h"}`)
			h.token = issuerOn(t, h.f).Token(landerApp, world.Org, apptest.Ask{}).Token // the first is over
		}, func() []string {
			d0, g0 := gone(0, "dequeued")
			return []string{push0, at("pull_request enqueued #%d by alice", 0), asked0, suite, create, d0, at("pull_request dequeued #%d CI_TIMEOUT", 0) + bot, g0, del}
		}},
		{"the queue is turned off", func() {
			h.enqueue(world.Alice, n[1])
			h.rest(world.Owner, http.MethodDelete, queueAPI+"/rulesets/"+h.ruleset, "")
		}, func() []string {
			d1, g1 := gone(1, "dequeued")
			return []string{front1, at("pull_request enqueued #%d by alice", 1), asked1, suite, create, d1, at("pull_request dequeued #%d QUEUE_CLEARED", 1) + bot, g1, del}
		}},
	} {
		if got, want := h.told(step.do), step.want(); !slices.Equal(got, want) {
			t.Errorf("%s: told\n%s\nwant\n%s", step.name, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}

// TestMergeQueueWebhookAudience: merge_group is an App's alone, one that may read
// merge queues. Not a recording.
func TestMergeQueueWebhookAudience(t *testing.T) {
	t.Parallel()
	h := newQueueHooks(t, world.ReviewerHookURL, `["merge_group"]`)
	h.register("quiet", landerMay, `["push"]`, world.ReviewerHookURL)
	refused := func(name string, d eventlog.Draft, words ...string) {
		t.Helper()
		if said := h.f.refusal(d); slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(said, w) }) {
			t.Errorf("%s: %s", name, said)
		}
	}
	refused("an App without the permission", eventlog.By("owen", orgdomain.AppRegistered{Slug: "unable", Name: "Unable", Owner: "acme", Permissions: map[string]string{"checks": "write", "metadata": "read"}, Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:9/a", ContentType: orgdomain.HookJSON}, Events: []string{"merge_group"}}), "merge_queues: read")
	hook := orgdomain.Webhook{URL: "http://127.0.0.1:9/own", ContentType: orgdomain.HookJSON}
	for name, on := range map[string]func(events ...string) eventlog.Payload{
		"a repository's": func(events ...string) eventlog.Payload {
			return orgdomain.RepoWebhookCreated{Repo: "acme/api", Webhook: hook, Events: events}
		},
		"an organisation's": func(events ...string) eventlog.Payload {
			return orgdomain.OrgWebhookCreated{Org: "acme", Webhook: hook, Events: events}
		},
	} {
		refused(name, eventlog.By("owen", on("merge_group")), "can't subscribe", "merge_group")
		h.f.tell(eventlog.By("owen", on("*")))
	}
	number, head := h.open("queued", "queued.txt")
	h.report(head, "success")
	seq := h.f.twin.Status().Seq
	h.enqueue(world.Alice, number)
	var got []string
	for _, d := range owedAfter(t, h.f, seq) {
		if d.Event == "merge_group" || d.Action == "enqueued" {
			got = append(got, strings.TrimSpace(d.App+" "+d.Event+" "+d.Action+" "+d.State))
		}
	}
	if want := []string{"pull_request enqueued owed", "pull_request enqueued owed", "lander merge_group checks_requested owed"}; !slices.Equal(got, want) {
		t.Errorf("told %q, want %q", got, want)
	}
}

// TestMergeQueueWebhookMethods: what a group's own push has by the queue's method. One
// of a merge commit has the head's commits too, which its branch had already (W51). A
// queue that asks for no check lands at once, in an event of its own. Not a recording.
func TestMergeQueueWebhookMethods(t *testing.T) {
	t.Parallel()
	for method, push := range map[string]string{"MERGE": "push W51", "REBASE": "push group %d created of 1 by github-merge-queue"} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()
			h := newQueueHooks(t, world.ReviewerHookURL, `["merge_group","push"]`)
			h.rest(world.Owner, http.MethodPut, queueAPI+"/rulesets/"+h.ruleset, queueRules(method, ""))
			number, _ := h.open("queued", "queued.txt")
			const bot = " by github-merge-queue"
			commits := map[string]int{"MERGE": 2, "REBASE": 1}[method]
			at := func(format string) string {
				if !strings.Contains(format, "%d") {
					return format
				}
				return fmt.Sprintf(format, number)
			}
			got := h.told(func() { h.enqueue(world.Alice, number) })
			if want := []string{
				at(push), at("merge_group checks_requested %d") + bot, "check_suite requested W36",
				fmt.Sprintf("push main of %d", commits) + bot, at("push group %d deleted of 0") + bot, at("merge_group destroyed %d merged") + bot,
			}; !slices.Equal(got, want) {
				t.Errorf("told\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}
