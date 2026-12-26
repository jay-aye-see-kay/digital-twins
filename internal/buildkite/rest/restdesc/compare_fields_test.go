package restdesc

import (
	"maps"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest/docpages"
)

var (
	segmentRE = regexp.MustCompile(`\{([^}]*)\}`)
	headerRE  = regexp.MustCompile("(?m)^- `(RateLimit-[\\w-]+)`:")
	warningRE = regexp.MustCompile(`RateLimit-(?:\w+-)?Warning`)
	codeRE    = regexp.MustCompile(`<code>"?([\w-]+)"?</code>`)
	tickRE    = regexp.MustCompile("`(\\w+)`")
	validRE   = regexp.MustCompile(`(?s)(?:Valid (?:states|values)|Accepted values):(?:</em>)? (.*?)(?:\.|</p>)`)
	defaultRE = regexp.MustCompile(`(?:Defaults to|Default(?: value)?:(?:</em>)?) <code>([^<]*)</code>|<code>([^<]*)</code> \(default\)`)
	maximumRE = regexp.MustCompile(`Maximum:</em> <code>(\d+)</code>`)
	nullRE    = regexp.MustCompile(`(?i)(?:set (?:it )?to|if the value is) <code>null</code>|Default:</em> <code>null`)
	bulletRE  = regexp.MustCompile("(?m)^- `([A-Z][\\w-]+)[:`]")
	exampleRE = regexp.MustCompile(`(?s)Example:(?:</em>)?\s*(?:<br/?>)?\s*(?:<code>)?\s*(.*?)\s*(?:</code>|</em>)`)
)

// words is the bare words a text writes as code.
func words(text string) []string {
	var out []string
	for _, m := range codeRE.FindAllStringSubmatch(text, -1) {
		if !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	return out
}

// addLimits adds the default and the maximum a text gives to a schema. A null
// default isn't one: it is what nullable says.
func addLimits(schema Node, text string) {
	if m := defaultRE.FindStringSubmatch(text); m != nil {
		if v := docpages.Value(m[1] + m[2]); v != nil {
			schema["default"] = v
		}
	}
	if m := maximumRE.FindStringSubmatch(text); m != nil {
		schema["maximum"] = docpages.Value(m[1])
	}
}

// normal is a schema with its numbers of one type and its lists sorted, to
// compare.
func normal(v any) any {
	switch v := v.(type) {
	case int:
		return float64(v)
	case Node:
		out := Node{}
		for k, x := range v {
			out[k] = normal(x)
		}
		return out
	case []any:
		list := texts(v)
		slices.Sort(list)
		return list
	case []string:
		return slices.Sorted(slices.Values(v))
	}
	return v
}

// parameters: a query parameter for each row of the page's table, of the type
// its example has, with its values, its default and its maximum; and the page
// and the Link header of a paginated list.
func (c *comparison) parameters(op Operation) {
	want := map[string]Node{}
	for _, table := range c.docs.Tables(op.Page) {
		if strings.Contains(table.Lead, "query string parameters") && !strings.Contains(table.Lead, "Error responses") {
			for _, row := range table.Rows {
				documentedParameter(want, row)
			}
		}
	}
	paginated := strings.Contains(c.docs.Own(op.Page), "[paginated list]")
	if paginated {
		want["page"], _ = c.desc.Components("parameters", "page")["schema"].(Node)
		want["per_page"], _ = c.desc.Components("parameters", "per_page")["schema"].(Node)
	}
	got := map[string]Node{}
	list, _ := op.Node["parameters"].([]any)
	for _, p := range list {
		param, _ := p.(Node)
		param = c.desc.Resolve(param)
		got[str(param, "name")], _ = param["schema"].(Node)
	}
	for name := range maps.Keys(got) {
		if _, ok := want[name]; !ok {
			c.differf("%s: the parameter %s isn't on the page", op.ID, name)
		}
	}
	for name, schema := range want {
		if !reflect.DeepEqual(normal(got[name]), normal(schema)) {
			c.differf("%s: the parameter %s is %v, and the page's %v", op.ID, name, got[name], schema)
		}
	}

	headers, _ := c.desc.Response(op, "200")["headers"].(Node)
	var expected []string
	switch {
	case op.ID == "builds/list-builds-for-organization": // whose deep pages have a limit of their own
		for _, h := range []string{"Scope", "Remaining", "Limit", "Reset"} {
			expected = append(expected, "RateLimit-DeepBuildsList-"+h)
		}
		expected = append(expected, "Link")
	case paginated:
		expected = []string{"Link"}
	case op.Method == http.MethodHead:
		expected = c.bullets(op.Page)
	}
	if paginated && str(jsonSchema(c.desc.Response(op, "200")), "type") != "array" {
		c.differf("%s: a paginated list, and its answer isn't one", op.ID)
	}
	c.same(op.ID+": its headers", sortedKeys(headers), expected)
}

// bullets is the headers a section lists.
func (c *comparison) bullets(page string) []string {
	found := bulletRE.FindAllStringSubmatch(c.docs.Own(page), -1)
	out := make([]string, 0, len(found))
	for _, m := range found {
		out = append(out, m[1])
	}
	return out
}

// formats: an answer is JSON, and what else the page's table of formats has; and
// a file extension's is its own format. The headers of a redirect and of a part
// of a log are those the page names.
func (c *comparison) formats(op Operation) {
	other := map[string]string{} // by extension
	for _, table := range c.docs.Tables(op.Page) {
		if strings.Contains(table.Lead, "Alternative formats") {
			for _, row := range table.Rows {
				other[row.Names[1]] = row.Names[0]
			}
		}
	}
	for _, status := range op.Statuses() {
		response := c.desc.Response(op, status)
		content, _ := response["content"].(Node)
		headers, _ := response["headers"].(Node)
		want := []string{"application/json"}
		switch {
		case len(content) == 0:
			continue
		case status == "200" && extension(op):
			want = []string{other[op.Path[strings.LastIndex(op.Path, "."):]]}
		case status == "200":
			want = slices.AppendSeq(want, maps.Values(other))
		case status == "206":
			want = []string{"text/plain"}
			c.same(op.ID+": the headers of its 206", sortedKeys(headers), c.bullets(op.Page+"-get-a-log-tail-using-a-range-request"))
		case status == "302":
			c.same(op.ID+": the headers of its 302", sortedKeys(headers), []string{"Location"})
		}
		c.same(op.ID+": the formats of its "+status, sortedKeys(content), want)
	}
}

// documentedParameter adds the parameter of a row, and the list form of it that
// the examples have (?state[]=scheduled).
func documentedParameter(want map[string]Node, row docpages.Row) {
	name := row.Names[0]
	schema := Node{"type": "string"}
	if m := validRE.FindStringSubmatch(row.Text); m != nil {
		schema["enum"] = words(m[1])
	}
	list := Node{"type": "array", "items": maps.Clone(schema)}
	addLimits(schema, row.Text)
	_, boolean := schema["default"].(bool)
	_, number := schema["default"].(float64)
	switch {
	case strings.HasSuffix(name, "[]"):
		want[name] = list
		return
	case strings.Contains(row.Text, "?"+name+"=true"), boolean:
		schema["type"] = "boolean"
	case number:
		schema["type"] = "integer"
	case strings.Contains(row.Text, "?"+name+"[some-key]="):
		schema = Node{"type": "object", "additionalProperties": Node{"type": "string"}}
	}
	want[name] = schema
	if strings.Contains(row.Text, "?"+name+"[]=") {
		want[name+"[]"] = list
	}
}

// unshown is the types of the request fields whose row has no example, default
// or true and false to show one: read from its words.
func unshown() map[string]string {
	return map[string]string{
		"provider_settings": "object", "teams": "object", "author": "object", "steps": "array", "timeout_in_minutes": "integer",
		"provider": "string", "scope": "string", "description": "string", "branch_configuration": "string", "scope_uuids": "array", "build_states": "object", "settings": "object",
		"note": "string", "unblocker": "string", "dispatch_paused_note": "string", "states": "string",
	}
}

// body: a field for each row of the page's tables of request properties, those
// it calls required, each of the type its example has, with its default (but on
// an update, where it is the setting's and not the request's) and its maximum.
func (c *comparison) body(op Operation) {
	fields, required := c.documentedBody(op)
	name, schema, _ := (&checker{schemas: c.desc.Schemas()}).resolve("", op.Body())
	if len(fields) == 0 {
		if schema != nil {
			c.differf("%s: takes a %s, and the page has no body", op.ID, name)
		}
		return
	}
	c.same(name+": its required fields", texts(schema["required"]), required)
	body, _ := op.Node["requestBody"].(Node)
	if must, _ := body["required"].(bool); must != (len(required) > 0) {
		c.differf("%s: its body is required %t, and has %d required fields", op.ID, must, len(required))
	}
	properties, _ := schema["properties"].(Node)
	for field, p := range properties {
		prop, _ := p.(Node)
		if _, ok := fields[field]; !ok && str(prop, "x-believed") == "" {
			c.differf("%s.%s isn't in the page's tables", name, field)
		}
	}
	for field, text := range fields {
		prop, ok := properties[field].(Node)
		if !ok {
			c.differf("%s lacks %s", name, field)
			continue
		}
		c.requestField(name, field, prop, text)
	}
}

// documentedBody is the text of each request property the pages have, and the
// names of those required, whichever kind of thing is made.
func (c *comparison) documentedBody(op Operation) (map[string]string, []string) {
	fields, required := map[string]string{}, []string(nil)
	for i, page := range pagesOf(op) {
		var here []string
		for _, table := range c.docs.Tables(page) {
			lead := strings.ToLower(table.Lead)
			if !strings.Contains(lead, "request body properties") || strings.Contains(lead, "error responses") {
				continue
			}
			for _, row := range table.Rows {
				if fields[row.Names[0]] == "" {
					fields[row.Names[0]] = row.Text
				}
				if strings.Contains(lead, "required [request body") || strings.HasPrefix(row.Text, "Required.") {
					here = append(here, row.Names[0])
				}
			}
		}
		if i == 0 {
			required = here
		} else {
			required = slices.DeleteFunc(required, func(f string) bool { return !slices.Contains(here, f) })
		}
	}
	return fields, required
}

func (c *comparison) requestField(schema, field string, prop Node, text string) {
	limits := Node{}
	addLimits(limits, text)
	if strings.HasSuffix(schema, "Update") {
		delete(limits, "default")
	}
	for _, k := range []string{"default", "maximum"} {
		if !reflect.DeepEqual(normal(prop[k]), normal(limits[k])) {
			c.differf("%s.%s: its %s is %v, and the page's %v", schema, field, k, prop[k], limits[k])
		}
	}
	if nullable, _ := prop["nullable"].(bool); nullable != nullRE.MatchString(text) {
		c.differf("%s.%s: nullable is %t, and its row says otherwise", schema, field, nullable)
	}
	if m := exampleRE.FindStringSubmatch(text); m != nil {
		if v := docpages.Value(m[1]); v != m[1] {
			for _, d := range c.desc.Check(prop, v, nil) {
				c.differf("%s.%s: its example's %s", schema, field, d)
			}
			return
		}
	}
	if v, ok := limits["default"]; ok {
		for _, d := range c.desc.Check(prop, v, nil) {
			c.differf("%s.%s: its default's %s", schema, field, d)
		}
		return
	}
	_, resolved, _ := (&checker{schemas: c.desc.Schemas()}).resolve("", prop)
	want := unshown()[field]
	if strings.Contains(text, "<code>true</code>") || strings.Contains(text, "<code>false</code>") {
		want = "boolean"
	}
	if got := str(resolved, "type"); got != want {
		c.differf("%s.%s: %q, want %q", schema, field, got, want)
	}
}

// models is the sections with a table of a schema's fields.
func models() map[string][]string {
	return map[string][]string{
		"Cluster": {"clusters#clusters-cluster-data-model"}, "Queue": {"clusters/queues#queue-data-model"},
		"Pipeline": {"pipelines#pipeline-data-model"}, "Build": {"builds#build-data-model"}, "Job": {"builds#job-data-model"},
		"Artifact": {"artifacts#artifact-data-model"}, "Agent": {"agents#agent-data-model"},
		"GitHubWebhooks":   {"pipelines#github-webhook-processing-github-webhook-processing-data-model"},
		"ProviderSettings": {"pipelines#provider-settings-properties"}, "NotificationService": {"organizations/notification-services#notification-service-data-model"},
	}
}

// loose is the schemas whose required fields aren't what every example has, with
// what they are and why.
func loose() map[string][]string {
	return map[string][]string{
		"AgentRegistration":      {"type"},                               // "for hosted agents, no other fields are returned"
		"CursorLinks":            {"self"},                               // K19: the last page
		"HostedPlatformSettings": {},                                     // linux is there for Linux queues only
		"PipelineStep":           {"type"},                               // the unreadable example's other kinds of step
		"TriggerStepBuild":       {"message", "branch", "commit", "env"}, // the unreadable example's
		"Error":                  {"message"},                            // the quoted bodies'
		"FieldError":             {"field", "code"},
		"HostedAgentsInput":      {"instanceShape"}, // "required when hostedAgents is specified"
		"PipelineStepInput":      {"type"},
		"MaintainerInput":        {}, "BuildAuthorInput": {}, "MergeQueue": {},
	}
}

// schemas: each field names the page it is from, which names it; says what is
// believed of it exactly when the pages don't settle it; and is of the type its
// name has if no example shows one. A model has the fields its table has. What
// is required is what every example has.
func (c *comparison) schemas() {
	c.open()
	answers, requests := c.reached()
	c.enums()
	for name, s := range c.desc.Schemas() {
		schema, _ := s.(Node)
		properties, _ := schema["properties"].(Node)
		rows := map[string]bool{}
		for _, page := range models()[name] {
			for _, table := range c.docs.Tables(page) {
				for _, row := range table.Rows {
					rows[row.Names[0]] = true
					if !c.hasPath(schema, strings.Split(row.Names[0], ".")) {
						c.differf("%s lacks %s, which its table has", name, row.Names[0])
					}
				}
			}
		}
		for field, p := range properties {
			prop, _ := p.(Node)
			if page := str(prop, "x-page"); !c.docs.Names(page, field) {
				c.differf("%s.%s: its x-page is %q, which doesn't name it", name, field, page)
			}
			if answers[name] {
				c.answerField(name, field, prop, rows[field])
			}
		}
		if want, ok := loose()[name]; ok {
			c.same(name+": its required fields", texts(schema["required"]), want)
		} else if !requests[name] {
			want := slices.Clone(c.always[name])
			if name == "Build" { // a query leaves these out
				want = slices.DeleteFunc(want, func(k string) bool { return k == "jobs" || k == "pipeline" })
			}
			c.same(name+": its required fields", texts(schema["required"]), want)
		}
	}
}

// open: only these objects take any key, with values of any type or of the one
// their example has. Every other schema is closed.
func (c *comparison) open() {
	anything := []string{"Build.env", "Build.meta_data", "Build.pull_request", "BuildCreate.env", "BuildCreate.meta_data", "Job.matrix", "JobUnblock.fields", "NotificationService.settings", "NotificationServiceCreate.settings", "NotificationServiceUpdate.settings", "Pipeline.env", "PipelineCreate.env", "PipelineStep.env", "PipelineStepInput.env", "PipelineUpdate.env", "TriggerStepBuild.env"}
	typed := map[string]string{"NotificationService.build_states": "boolean", "NotificationServiceCreate.build_states": "boolean", "NotificationServiceUpdate.build_states": "boolean", "JobEnvironment.env": "string", "JobStateCounts.states": "integer", "PipelineCreate.teams": "string", "PipelineUpdate.teams": "string"}
	var got []string
	for name, s := range c.desc.Schemas() {
		schema, _ := s.(Node)
		if _, ok := schema["additionalProperties"]; ok {
			c.differf("%s: takes any key", name)
		}
		properties, _ := schema["properties"].(Node)
		for field, p := range properties {
			prop, _ := p.(Node)
			at := name + "." + field
			switch more := prop["additionalProperties"].(type) {
			case bool:
				got = append(got, at)
			case Node:
				if str(more, "type") != typed[at] {
					c.differf("%s: its values are %v, want %q", at, more["type"], typed[at])
				}
			}
		}
	}
	c.same("the fields that take any key", got, anything)
}

// hasPath says whether a schema has a field, or one within it.
func (c *comparison) hasPath(schema Node, path []string) bool {
	_, schema, _ = (&checker{schemas: c.desc.Schemas()}).resolve("", schema)
	properties, _ := schema["properties"].(Node)
	prop, ok := properties[path[0]].(Node)
	return ok && (len(path) == 1 || c.hasPath(prop, path[1:]))
}

func (c *comparison) answerField(schema, field string, prop Node, inTable bool) {
	at, page := schema+"."+field, str(prop, "x-page")
	shown := c.shown[at]
	if schema == "PipelineStep" || schema == "TriggerStepBuild" {
		shown = c.onVisualSteps(schema, field, shown)
	}
	believed := strings.Fields(str(prop, "x-believed"))
	if schema == "Error" || schema == "FieldError" { // shown by the quoted bodies, which refusals checks
		believed, shown, inTable = []string{"type"}, seen{}, true
	}
	if got := slices.Contains(believed, "type"); got == shown.value {
		c.differf("%s: an example shows a value %t, and its type is marked believed %t", at, shown.value, got)
	}
	if !shown.value && !shown.null && !inTable && at != "MergeQueue.base_branch" && at != "QueueRecommendationHostedAgents.macosVersion" {
		c.differf("%s: in no table and no example", at)
	}
	nullable, _ := prop["nullable"].(bool)
	unsaid := nullable && !shown.null && !c.docs.SaysNull(page, field)
	if got := slices.Contains(believed, "nullable"); got != unsaid {
		c.differf("%s: nullable is %t, on the pages %t, and marked believed %t", at, nullable, !unsaid, got)
	}
	if !shown.value {
		_, resolved, _ := (&checker{schemas: c.desc.Schemas()}).resolve("", prop)
		if got, want := str(resolved, "type"), c.believedType(schema, field); got != want {
			c.differf("%s: %q, want %q", at, got, want)
		}
	}
}

// believedType is the type of a field no example shows a value of: from its
// name, from a setting's values, or from the words, written here.
func (c *comparison) believedType(schema, field string) string {
	if schema == "ProviderSettings" {
		for _, table := range c.docs.Tables("pipelines#provider-settings-properties") {
			for _, row := range table.Rows {
				if row.Names[0] == field && strings.Contains(row.Text, "Values:</em> <code>true</code>, <code>false</code>") {
					return "boolean"
				}
			}
		}
		return "string"
	}
	switch field {
	case "promised_exit_status", "parallel_group_index", "parallel_group_total", "concurrency_wait_time_ms", "priority", "concurrency", "parallelism":
		return "integer"
	case "matrix", "retried_by", "merge_queue", "env":
		return "object"
	case "tags", "errors":
		return "array"
	case "use_github_app_token":
		return "boolean"
	}
	return "string"
}

// onVisualSteps is what the unreadable example shows of a visual step's field.
func (c *comparison) onVisualSteps(schema, field string, shown seen) seen {
	text := c.docs.Own(unreadable)
	if schema == "TriggerStepBuild" { // inside a trigger step's build
		_, text, _ = strings.Cut(text, `"build": {`)
		text, _, _ = strings.Cut(text, "}")
	}
	for _, m := range regexp.MustCompile(`"`+field+`": (\S+)`).FindAllStringSubmatch(text, -1) {
		if strings.HasPrefix(m[1], "null") {
			shown.null = true
		} else {
			shown.value = true
		}
	}
	return shown
}

// reached is the schemas an answer reaches, and those of the bodies operations
// take.
func (c *comparison) reached() (answers, requests map[string]bool) {
	answers, requests = map[string]bool{}, map[string]bool{}
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case []any:
			for _, x := range v {
				walk(x)
			}
		case Node:
			if name, ok := strings.CutPrefix(str(v, "$ref"), "#/components/schemas/"); ok && !answers[name] {
				answers[name] = true
				walk(c.desc.Schemas()[name])
			}
			for x := range maps.Values(v) {
				walk(x)
			}
		}
	}
	for _, op := range c.desc.Operations {
		for _, status := range op.Statuses() {
			if schema := c.desc.Answer(op, status); schema != nil {
				walk(schema)
			}
		}
		if name, _, _ := (&checker{}).resolve("", op.Body()); name != "" {
			requests[name] = true
		}
	}
	return answers, requests
}

// listed is where the pages list a field's values: the words of a row written as
// code, but for those that aren't values.
type listed struct {
	page, row string
	not       []string
}

// enumerations is every field whose values the pages list, by "Schema.field".
func enumerations() map[string]listed {
	affinity := listed{page: "clusters/queues#create-a-self-hosted-queue", row: "retry_agent_affinity"}
	teams := []string{"team_uuids"}
	settings := "pipelines#provider-settings-properties"
	concurrency := "jobs#get-job-concurrency-response-structure"
	return map[string]listed{
		"Agent.connection_state":                     {page: "agents#agent-data-model", row: "connection_state"},
		"AgentRegistration.type":                     {page: "agents#agent-data-model", row: "registration", not: []string{"null", "type", "read_clusters", "url"}},
		"Artifact.state":                             {page: "artifacts#artifact-data-model", row: "state"},
		"Build.source":                               {page: "builds#build-data-model", row: "source"},
		"ConcurrencyGroup.scope":                     {page: concurrency, row: "concurrency_group", not: []string{"null", "scope", "cluster_id"}},
		"Job.signal_reason":                          {page: "builds#job-data-model", row: "signal_reason"},
		"Job.state":                                  {page: "builds#job-data-model", row: "state"},
		"Job.type":                                   {page: "builds#job-data-model", row: "type"},
		"JobAhead.concurrency_method":                {page: concurrency, row: "concurrency_method", not: []string{"null"}},
		"JobConcurrency.concurrency_method":          {page: concurrency, row: "concurrency_method", not: []string{"null"}},
		"NotificationService.scope":                  {page: serviceModel, row: "scope", not: []string{"scope_uuids"}},
		"NotificationServiceCreate.scope":            {page: serviceCreate, row: "scope", not: []string{"scope_uuids"}},
		"NotificationServiceUpdate.scope":            {page: serviceCreate, row: "scope", not: []string{"scope_uuids"}},
		"Pipeline.visibility":                        {page: "pipelines#pipeline-data-model", row: "visibility"},
		"PipelineCreate.teams":                       {page: "pipelines#create-a-yaml-pipeline", row: "teams", not: teams},
		"PipelineCreate.visibility":                  {page: "pipelines#create-a-yaml-pipeline", row: "visibility"},
		"PipelineUpdate.teams":                       {page: "pipelines#update-a-pipeline", row: "teams", not: teams},
		"PipelineUpdate.visibility":                  {page: "pipelines#update-a-pipeline", row: "visibility"},
		"ProviderSettings.issue_comment_match_mode":  {page: settings, row: "issue_comment_match_mode"},
		"ProviderSettings.review_comment_match_mode": {page: settings, row: "review_comment_match_mode"},
		"ProviderSettings.trigger_mode":              {page: settings, row: "trigger_mode"},
		"Queue.retry_agent_affinity":                 affinity,
		"QueueCreate.retry_agent_affinity":           affinity,
		"QueueUpdate.retry_agent_affinity":           {page: "clusters/queues#update-a-queue", row: "retry_agent_affinity"},
	}
}

// enums: the values the pages list, and no others, and no list the pages don't
// have.
func (c *comparison) enums() {
	want := map[string][]string{}
	for at, l := range enumerations() {
		want[at] = slices.DeleteFunc(words(c.row(l.page, l.row)), func(w string) bool { return slices.Contains(l.not, w) })
	}
	// The build's table lacks two states its lists' filter has (K14). "finished"
	// is the filter's word for four.
	filter := documentedValues(c.docs, "builds#list-all-builds", "state")
	want["Build.state"] = slices.DeleteFunc(append(words(c.row("builds#build-data-model", "state")), filter...), func(w string) bool { return w == "finished" })
	for _, table := range c.docs.Tables("builds#create-a-build") {
		if strings.Contains(table.Lead, "that identifies the reason") {
			for _, row := range table.Rows {
				want["Error.code"] = append(want["Error.code"], row.Names[0])
			}
		}
	}
	_, line, _ := strings.Cut(c.docs.Own("rate-limits#exceeding-the-rate-limit"), "The `scope` field")
	line, _, _ = strings.Cut(line, "\n")
	for _, m := range tickRE.FindAllStringSubmatch(line, -1) {
		want["RateLimitExceeded.scope"] = append(want["RateLimitExceeded.scope"], m[1])
	}

	for name, s := range c.desc.Schemas() {
		schema, _ := s.(Node)
		properties, _ := schema["properties"].(Node)
		for field, p := range properties {
			prop, _ := p.(Node)
			if values, ok := prop["additionalProperties"].(Node); ok {
				prop = values
			}
			at := name + "." + field
			c.same(at+": its values", texts(prop["enum"]), want[at])
			delete(want, at)
		}
	}
	for at := range want {
		c.differf("no field %s, whose values the pages list", at)
	}
}

func documentedValues(docs *docpages.Docs, page, parameter string) []string {
	for _, table := range docs.Tables(page) {
		for _, row := range table.Rows {
			if slices.Contains(row.Names, parameter) {
				if m := validRE.FindStringSubmatch(row.Text); m != nil {
					return words(m[1])
				}
			}
		}
	}
	return nil
}

// row is the text of a table's row in a section.
func (c *comparison) row(page, name string) string {
	for _, table := range c.docs.Tables(page) {
		for _, row := range table.Rows {
			if slices.Contains(row.Names, name) {
				return row.Text
			}
		}
	}
	return ""
}
