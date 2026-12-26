package server_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest/restdesc"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

const (
	all       = "all" // the token with every scope
	pipelines = "/v2/organizations/acme/pipelines"
	repo      = "git@github.com:acme-inc/my-pipeline.git"
)

// pipedFixture is a twin with two clusters and a pipeline.
type pipedFixture struct {
	*fixture

	linux, small string // the addresses of the cluster Linux, and of its queue small
	linuxID      string
}

func piped(t *testing.T) pipedFixture {
	t.Helper()
	w := base().
		Do(alice, orgdomain.APITokenIssued{Token: all, User: alice, Organization: "acme", Description: "All", Scopes: orgdomain.Scopes()}).
		Do(alice, orgdomain.APITokenIssued{Token: "reads", User: alice, Organization: "acme", Description: "Reads", Scopes: []string{"read_pipelines", "read_clusters"}}).
		Do(eventlog.HarnessActor, orgdomain.RateLimitsSet{Organization: "acme", REST: new(10000), RESTUser: new(10000)}).
		Do(alice, pipedomain.ClusterCreated{Organization: "acme", Name: "Linux", Description: new("Ours"), Emoji: new(":penguin:"), Color: new("#FFE0F1")}).
		Do(alice, pipedomain.ClusterCreated{Organization: "acme", Name: "apple"}).
		Do(alice, pipedomain.QueueCreated{Organization: "acme", Cluster: "Linux", Key: "small", Description: new("Small ones")}).
		Do(alice, pipedomain.ClusterUpdated{Organization: "acme", Cluster: "Linux", DefaultQueue: "small"}).
		Do(bob, pipedomain.ClusterCreated{Organization: "other", Name: "Theirs"}).
		Do(alice, pipedomain.PipelineCreated{Organization: "acme", Name: "First", Cluster: "Linux", Repository: repo, Configuration: "steps: []"})
	w.TheOrganization("acme", alice).Agent("ci-1", "Linux")
	h := pipedFixture{fixture: serve(t, w, manual(t))}
	for _, c := range h.ask("clusters/list-clusters", "/v2/organizations/acme/clusters", all, http.StatusOK).list(t) {
		if c["name"] == "Linux" {
			h.linuxID, _ = c["id"].(string)
		}
	}
	h.linux = "/v2/organizations/acme/clusters/" + h.linuxID
	id, _ := h.ask("queues/list-queues", h.linux+"/queues", all, http.StatusOK).list(t)[0]["id"].(string)
	h.small = h.linux + "/queues/" + id
	return h
}

func (a answer) list(t *testing.T) []map[string]any {
	t.Helper()
	var v []map[string]any
	if err := json.Unmarshal([]byte(a.raw), &v); err != nil {
		t.Fatalf("%v in %s", err, a.raw)
	}
	return v
}

// each is a field of every body of a list.
func (a answer) each(t *testing.T, field string) string {
	t.Helper()
	list := a.list(t)
	out := make([]string, len(list))
	for i, v := range list {
		out[i] = fmt.Sprint(v[field])
	}
	return strings.Join(out, " ")
}

// body is a pipeline's creation, with fields changed or, if nil, taken out.
func (h pipedFixture) body(change map[string]any) string {
	fields := map[string]any{"name": "New", "cluster_id": h.linuxID, "repository": repo, "configuration": "steps: [{command: make}]"}
	maps.Copy(fields, change)
	maps.DeleteFunc(fields, func(_ string, v any) bool { return v == nil })
	data, err := json.Marshal(fields)
	if err != nil {
		h.t.Fatal(err)
	}
	return string(data)
}

// TestPipelineOfThePage makes the pipeline of the page's example, with its body, and
// has its answer: every field, in the page's words but for what is the twin's own to
// choose (https://buildkite.com/docs/apis/rest-api/pipelines#create-a-yaml-pipeline).
func TestPipelineOfThePage(t *testing.T) {
	t.Parallel()
	h := piped(t)
	const configuration = "env:\n \"FOO\": \"bar\"\nsteps:\n - command: \"script/release.sh\"\n   \"name\": \"Build :package:\""
	got := h.tell("pipelines/create-pipeline", pipelines, all, h.body(map[string]any{"name": "My Pipeline X", "configuration": configuration}), http.StatusCreated)
	o := got.object(t)
	id, _ := o["id"].(string)
	provider, _ := o["provider"].(map[string]any)
	webhook, _ := provider["webhook_url"].(string)
	badge, _ := o["badge_url"].(string)
	createdBy, err := json.Marshal(o["created_by"])
	if err != nil {
		t.Fatal(err)
	}
	if len(strings.TrimPrefix(webhook, h.url+"/deliver/")) != 50 || len(badge) != len("https://badge.buildkite.com/05bf6d997d16c993ae6180ed7d85d29c9be8f8d8f37ac96477.svg") || strings.Contains(webhook, badge[28:78]) {
		t.Errorf("its secrets: %s, %s", webhook, badge)
	}
	if user := h.ask("user/get-current-user", "/v2/user", all, http.StatusOK); !sameJSON(t, user.raw, string(createdBy)) {
		t.Errorf("made by %s, want %s", createdBy, user.raw)
	}
	want := `{"id":"` + id + `","graphql_id":"` + graphQL("Pipeline", id) + `","url":"` + h.url + pipelines + `/my-pipeline-x","web_url":"https://buildkite.com/acme/my-pipeline-x",
		"name":"My Pipeline X","description":null,"slug":"my-pipeline-x","repository":"` + repo + `","cluster_id":"` + h.linuxID + `","pipeline_template_uuid":null,
		"branch_configuration":null,"default_branch":"main","skip_queued_branch_builds":false,"skip_queued_branch_builds_filter":null,
		"cancel_running_branch_builds":false,"cancel_running_branch_builds_filter":null,"allow_rebuilds":true,
		"provider":{"id":"github","settings":{"trigger_mode":"code","build_pull_requests":true,"pull_request_branch_filter_enabled":false,"skip_builds_for_existing_commits":false,
			"skip_pull_request_builds_for_existing_commits":true,"build_pull_request_ready_for_review":false,"build_pull_request_labels_changed":false,"build_pull_request_forks":false,
			"prefix_pull_request_fork_branch_names":true,"build_branches":true,"build_tags":false,"cancel_deleted_branch_builds":false,"publish_commit_status":true,
			"publish_commit_status_per_step":false,"separate_pull_request_statuses":false,"publish_blocked_as_pending":false,"use_step_key_as_commit_status":false,
			"filter_enabled":false,"repository":"acme-inc/my-pipeline"},"webhook_url":"` + webhook + `"},
		"builds_url":"` + h.url + pipelines + `/my-pipeline-x/builds","badge_url":"` + badge + `","created_by":` + string(createdBy) + `,
		"created_at":"2026-01-01T01:00:18.000Z","archived_at":null,"env":{"FOO":"bar"},
		"scheduled_builds_count":0,"running_builds_count":0,"scheduled_jobs_count":0,"running_jobs_count":0,"waiting_jobs_count":0,"visibility":"private","tags":null,
		"configuration":` + strconv.Quote(configuration) + `,
		"steps":[{"type":"script","name":"Build :package:","command":"script/release.sh","artifact_paths":null,"branch_configuration":null,"env":{},
			"timeout_in_minutes":null,"agent_query_rules":[],"concurrency":null,"parallelism":null}]}`
	if !sameJSON(t, got.raw, want) {
		t.Errorf("got\n%s\nwant\n%s", got.raw, want)
	}
	for _, path := range []string{"/my-pipeline-x", "/my-pipeline-x/"} {
		if again := h.ask("pipelines/get-pipeline", pipelines+path, all, http.StatusOK); again.raw != got.raw {
			t.Errorf("read back:\n%s", again.raw)
		}
	}
	events := h.twin.EventsAfter(h.twin.Status().Seq - 1)
	if p, ok := events[0].Payload.(pipedomain.PipelineCreated); !ok || events[0].Actor != alice || p.Slug != nil || p.Cluster != "Linux" || p.Configuration != configuration {
		t.Errorf("recorded as %+v", events[0])
	}
}

func graphQL(kind, id string) string {
	return base64.StdEncoding.EncodeToString([]byte(kind + "---" + id))
}

func sameJSON(t *testing.T, a, b string) bool {
	t.Helper()
	one, two := jsontext.Value(a), jsontext.Value(b)
	if err := errors.Join(one.Canonicalize(), two.Canonicalize()); err != nil {
		t.Fatal(err)
	}
	return bytes.Equal(one, two)
}

// TestConsumerManagesAPipeline is a backend that keeps a pipeline for a repository: it
// finds the cluster, makes the pipeline, follows the address it is given, changes it,
// puts it away and takes it back, and deletes it.
func TestConsumerManagesAPipeline(t *testing.T) {
	t.Parallel()
	h := piped(t)
	made := h.tell("pipelines/create-pipeline", pipelines, all, h.body(map[string]any{
		"name": "Web app", "description": "The app", "default_branch": "trunk", "tags": []string{":web:", "app"}, "branch_configuration": "trunk rel/*",
		"skip_queued_branch_builds": true, "skip_queued_branch_builds_filter": "!trunk", "cancel_running_branch_builds": true,
		"cancel_running_branch_builds_filter": nil, "allow_rebuilds": false, "emoji": ":web:", "color": "#FF5733", "visibility": "private",
		"default_command_step_timeout": 30, "maximum_command_step_timeout": 120, "clone_mirror_url": "",
		"provider_settings": map[string]any{"build_pull_request_forks": true, "trigger_mode": "none", "issue_comment_command_word": " /go ", "review_comment_command_word": " ", "commit_status_paused": true, "repository": "acme-inc/my-pipeline"},
	}), http.StatusCreated).object(t)
	wantFields(t, made, map[string]any{
		"slug": "web-app", "description": "The app", "default_branch": "trunk", "tags": []any{":web:", "app"}, "branch_configuration": "trunk rel/*",
		"skip_queued_branch_builds": true, "skip_queued_branch_builds_filter": "!trunk", "cancel_running_branch_builds": true, "cancel_running_branch_builds_filter": nil,
		"allow_rebuilds": false,
	})
	provider, _ := made["provider"].(map[string]any)
	shown, _ := provider["settings"].(map[string]any)
	wantFields(t, shown, map[string]any{"build_pull_request_forks": true, "trigger_mode": "none", "issue_comment_command_word": "/go", "review_comment_command_word": nil, "build_tags": false})
	if _, there := shown["commit_status_paused"]; there {
		t.Error("a setting that is read-only was kept")
	}

	url, _ := made["url"].(string)
	at := strings.TrimPrefix(url, h.url)
	patch := h.patch
	// One thing changed leaves the others.
	was := h.ask("pipelines/get-pipeline", at, all, http.StatusOK).object(t)
	now := patch(at, `{"provider_settings":{"build_tags":true},"skip_queued_branch_builds_filter":null,"env":{"IGNORED":"1"}}`)
	shown["build_tags"], was["provider"], was["skip_queued_branch_builds_filter"] = true, provider, nil
	wantFields(t, now, was)
	// The page's own example of an update.
	now = patch(at, `{"repository":"git@github.com:acme-inc/new-repo.git","configuration":"steps:\n  - command: \"new.sh\"\n    agents:\n    - \"myqueue=true\"","tags":["\\:terraform\\:","testing"],"steps":[{"type":"script"}]}`)
	list, _ := now["steps"].([]any)
	wantFields(t, list[0].(map[string]any), map[string]any{"type": "script", "name": nil, "command": "new.sh", "agent_query_rules": []any{"myqueue=true"}})             //nolint:forcetypeassert // or it fails
	if settings := now["provider"].(map[string]any)["settings"].(map[string]any); settings["repository"] != "acme-inc/new-repo" || settings["trigger_mode"] != "none" { //nolint:forcetypeassert // as above
		t.Errorf("its settings: %v", settings)
	}

	// Nothing to change is no event.
	before := h.twin.Status().Seq
	patch(at, ``)
	patch(at, `{"env":{}}`)
	if after := h.twin.Status().Seq; after != before {
		t.Errorf("%d events for no change", after-before)
	}

	// A new name brings a new slug, and the old address is gone.
	if now = patch(at, `{"name":"First!","cluster_id":null}`); now["slug"] != "first-1" || now["cluster_id"] != nil {
		t.Errorf("renamed: %v in %v", now["slug"], now["cluster_id"])
	}
	h.want(h.ask("pipelines/get-pipeline", at, all, http.StatusNotFound), `{"message":"No pipeline found"}`)
	at = pipelines + "/first-1"
	now = patch(at, `{"name":"Web","slug":"the-web"}`)
	at = pipelines + "/the-web"
	if again := patch(at, `{"name":"Web"}`); again["slug"] != "the-web" || now["name"] != "Web" { // which isn't new
		t.Errorf("told its own name: %v", again["slug"])
	}

	h.archives(at)
	h.ask("pipelines/delete-pipeline", at, all, http.StatusNoContent)
	h.ask("pipelines/delete-pipeline", at, all, http.StatusNotFound)
}

func (h pipedFixture) patch(at, body string) map[string]any {
	h.t.Helper()
	return h.tell("pipelines/update-pipeline", at, all, body, http.StatusOK).object(h.t)
}

// archives puts a pipeline away and takes it back.
func (h pipedFixture) archives(at string) {
	t := h.t
	t.Helper()
	if away := h.ask("pipelines/archive-pipeline", at+"/archive", all, http.StatusOK).object(t); away["archived_at"] != "2026-01-01T01:00:18.000Z" {
		t.Errorf("archived at %v", away["archived_at"])
	}
	h.want(h.ask("pipelines/archive-pipeline", at+"/archive", all, http.StatusUnprocessableEntity), `{"message":"Pipeline could not be archived."}`)
	h.tell("pipelines/update-pipeline", at, all, `{"description":"x"}`, http.StatusUnprocessableEntity)
	if back := h.ask("pipelines/unarchive-pipeline", at+"/unarchive", all, http.StatusOK).object(t); back["archived_at"] != nil {
		t.Errorf("unarchived, and archived at %v", back["archived_at"])
	}
	h.want(h.ask("pipelines/unarchive-pipeline", at+"/unarchive", all, http.StatusUnprocessableEntity), `{"message":"Pipeline could not be unarchived."}`)
}

func wantFields(t *testing.T, got, want map[string]any) {
	t.Helper()
	for name, v := range want {
		if !reflect.DeepEqual(got[name], v) {
			t.Errorf("%s is %v, want %v", name, got[name], v)
		}
	}
}

// TestWhatWasWrittenLoadsAsASeed: a log of what the API made is a seed that makes the
// same, IDs, slugs and secrets included.
func TestWhatWasWrittenLoadsAsASeed(t *testing.T) {
	t.Parallel()
	h := piped(t)
	h.tell("queues/create-queue", h.linux+"/queues", all, `{"key":"big"}`, http.StatusCreated)
	h.tell("queues/pause-queue", h.small+"/pause_dispatch", all, `{"note":"Why"}`, http.StatusOK)
	h.tell("pipelines/create-pipeline", pipelines, all, h.body(map[string]any{"name": "First?", "tags": []string{"a"}, "provider_settings": map[string]any{"build_tags": true}}), http.StatusCreated)
	h.tell("pipelines/update-pipeline", pipelines+"/first-1", all, `{"name":"Second","cluster_id":null,"branch_configuration":"main"}`, http.StatusOK)
	var log bytes.Buffer
	if err := h.twin.Save(&log); err != nil {
		t.Fatal(err)
	}
	again := load(t, log.Bytes(), manual(t))
	for _, path := range []string{pipelines, h.linux, h.linux + "/queues"} {
		was, is := h.send(http.MethodGet, path, "Bearer "+all, ""), again.send(http.MethodGet, path, "Bearer "+all, "")
		if is.status != http.StatusOK || strings.ReplaceAll(is.raw, again.url, h.url) != was.raw {
			t.Errorf("%s: %s\nwant\n%s", path, is.raw, was.raw)
		}
	}
}

func TestListPipelines(t *testing.T) {
	t.Parallel()
	h := piped(t)
	for _, name := range []string{"Ægir", "100% API", "API"} { // the last two differ from it in their slug alone
		h.tell("pipelines/create-pipeline", pipelines, all, h.body(map[string]any{"name": name, "slug": map[string]any{"Ægir": "aegir"}[name], "repository": "https://github.com/acme/" + map[bool]string{true: "API", false: "x"}[name == "API"]}), http.StatusCreated)
	}
	h.ask("pipelines/archive-pipeline", pipelines+"/api/archive", all, http.StatusOK)
	list := func(query string) answer {
		t.Helper()
		return h.ask("pipelines/list-pipelines", pipelines+query, "reads", http.StatusOK)
	}
	for query, want := range map[string]string{
		"":                       "api 100-percent-api aegir first", // the newest first, the archived one too
		"?name=api":              "api 100-percent-api",
		"?name=%C3%A6GI":         "aegir",
		"?name=100%25":           "100-percent-api",
		"?repository=ACME-INC":   "first",
		"?repository=/api":       "api",
		"?name=api&repository=x": "100-percent-api",
		"?name=":                 "api 100-percent-api aegir first",
		"?name=none":             "",
		"?per_page=2&page=2":     "aegir first",
	} {
		if got := list(query).each(t, "slug"); got != want {
			t.Errorf("%s: %s, want %s", query, got, want)
		}
	}
	first := "<" + h.url + pipelines + "?name=a&page=2&per_page=1>"
	if link := list("?name=a&per_page=1").header.Get("Link"); !strings.Contains(link, first+`; rel="next"`) || !strings.Contains(link, `rel="last"`) {
		t.Errorf("Link: %s", link)
	}
	// "only includes a webhook URL if the API access token has the write_pipelines scope"
	provider, _ := list("").list(t)[0]["provider"].(map[string]any)
	if provider["webhook_url"] != "" {
		t.Errorf("one who only reads is shown %v", provider["webhook_url"])
	}
}

// everyStep is a configuration with each kind of step.
const everyStep = `
env: {Z: "1", A: x, M: true, B: "", Y: 2}
agents: {queue: top}
steps:
  - commands: [a, b]
    label: Two
    env: {ONE: "1"}
    artifact_paths: [x/*, y/*]
    timeout_in_minutes: 10
    agents: {queue: deploy, os: linux}
  - wait
  - block: Deploy
  - block
  - input: Which?
  - plugins: [docker#v1]
`

// TestPipelineShowsItsSteps: each kind of step as the pages' examples have it, and the
// same bytes every time.
func TestPipelineShowsItsSteps(t *testing.T) {
	t.Parallel()
	h := piped(t)
	got := h.tell("pipelines/create-pipeline", pipelines, all, h.body(map[string]any{"configuration": everyStep}), http.StatusCreated)
	steps, err := json.Marshal(got.object(t)["steps"])
	if err != nil {
		t.Fatal(err)
	}
	const rest = `"branch_configuration":null,"concurrency":null,"parallelism":null`
	if want := `[{"type":"script","name":"Two","command":"a\nb","artifact_paths":"x/*;y/*","env":{"ONE":"1"},"timeout_in_minutes":10,"agent_query_rules":["queue=deploy","os=linux"],` + rest + `},
		{"type":"waiter"},{"type":"manual","label":"Deploy"},{"type":"manual"},{"type":"manual","label":"Which?"},
		{"type":"script","name":null,"artifact_paths":null,"env":{},"timeout_in_minutes":null,"agent_query_rules":[],` + rest + `}]`; !sameJSON(t, string(steps), want) {
		t.Errorf("its steps:\n%s\nwant\n%s", steps, want)
	}
	if !strings.Contains(got.raw, `"env":{"A":"x","B":"","M":true,"Y":2,"Z":"1"}`) {
		t.Errorf("its env: %s", got.raw)
	}
	for range 20 {
		if again := h.ask("pipelines/get-pipeline", pipelines+"/new", all, http.StatusOK); again.raw != got.raw {
			t.Fatalf("read again, it is\n%s\nand was\n%s", again.raw, got.raw)
		}
	}
}

type badPipeline struct {
	change map[string]any
	field  string // of the first error, or of the twin's own refusal
	code   string // empty for a 501
}

func badPipelines() []badPipeline {
	const blank, missing = "can't be blank", "Step configuration is missing, expected `steps: { yaml: \"...\" }`"
	return []badPipeline{
		{map[string]any{"name": nil}, "name", blank},
		{map[string]any{"name": " "}, "name", blank},
		{map[string]any{"name": "First"}, "name", "has already been taken"},
		{map[string]any{"name": "Tests"}, "name", "gives a slug that is reserved"},
		{map[string]any{"cluster_id": nil}, "cluster_id", blank},
		{map[string]any{"cluster_id": "Linux"}, "cluster_id", "is not a cluster of this organization"},
		{map[string]any{"repository": nil}, "repository", blank},
		{map[string]any{"configuration": nil}, "configuration", missing}, // the page's words
		{map[string]any{"configuration": "\n"}, "configuration", missing},
		{map[string]any{"configuration": "steps: ["}, "configuration", "malformed: "},
		{map[string]any{"slug": "first"}, "slug", "has already been taken"},
		{map[string]any{"slug": "_"}, "slug", "can only contain alphanumeric characters or dashes and cannot begin with a dash"},
		{map[string]any{"clone_mirror_url": "git@x:y"}, "clone_mirror_url", "can't be set, as clone mirrors aren't enabled for this organization"},
		{map[string]any{"visibility": "secret"}, "visibility", "is not included in the list"},
		{map[string]any{"provider_settings": map[string]any{"trigger_mode": "x"}}, "provider_settings.trigger_mode", "is not included in the list"},
		{map[string]any{"provider_settings": map[string]any{"issue_comment_command_word": "/bk review"}}, "provider_settings.issue_comment_command_word", "must be a single word"},
		{map[string]any{"tags": []any{"a", 1}}, "tags[1]", "must be a string"},

		{map[string]any{"configuration": "steps: [{if: x, command: y}]"}, "`configuration`: steps[0].if", ""},
		{map[string]any{"configuration": nil, "steps": []any{map[string]any{"type": "waiter"}}}, "`steps`", ""},
		{map[string]any{"env": map[string]any{"A": "b"}}, "`env`", ""},
		{map[string]any{"teams": map[string]any{}}, "`teams`", ""},
		{map[string]any{"pipeline_template_uuid": "x"}, "`pipeline_template_uuid`", ""},
		{map[string]any{"visibility": "public"}, "`visibility`", ""},
		{map[string]any{"repository": "git@gitlab.com:a/b"}, "`repository`", ""},
		{map[string]any{"name": "東京"}, "`name`: the page doesn't settle what slug its '東' gives: give a slug", ""},
		{map[string]any{"provider_settings": map[string]any{"repository": "acme/other"}}, "`provider_settings.repository`", ""},
	}
}

// TestBadPipelines: what a body says that a pipeline can't have.
func TestBadPipelines(t *testing.T) {
	t.Parallel()
	h := piped(t)
	before := h.twin.Status().Seq
	for _, c := range badPipelines() {
		if c.code == "" {
			got := h.tell("pipelines/create-pipeline", pipelines, all, h.body(c.change), http.StatusNotImplemented).object(t)
			if message := fmt.Sprint(got["message"]); !strings.HasPrefix(message, "not implemented: "+c.field) {
				t.Errorf("%v: %s", c.change, message)
			}
			continue
		}
		got := h.tell("pipelines/create-pipeline", pipelines, all, h.body(c.change), http.StatusUnprocessableEntity).object(t)
		errs, _ := got["errors"].([]any)
		first, _ := errs[0].(map[string]any)
		if code, _ := first["code"].(string); got["message"] != "Validation Failed" || first["field"] != c.field || !strings.HasPrefix(code, c.code) {
			t.Errorf("%v: %v", c.change, got)
		}
	}
	update := func(body string, status int) string {
		t.Helper()
		return h.tell("pipelines/update-pipeline", pipelines+"/first", all, body, status).raw
	}
	for _, steps := range []string{`[]`, `null`, `"x"`, `[{"type":"script","concurrency":null}]`} { // whatever is in them
		if got := update(`{"steps":`+steps+`}`, http.StatusUnprocessableEntity); !strings.Contains(got, `"errors":[{"field":"steps",`) {
			t.Errorf("steps alone: %s", got)
		}
	}
	update(`{"pipeline_template_uuid":"x"}`, http.StatusNotImplemented)
	update(`{"cluster_id":"x"}`, http.StatusUnprocessableEntity)
	update(`{"configuration":""}`, http.StatusUnprocessableEntity)
	update(`{"pipeline_template_uuid":null}`, http.StatusOK) // it has none
	if after := h.twin.Status().Seq; after != before {
		t.Errorf("refusals made %d events", after-before)
	}
}

// TestAPipelineCanBeSentBack: a client that reads a pipeline, and sends what it read
// of its steps and settings, changes nothing. What the page has as ignored is, whatever
// is in it.
func TestAPipelineCanBeSentBack(t *testing.T) {
	t.Parallel()
	h := piped(t)
	const readOnly = `"commit_status_paused":"x","commit_status_error":null,"commit_status_error_at":1`
	h.tell("pipelines/create-pipeline", pipelines, all, h.body(map[string]any{"name": "Every step", "configuration": everyStep}), http.StatusCreated)
	made := h.send(http.MethodPost, pipelines, "Bearer "+all, strings.TrimSuffix(h.body(map[string]any{"name": "Read-only"}), "}")+`,"provider_settings":{"build_tags":true,`+readOnly+`}}`)
	if made.status != http.StatusCreated || strings.Contains(made.raw, "commit_status_paused") {
		t.Errorf("made with read-only settings: %d %s", made.status, made.raw)
	}
	list := h.ask("pipelines/list-pipelines", pipelines, all, http.StatusOK).list(t)
	if len(list) != 3 {
		t.Fatalf("%d pipelines", len(list))
	}
	for _, p := range list {
		at := fmt.Sprint(pipelines, "/", p["slug"])
		was := h.ask("pipelines/get-pipeline", at, all, http.StatusOK)
		provider, _ := p["provider"].(map[string]any)
		body, err := json.Marshal(map[string]any{
			"name": p["name"], "configuration": p["configuration"], "steps": p["steps"], "env": p["env"], "provider_settings": provider["settings"],
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, sent := range []string{string(body), strings.Replace(string(body), `"provider_settings":{`, `"provider_settings":{`+readOnly+`,`, 1)} {
			if got := h.send(http.MethodPatch, at, "Bearer "+all, sent); got.status != http.StatusOK || got.raw != was.raw {
				t.Errorf("%s sent back: %d %s", at, got.status, got.raw)
			}
		}
	}
}

// TestBadBodies holds for every operation that takes a body: what isn't JSON, what has
// another type, and what no page has.
func TestBadBodies(t *testing.T) { //nolint:funlen // tables
	t.Parallel()
	h := piped(t)
	operations := map[string]string{
		"pipelines/create-pipeline": pipelines, "pipelines/update-pipeline": pipelines + "/first",
		"queues/create-queue": h.linux + "/queues", "queues/pause-queue": h.small + "/pause_dispatch",
		"builds/create-build": pipelines + "/first/builds",
	}
	h.tell("pipelines/create-pipeline", pipelines, all, h.body(map[string]any{"name": "Gate", "configuration": "steps: [{block: Go}]"}), http.StatusCreated)
	h.tell("builds/create-build", pipelines+"/gate/builds", all, `{"commit":"HEAD","branch":"main"}`, http.StatusCreated)
	gate := fmt.Sprint(jobsOf(t, h.ask("builds/get-build", pipelines+"/gate/builds/1", all, http.StatusOK).object(t))[0]["id"])
	operations["jobs/unblock-job"], operations["jobs/unblock-job-in-build"] = "/v2/organizations/acme/jobs/"+gate+"/unblock", pipelines+"/gate/builds/1/jobs/"+gate+"/unblock"
	operations["builds/retry-failed-jobs-for-build"] = pipelines + "/gate/builds/1/retry_failed_jobs"
	agent := "/v2/organizations/acme/agents/" + fmt.Sprint(h.ask("agents/list-agents", "/v2/organizations/acme/agents", all, http.StatusOK).list(t)[0]["id"])
	operations["agents/pause-agent"], operations["agents/stop-agent"] = agent+"/pause", agent+"/stop"
	hook := h.hook(`{"url":"http://127.0.0.1:1/","token":"t","events":["ping"]}`, "")
	operations["notification-services/create-notification-service"], operations["notification-services/update-notification-service"] = services, services+"/"+hook
	for _, op := range h.served() {
		if op.Body() != nil && operations[op.ID] == "" {
			t.Errorf("%s takes a body, and isn't tried here", op.ID)
		}
	}
	const list = `"errors":[{"field":"name","code":"must be a string"}`
	before := h.twin.Status().Seq
	for _, id := range slices.Sorted(maps.Keys(operations)) {
		for _, body := range []string{`{`, `[]`, `null`, `"x"`, `name=x`, `{} {}`, "{\"a\":\"\xff\"}", `{"name":1,}`} {
			h.want(h.tell(id, operations[id], all, body, http.StatusBadRequest), `{"message":"The request body isn't a valid JSON object"}`)
		}
		if strings.HasPrefix(id, "notification-services/") { // whose page has a 422 for "unknown" fields
			h.want(h.tell(id, operations[id], all, h.whole(id, `"nonsense":1`), http.StatusUnprocessableEntity), `{"message":"Validation failed: Nonsense is unknown"}`)
			continue
		}
		if got := h.tell(id, operations[id], all, h.whole(id, `"nonsense":1`), http.StatusNotImplemented); !strings.Contains(got.raw, "not implemented: `nonsense`: no page has this field") {
			t.Errorf("%s: %s", id, got.raw)
		}
	}
	for _, c := range []struct{ id, body, want string }{
		// Buildkite's refusals come first, and all of them.
		{"pipelines/update-pipeline", `{"name":1,"nonsense":1,"tags":"x","allow_rebuilds":"yes","default_command_step_timeout":1.5,"provider_settings":[]}`, `{"message":"Validation Failed","errors":[` +
			`{"field":"allow_rebuilds","code":"must be true or false"},{"field":"default_command_step_timeout","code":"must be an integer"},{"field":"name","code":"must be a string"},` +
			`{"field":"provider_settings","code":"must be an object"},{"field":"tags","code":"must be an array"}]}`},
		{"queues/create-queue", ``, `{"message":"Validation failed: Key can't be blank"}`},
		{"queues/create-queue", `{"key":null}`, `{"message":"Validation failed: Key can't be blank"}`},
		{"queues/create-queue", `{"description":1,"retry_agent_affinity":"x"}`, `{"message":"Validation failed: Key can't be blank, Description must be a string, Retry agent affinity is not included in the list"}`},
		{"queues/pause-queue", `{"note":[]}`, `{"message":"Validation failed: Note must be a string"}`},
	} {
		h.want(h.tell(c.id, operations[c.id], all, c.body, http.StatusUnprocessableEntity), c.want)
	}
	if got := h.tell("pipelines/update-pipeline", pipelines+"/first", all, `{"name":1}`, http.StatusUnprocessableEntity); !strings.Contains(got.raw, list) {
		t.Error(got.raw)
	}
	for _, body := range []string{`{"description":null}`, `{"note":"a","dispatch_paused_note":"b"}`} {
		id := map[bool]string{true: "pipelines/update-pipeline", false: "queues/pause-queue"}[strings.Contains(body, "null")]
		h.tell(id, operations[id], all, body, http.StatusNotImplemented)
	}
	if after := h.twin.Status().Seq; after != before {
		t.Errorf("bad bodies made %d events", after-before)
	}
	// What it says it is doesn't matter: "the data encoding is assumed to be
	// application/json". The fixture sends no Content-Type at all.
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, h.url+h.linux+"/queues", strings.NewReader(`{"key":"form"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+all)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded") // as curl -d has it
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, resp); got.status != http.StatusCreated {
		t.Errorf("sent as a form: %d %s", got.status, got.raw)
	}
}

// whole is a body that an operation would take, but for one more field.
func (h pipedFixture) whole(id, more string) string {
	switch id {
	case "pipelines/create-pipeline":
		return strings.TrimSuffix(h.body(nil), "}") + "," + more + "}"
	case "queues/create-queue":
		return `{"key":"k",` + more + `}`
	case "builds/create-build":
		return `{"commit":"HEAD","branch":"main",` + more + `}`
	case "notification-services/create-notification-service":
		return `{"provider":"webhook",` + more + `}`
	default:
		return "{" + more + "}"
	}
}

func TestClustersAndQueues(t *testing.T) {
	t.Parallel()
	h := piped(t)
	clusters := h.ask("clusters/list-clusters", "/v2/organizations/acme/clusters", "reads", http.StatusOK)
	if got := clusters.each(t, "name"); got != "apple Linux" { // by name, in any case
		t.Errorf("clusters: %s", got)
	}
	one := h.ask("clusters/get-cluster", h.linux, "reads", http.StatusOK).object(t)
	web := "https://buildkite.com/organizations/acme/clusters/" + h.linuxID
	queue := strings.TrimPrefix(h.small, h.linux+"/queues/")
	wantFields(t, one, map[string]any{
		"id": h.linuxID, "graphql_id": graphQL("Cluster", h.linuxID), "name": "Linux", "description": "Ours", "emoji": ":penguin:", "color": "#FFE0F1",
		"url": h.url + h.linux, "web_url": web, "queues_url": h.url + h.linux + "/queues", "default_queue_id": queue, "default_queue_url": h.url + h.small,
		"created_at": "2026-01-01T00:00:13.000Z", "maintainers": map[string]any{"users": []any{}, "teams": []any{}}, "restrict_job_reprioritization": false,
		"hosted_git_mirror_enabled": false, "hosted_container_cache_enabled": false, "agent_tracing_service_uuid": nil,
	})
	registry, _ := one["default_cache_registry_url"].(string)
	if got := h.send(http.MethodGet, strings.TrimPrefix(registry, h.url), "Bearer "+all, ""); got.status != http.StatusNotImplemented {
		t.Errorf("its cache registry: %d %s", got.status, got.raw)
	}
	bare := clusters.list(t)[0]
	wantFields(t, bare, map[string]any{"default_queue_id": nil, "default_queue_url": nil, "description": nil, "emoji": nil, "color": nil})
	if _, there := bare["default_cache_registry_uuid"]; there {
		t.Error("the list has what the page's has not")
	}

	made := h.tell("queues/create-queue", h.linux+"/queues", all, `{"key":"big_1","retry_agent_affinity":"prefer-different","use_github_app_token":false}`, http.StatusCreated).object(t)
	id, _ := made["id"].(string)
	at := h.linux + "/queues/" + id
	wantFields(t, made, map[string]any{
		"key": "big_1", "description": nil, "url": h.url + at, "web_url": web + "/queues/" + id, "cluster_url": h.url + h.linux, "retry_agent_affinity": "prefer-different",
		"graphql_id": graphQL("ClusterQueue", id), "dispatch_paused": false, "use_github_app_token": false,
	})
	h.tell("queues/create-queue", h.linux+"/queues", all, `{"key":"default","description":"The default queue for this cluster"}`, http.StatusCreated)
	list := func(query string) answer {
		return h.ask("queues/list-queues", h.linux+"/queues"+query, "reads", http.StatusOK)
	}
	if got := list("").each(t, "key"); got != "big_1 default small" {
		t.Errorf("queues: %s", got)
	}
	if got := list("?page=2&per_page=1"); got.each(t, "key") != "default" || len(strings.Split(got.header.Get("Link"), ", ")) != 4 {
		t.Errorf("a page of queues: %s, %s", got.each(t, "key"), got.header.Get("Link"))
	}
	h.want(h.tell("queues/create-queue", h.linux+"/queues", all, `{"key":"small"}`, http.StatusUnprocessableEntity), `{"message":"Validation failed: Key has already been taken"}`)
	h.tell("queues/create-queue", h.linux+"/queues", all, `{"key":"h","hostedAgents":{"instanceShape":"LINUX_AMD64_2X4"}}`, http.StatusNotImplemented)
	h.tell("queues/create-queue", h.linux+"/queues", all, `{"key":"h","use_github_app_token":true}`, http.StatusNotImplemented)

	for _, note := range []string{`{"note":"Why"}`, `{"dispatch_paused_note":"Why"}`, ``} {
		paused := h.tell("queues/pause-queue", at+"/pause_dispatch", all, note, http.StatusOK).object(t)
		wantFields(t, paused, map[string]any{"dispatch_paused": true, "dispatch_paused_at": "2026-01-01T01:00:18.000Z", "dispatch_paused_by": made["created_by"], "dispatch_paused_note": map[bool]any{true: "Why"}[note != ""]})
		h.want(h.tell("queues/pause-queue", at+"/pause_dispatch", all, "", http.StatusUnprocessableEntity), `{"message":"Cluster queue is already paused"}`)
		if got := h.ask("queues/get-queue", at, "reads", http.StatusOK).object(t); got["dispatch_paused"] != true {
			t.Error("it isn't kept")
		}
		if resumed := h.ask("queues/resume-queue", at+"/resume_dispatch", all, http.StatusOK).object(t); !reflect.DeepEqual(resumed, made) {
			t.Errorf("resumed: %v", resumed)
		}
		h.want(h.ask("queues/resume-queue", at+"/resume_dispatch", all, http.StatusUnprocessableEntity), `{"message":"Cluster queue is not paused"}`)
	}
	h.want(h.ask("queues/get-queue", h.linux+"/queues/x", all, http.StatusNotFound), `{"message":"No queue found"}`)
}

// TestFrameOfEveryOperation: the token, the scopes, the organisation, the counts and
// HEAD are the same for each operation of clusters, queues and pipelines, and what
// isn't there is a 404 in its own words.
func TestFrameOfEveryOperation(t *testing.T) {
	t.Parallel()
	h := piped(t)
	var theirs string
	for _, c := range h.twin.EventsAfter(0) {
		if p, ok := c.Payload.(pipedomain.ClusterCreated); ok && p.Organization == "other" {
			theirs = ids.UUID(c.At, c.Seq, 0)
		}
	}
	tried := 0
	for _, op := range h.served() {
		kind, _, _ := strings.Cut(op.ID, "/")
		path := strings.NewReplacer("{org.slug}", "acme", "{cluster.id}", h.linuxID, "{queue.id}", strings.TrimPrefix(h.small, h.linux+"/queues/"), "{pipeline.slug}", "first").Replace(op.Path)
		if kind != "clusters" && kind != "queues" && kind != "pipelines" {
			continue
		}
		tried++
		h.ask(op.ID, path, "", http.StatusUnauthorized)
		h.want(h.ask(op.ID, path, "bob-token", http.StatusForbidden), `{"message":"Forbidden"}`)
		h.want(h.ask(op.ID, strings.Replace(path, "/acme/", "/other/", 1), all, http.StatusNotFound), `{"message":"No organization found"}`)
		for param, words := range map[string]string{"{cluster.id}": "No cluster found", "{queue.id}": "No queue found", "{pipeline.slug}": "No pipeline found"} {
			if strings.Contains(op.Path, param) {
				value := segment(op.Path, param, path)
				h.want(h.ask(op.ID, strings.Replace(path, value, theirs, 1), all, http.StatusNotFound), `{"message":"`+words+`"}`)
			}
		}
		if op.Method != http.MethodGet {
			if got := h.send(http.MethodHead, path, "Bearer "+all, ""); got.raw != "" {
				t.Errorf("HEAD %s: %s", path, got.raw)
			}
			continue
		}
		h.ask(op.ID, path+"/", all, http.StatusOK)
		get, head := h.send(http.MethodGet, path, "Bearer reads", ""), h.send(http.MethodHead, path, "Bearer reads", "")
		if head.status != http.StatusOK || head.raw != "" || head.header.Get("Content-Length") != strconv.Itoa(len(get.raw)) {
			t.Errorf("HEAD %s: %d %q %v", path, head.status, head.raw, head.header)
		}
		left := func(a answer) int { n, _ := strconv.Atoi(a.header.Get("Ratelimit-User-Remaining")); return n }
		if left(get)-left(head) != 1 {
			t.Errorf("%s: a HEAD isn't counted", op.ID)
		}
	}
	if tried != 14 {
		t.Errorf("%d operations tried", tried)
	}
}

// served is the operations of served.txt.
func (f *fixture) served() []restdesc.Operation {
	f.t.Helper()
	list, err := os.ReadFile("../rest/served.txt")
	if err != nil {
		f.t.Fatal(err)
	}
	names := strings.Split(strings.ReplaceAll(string(list), " by hand", ""), "\n")
	return slices.DeleteFunc(slices.Clone(f.desc.Operations), func(op restdesc.Operation) bool { return !slices.Contains(names, op.ID) })
}

func segment(template, param, path string) string {
	return strings.Split(path, "/")[slices.Index(strings.Split(template, "/"), param)]
}

// TestAWebhooksAddressSaysWhatItLacks: a pipeline's webhook is on the twin, which
// doesn't take deliveries yet.
func TestAWebhooksAddressSaysWhatItLacks(t *testing.T) {
	t.Parallel()
	f := at(t)
	f.want(f.send(http.MethodPost, "/deliver/x", "", "{}"), `{"message":"not implemented: a webhook from a source provider"}`)
}
