package docpages_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/restdesc"
)

// mistake is a change to the text of the description that makes it wrong.
type mistake struct {
	name, after string // what it is, and the text it comes after: an operation, a schema
	old, new    string
}

// mistakes is one or more of each kind compare is to see.
func mistakes() []mistake {
	return slices.Concat(parameterMistakes(), fieldMistakes(), operationMistakes())
}

func parameterMistakes() []mistake {
	const forPipeline = "operationId: builds/list-builds-for-pipeline"
	return []mistake{
		{"a parameter dropped", forPipeline, "        - { name: creator, in: query, schema: { type: string }, x-page: \"builds#list-builds-for-a-pipeline\" }\n", ""},
		{"a list parameter dropped", forPipeline, "        - { name: \"commit[]\", in: query, schema: { type: array, items: { type: string } }, x-page: \"builds#list-builds-for-a-pipeline\" }\n", ""},
		{"a parameter invented", forPipeline, "name: creator,", "name: author,"},
		{"a parameter's type", forPipeline, "name: exclude_jobs, in: query, schema: { type: boolean }", "name: exclude_jobs, in: query, schema: { type: string }"},
		{"a parameter's default", forPipeline, "default: true", "default: false"},
		{"a parameter's value", forPipeline, "not_run, finished]", "not_run, done]"},
		{"page dropped", "operationId: agents/list-agents", "        - { $ref: \"#/components/parameters/page\" }\n", ""},
		{"per_page's default", "\n    per_page:", "default: 30", "default: 25"},
		{"per_page's maximum", "\n    per_page:", "maximum: 100", "maximum: 50"},
		{"page's default", "\n    page:", "default: 1", "default: 0"},
		{"a path parameter's type", "\n    build.number:", "type: integer", "type: string"},
		{"a Link header removed", "operationId: agents/list-agents", ", headers: { Link: { $ref: \"#/components/headers/Link\" } }", ""},
		{"the deep list's headers removed", "operationId: builds/list-builds-for-organization", ", RateLimit-DeepBuildsList-Limit: { $ref: \"#/components/headers/RateLimit-DeepBuildsList-Limit\" }", ""},
		{"a header of a 429 removed", "\n    RateLimitExceeded:", "        RateLimit-User-Reset: { $ref: \"#/components/headers/RateLimit-User-Reset\" }\n", ""},
		{"a header of every response removed", "\nx-every-response:", ", RateLimit-User-Reset", ""},
	}
}

func fieldMistakes() []mistake {
	return []mistake{
		{"an answer's field removed", "\n    Job:", "        exit_status:", "        exit_code:"},
		{"a field only a table has removed", "\n    Build:", "        max_lifetime_at: { type: string, x-page: \"builds#build-data-model\", x-believed: type }\n", ""},
		{"a setting removed", "\n    ProviderSettings:", "        build_issues: { type: boolean, x-page: \"pipelines#provider-settings-properties\", x-believed: type }\n", ""},
		{"an answer's field retyped", "\n    Job:", "exit_status: { type: integer", "exit_status: { type: string"},
		{"a believed field retyped", "\n    Job:", "parallel_group_index: { type: integer", "parallel_group_index: { type: string"},
		{"a setting retyped", "\n    ProviderSettings:", "build_issues: { type: boolean", "build_issues: { type: string"},
		{"a null forgotten", "\n    Job:", "runnable_at: { type: string, nullable: true", "runnable_at: { type: string"},
		{"a null invented", "\n    Job:", "log_url: { type: string", "log_url: { type: string, nullable: true"},
		{"a believed label dropped", "\n    Job:", "signal: { type: string, nullable: true, x-page: \"builds#job-data-model\", x-believed: type }", "signal: { type: string, nullable: true, x-page: \"builds#job-data-model\" }"},
		{"a wrong page", "\n    Job:", "async: { type: boolean, x-page: \"builds#job-data-model\"", "async: { type: boolean, x-page: \"user#get-the-current-user\""},
		{"a value replaced", "\n    Job:", "timed_out, timing_out", "timed_out, timing"},
		{"a value dropped", "\n    Agent:", "stopping, stopped, lost", "stopping, stopped"},
		{"a value only the filter has dropped", "\n    Build:", "[creating, ", "["},
		{"a list of values dropped", "\n    Agent:", " enum: [never_connected, connected, disconnected, stopping, stopped, lost],", ""},
		{"a code dropped", "\n    Error:", "ci_skip, ", ""},
		{"a required field added", "\n    Job:", "required: [id, type, state, web_url]", "required: [id, type, state, web_url, name]"},
		{"a required field dropped", "\n    Job:", "required: [id, type, state, web_url]", "required: [id, type, state]"},
		{"a request's required field dropped", "\n    BuildCreate:", "required: [commit, branch]", "required: [commit]"},
		{"a request's field removed", "\n    BuildCreate:", "        clean_checkout: { type: boolean, default: false, x-page: \"builds#create-a-build\" }\n", ""},
		{"a request's field invented", "\n    BuildCreate:", "        clean_checkout:", "        shallow_checkout: { type: boolean, x-page: \"builds#create-a-build\" }\n        clean_checkout:"},
		{"a request's field retyped", "\n    BuildCreate:", "pull_request_id: { type: integer", "pull_request_id: { type: string"},
		{"a request's default", "\n    PipelineCreate:", "default: private", "default: public"},
		{"a request's maximum", "\n    AgentPause:", "maximum: 10080", "maximum: 1440"},
		{"a recommendation refused", "\n    HostedAgentsInput:", "        macosVersion: { type: string, x-page: \"clusters/queues#list-queue-recommendations\", x-believed: type }\n", ""},
		{"a request's null forgotten", "\n    PipelineCreate:", "slug: { type: string, nullable: true", "slug: { type: string"},
		{"a request's null invented", "\n    PipelineCreate:", "color: { type: string", "color: { type: string, nullable: true"},
		{"a nested request's field", "\n    HostedAgentsInput:", "agentImageRef:", "imageRef:"},
		{"a schema opened", "\n    Job:", "      type: object\n", "      type: object\n      additionalProperties: true\n"},
		{"a map's values", "\n    JobStateCounts:", "additionalProperties: { type: integer }", "additionalProperties: true"},
	}
}

func operationMistakes() []mistake {
	const ok = `"200": { description: OK, content: { application/json: { schema: `
	return []mistake{
		{"a request body removed", "operationId: jobs/reprioritize-job\n", "      requestBody:\n        required: true\n        content: { application/json: { schema: { $ref: \"#/components/schemas/JobReprioritize\" } } }\n", ""},
		{"a status invented", "operationId: agents/get-agent", "        \"404\":", "        \"410\": { description: Gone }\n        \"404\":"},
		{"a status in words dropped", "operationId: queues/get-queue-metrics", "        \"404\":", "        \"403\":"},
		{"a 422 of a parameter dropped", "operationId: artifacts/list-artifacts-for-build", "        \"422\":", "        \"400\":"},
		{"a 429 dropped", "operationId: agents/get-agent", "        \"429\": { $ref: \"#/components/responses/RateLimitExceeded\" }\n", ""},
		{"a success changed", "operationId: agents/stop-agent", "\"204\": { description: No Content }", "\"200\": { description: OK }"},
		{"a success of an undescribed operation changed", "operationId: teams/create-team", "\"201\": { description: Created }", "\"200\": { description: OK }"},
		{"an answer's schema removed", "operationId: agents/get-agent", ok + `{ $ref: "#/components/schemas/Agent" } } } }`, `"200": { description: OK }`},
		{"an answer's schema with no example removed", "operationId: builds/list-builds-for-organization", "content: { application/json: { schema: { type: array, items: { $ref: \"#/components/schemas/Build\" } } } }, ", ""},
		{"another schema", "operationId: agents/get-agent", ok + `{ $ref: "#/components/schemas/Agent" }`, ok + `{ $ref: "#/components/schemas/Artifact" }`},
		{"a body's words", "operationId: jobs/get-job\n", "No job found", "Job not found"},
		{"a body quoted in words dropped", "operationId: queues/update-queue", "            - '{ \"message\": \"Validation failed: Instance shape cannot be changed to \" }'\n", ""},
		{"no organisation dropped", "operationId: organizations/get-organization", "        \"404\": { $ref: \"#/components/responses/NoOrganization\" }\n", ""},
		{"a scope", "operationId: agents/stop-agent", "[write_agents]", "[read_agents]"},
		{"a token asked for", "operationId: meta/get-meta-information", "      security: []\n", ""},
		{"a token not asked for", "operationId: user/get-current-user", "      x-page:", "      security: []\n      x-page:"},
		{"a token asked for, where only an example has none", "operationId: root/get-root", "      security: []\n", ""},
		{"an uncounted request counted", "operationId: rate-limits/get-rate-limits", "      x-uncounted: true\n", ""},
		{"a request not counted", "operationId: user/get-current-user", "      x-page:", "      x-uncounted: true\n      x-page:"},
		{"a format dropped", "operationId: jobs/get-job-log\n", "text/plain: { schema: { type: string } }, text/html", "text/html"},
		{"an extension's format", "operationId: jobs/get-job-log-as-txt\n", "content: { text/plain", "content: { text/html"},
		{"a redirect's header", "operationId: artifacts/download-artifact\n", "Location: ", "Place: "},
		{"a partial answer's header", "operationId: jobs/get-job-log\n", "Content-Range: ", "Range: "},
		{"one for a list", "operationId: builds/list-builds\n", "type: array, items: { $ref: \"#/components/schemas/Build\" }", "$ref: \"#/components/schemas/Build\""},
		{"a wrong path", "", "  /v2/organizations/{org.slug}/emojis:", "  /v2/organizations/{org.slug}/emoji:"},
	}
}

func applied(t *testing.T, text string, m mistake) *Description {
	t.Helper()
	i := strings.Index(text, m.after)
	if i < 0 || !strings.Contains(text[i:], m.old) {
		t.Fatalf("%s: %q isn't in the description after %q", m.name, m.old, m.after)
	}
	desc, err := restdesc.Parse([]byte(text[:i] + strings.Replace(text[i:], m.old, m.new, 1)))
	if err != nil {
		t.Fatalf("%s: %v", m.name, err)
	}
	return desc
}

func TestMistakesAreSeen(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile(specs + "/rest.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range mistakes() {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			_, docs := load(t)
			diffs := compare(applied(t, string(text), m), docs)
			if len(diffs) == 0 {
				t.Error("not seen")
			}
			slices.Sort(diffs)
			t.Logf("%d: %.200q", len(diffs), diffs[:min(1, len(diffs))])
		})
	}
}
