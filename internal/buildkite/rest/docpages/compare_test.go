package docpages_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest/docpages"
	"github.com/jay-aye-see-kay/digital-twins/internal/restdesc"
)

// The description is held against the pages here, both ways: what the pages have
// and it lacks, and what it has and they don't. mistakes_test.go breaks it on
// purpose, to show what this sees and what it doesn't.

func TestDescriptionAgreesWithThePages(t *testing.T) {
	t.Parallel()
	desc, docs := load(t)
	for _, f := range compare(desc, docs) {
		t.Error(f)
	}
}

// comparison collects how a description and the pages differ.
type comparison struct {
	desc   *Description
	docs   *docpages.Docs
	shown  map[string]seen     // what the examples show of a property, by "Schema.property"
	always map[string][]string // the properties every example of a schema has
	diffs  []string
}

// seen is what the examples show of a property.
type seen struct{ value, null bool }

func compare(desc *Description, docs *docpages.Docs) []string {
	c := &comparison{desc: desc, docs: docs, shown: map[string]seen{}, always: map[string][]string{}}
	c.routes()
	c.conventions()
	for _, op := range desc.Operations {
		if _, ok := docs.Section(op.Page); !ok {
			c.differf("%s: no section %s on the pages", op.ID, op.Page)
			continue
		}
		c.operation(op)
	}
	c.examples()
	c.schemas()
	return c.diffs
}

func (c *comparison) differf(format string, args ...any) {
	c.diffs = append(c.diffs, fmt.Sprintf(format, args...))
}

// same reports a list that differs from the pages', whatever its order.
func (c *comparison) same(what string, got, want []string) {
	got, want = slices.Compact(slices.Sorted(slices.Values(got))), slices.Compact(slices.Sorted(slices.Values(want)))
	if !slices.Equal(got, want) {
		c.differf("%s: %q, and the pages' %q", what, got, want)
	}
}

// extension says whether an operation is another format of one the pages have,
// asked for by a file extension.
func extension(op Operation) bool {
	return strings.HasSuffix(op.Path, ".txt") || strings.HasSuffix(op.Path, ".html")
}

// routes: an operation for each documented endpoint. And an operation is an
// endpoint of the pages, or a file extension its page names, or says why it is
// here (x-believed).
func (c *comparison) routes() {
	documented := map[string]bool{}
	for _, e := range c.docs.Endpoints() {
		documented[e.Method+" "+restdesc.Blank(e.Path)] = true
	}
	for _, e := range undescribed(c.desc.Operations, c.docs.Endpoints()) {
		c.differf("the pages document %s, and there is no operation for it", e)
	}
	for _, op := range c.desc.Operations {
		has := documented[op.Method+" "+restdesc.Blank(op.Path)]
		if extension(op) {
			has = c.docs.Names(op.Page, op.Path[strings.LastIndex(op.Path, "."):])
		}
		if has == (op.Believed != "") {
			c.differf("%s: on the pages %t, and x-believed is %q: it should have one or the other", op.ID, has, op.Believed)
		}
	}
}

// slice1 is the pages whose operations are described whole, with the few of
// them that aren't.
func slice1(op Operation) bool {
	page, _, _ := strings.Cut(op.Page, "#")
	switch op.ID {
	case "jobs/create-remote-desktop-session", "jobs/create-ssh-session", "jobs/get-job-diagnostics":
		return false
	}
	return slices.Contains([]string{"access-token", "user", "organizations", "clusters", "clusters/queues", "pipelines", "builds", "jobs", "artifacts", "agents", "organizations/notification-services"}, page)
}

// scoped says whether an operation is asked of one organisation.
func scoped(op Operation) bool { return strings.Contains(op.Path, "/organizations/{org.slug}") }

const (
	unreadable = "pipelines#create-a-visual-step-pipeline" // whose example isn't JSON even when mended: a piece is missing from the page
	// The sections that have what those of the operations on notification services refer to.
	serviceModel  = "organizations/notification-services#notification-service-data-model"
	serviceCreate = "organizations/notification-services#create-a-notification-service"

	noOrg = `{"message":"No organization found"}`
)

// pagesOf is the sections about an operation: two where the pages describe it
// once for each kind of thing it makes.
func pagesOf(op Operation) []string {
	switch op.ID {
	case "pipelines/create-pipeline":
		return []string{op.Page, unreadable}
	case "queues/create-queue":
		return []string{op.Page, "clusters/queues#create-a-buildkite-hosted-queue"}
	case "notification-services/get-notification-service": // whose example is the model's
		return []string{op.Page, serviceModel}
	case "notification-services/update-notification-service": // "accepts the same optional properties as create"
		return []string{op.Page, serviceCreate}
	}
	return []string{op.Page}
}

// operation: the scopes, and whether it needs a token; and of one that is
// described whole, its parameters, body, statuses and error bodies.
func (c *comparison) operation(op Operation) {
	if strings.HasPrefix(op.Believed, "the page names") {
		return // nothing on the page is about it
	}
	if scopes, says := c.docs.Scopes(op.Page); says != op.HasScopes || !slices.Equal(scopes, op.Scopes) {
		c.differf("%s: x-scopes is %v (%t), and the page's %v (%t)", op.ID, op.Scopes, op.HasScopes, scopes, says)
	}
	page, _, _ := strings.Cut(op.Page, "#")
	open := strings.Contains(c.docs.Whole(op.Page), "endpoints are unauthenticated") || strings.Contains(c.docs.Own(page+"#"), "does not require authentication") || c.docs.Tokenless(op.Page)
	if open != op.Public() {
		c.differf("%s: needs no token on the page %t, and its security is %v", op.ID, open, op.Node["security"])
	}
	if says := strings.Contains(c.docs.Own(op.Page), "don't count towards your organization's REST API rate limit"); says != op.Uncounted() {
		c.differf("%s: counts against no limit on the page %t, and its x-uncounted is %t", op.ID, says, op.Uncounted())
	}
	if scoped(op) && !slices.Contains(c.desc.Messages(op, "404"), noOrg) {
		c.differf("%s: its 404 lacks %s", op.ID, noOrg)
	}
	c.statuses(op)
	if slice1(op) {
		c.formats(op)
	}
	if slice1(op) && !extension(op) {
		c.refusals(op)
		c.parameters(op)
		c.body(op)
	}
}

// statuses: the pages', and no other.
func (c *comparison) statuses(op Operation) {
	want := c.docs.Successes(op.Page)
	switch {
	case extension(op), op.Method == http.MethodHead:
		want = []string{"200"}
	case len(want) == 0 && slice1(op):
		want = []string{"200"} // by its example: the page gives no code
	case len(want) == 0:
		want = []string{"default"}
	}
	if op.Method == http.MethodGet && strings.HasSuffix(op.Path, "/log") && !slices.Contains(op.Statuses(), "206") {
		c.differf("%s: no 206", op.ID)
	}
	if slice1(op) {
		want = append(want, "429")
		if op.Method != http.MethodHead && !extension(op) {
			want = append(want, c.docs.Failures(op.Page)...)
		}
	}
	if scoped(op) {
		want = append(want, "404")
	}
	c.same(op.ID+": its statuses", op.Statuses(), want)
	if slice1(op) {
		responses, _ := op.Node["responses"].(Node)
		limited, _ := responses["429"].(Node)
		if str(limited, "$ref") != "#/components/responses/RateLimitExceeded" {
			c.differf("%s: its 429 isn't RateLimitExceeded", op.ID)
		}
	}
}

// refusals: the bodies the page quotes, each a body of the schema, under the
// status the page's table gives, or anywhere if it is quoted in words.
func (c *comparison) refusals(op Operation) {
	inTable := map[string][]string{}
	for _, r := range c.docs.Refusals(op.Page) {
		if r.Body != "" {
			inTable[r.Status] = append(inTable[r.Status], r.Body)
		}
	}
	quoted := c.docs.Quoted(op.Page)
	if scoped(op) {
		quoted = append(quoted, noOrg)
	}
	var all []string
	for _, status := range op.Statuses() {
		if status == "429" {
			continue
		}
		got := c.desc.Messages(op, status)
		all = append(all, got...)
		for _, body := range inTable[status] {
			if !slices.Contains(got, body) {
				c.differf("%s: its %s lacks %s", op.ID, status, body)
			}
		}
		for _, body := range got {
			var v any
			if json.Unmarshal([]byte(body), &v) != nil {
				continue // "errors": [ ... ]
			}
			for _, d := range c.desc.Check(c.desc.Answer(op, status), v, nil) {
				c.differf("%s: a quoted %s's %s", op.ID, status, d)
			}
		}
	}
	c.same(op.ID+": the bodies it quotes", all, quoted)
}

// examples checks each example on the pages against the description, and notes
// what they show of each property and object.
func (c *comparison) examples() {
	for _, op := range c.desc.Operations {
		for _, page := range pagesOf(op) {
			if schema := op.Body(); schema != nil {
				sent, err := c.docs.Sent(page)
				c.fit(page, schema, sent, err)
			}
			if op.Method != http.MethodHead && slice1(op) && !extension(op) {
				c.answers(op, page)
			}
		}
	}
	limited, err := c.docs.Examples("rate-limits#exceeding-the-rate-limit")
	c.fit("rate-limits#exceeding-the-rate-limit", component("RateLimitExceeded"), limited, err)
	// "Send its object unchanged as the request body".
	recommended, err := c.docs.Examples("clusters/queues#list-queue-recommendations")
	if len(recommended) == 1 {
		recommended, _ = recommended[0].([]any)
		mac := map[string]any{"key": "mac", "hostedAgents": map[string]any{"instanceShape": "x", "macosVersion": "y"}}
		c.fit("a recommendation, as a queue to make", component("QueueCreate"), append(recommended, mac), err)
	}
}

func component(name string) Node { return Node{"$ref": "#/components/schemas/" + name} }

// answers: an operation with an example of its answer has a schema that fits it.
func (c *comparison) answers(op Operation, page string) {
	examples, err := c.docs.Examples(page)
	if op.ID == "builds/get-build" && len(examples) == 2 {
		// The second is a trigger step's job, not a build.
		c.fit(page, component("Job"), examples[1:], nil)
		examples = examples[:1]
	}
	var schema Node
	for _, status := range []string{"200", "201", "202", "302"} {
		if s := c.desc.Answer(op, status); s != nil {
			schema = s
		}
	}
	if schema == nil {
		// Only what the page shows no body of may lack one.
		if len(examples) > 0 || errors.Is(err, docpages.ErrNotJSON) || slices.Contains([]string{"builds/list-builds", "builds/list-builds-for-organization"}, op.ID) {
			c.differf("%s: no schema for its answer", op.ID)
		}
		return
	}
	c.fit(page, schema, examples, err)
}

func (c *comparison) fit(page string, schema Node, bodies []any, err error) {
	if err != nil {
		if !errors.Is(err, docpages.ErrNotJSON) || page != unreadable {
			c.differf("%v", err)
		}
		return
	}
	for _, body := range bodies {
		for _, d := range c.desc.Check(schema, body, c.see) {
			c.differf("%s: the example's %s", page, d)
		}
	}
}

func (c *comparison) see(schema, property string, v any) {
	if property != "" {
		s := c.shown[schema+"."+property]
		c.shown[schema+"."+property] = seen{value: s.value || v != nil, null: s.null || v == nil}
		return
	}
	object, _ := v.(map[string]any)
	if before, ok := c.always[schema]; ok {
		c.always[schema] = slices.DeleteFunc(before, func(k string) bool { _, has := object[k]; return !has })
		return
	}
	c.always[schema] = sortedKeys(object)
}

// conventions: what the overview and the rate limits' page say of every
// operation, which the description says once.
func (c *comparison) conventions() {
	want := map[string]Node{"page": {"type": "integer"}, "per_page": {"type": "integer"}}
	for _, table := range c.docs.Tables("#pagination") {
		for _, row := range table.Rows {
			for _, name := range row.Names {
				if schema, ok := want[name]; ok {
					addLimits(schema, row.Text)
				}
			}
		}
	}
	for name, schema := range want {
		if got := c.desc.Components("parameters", name); !reflect.DeepEqual(normal(got["schema"]), normal(schema)) || str(got, "name") != name || str(got, "in") != "query" {
			c.differf("the parameter %s is %v, and the overview's %v", name, got, schema)
		}
	}
	if c.desc.Components("headers", "Link") == nil {
		c.differf("no header Link")
	}

	listed := headerRE.FindAllStringSubmatch(c.docs.Whole("rate-limits#checking-rate-limit-details"), -1)
	var every []string
	all := make([]string, 0, len(listed))
	for _, m := range listed {
		all = append(all, m[1])
		if !strings.Contains(m[1], "DeepBuildsList") {
			every = append(every, m[1])
		}
	}
	all = append(all, warningRE.FindAllString(c.docs.Whole("rate-limits#exceeding-the-rate-limit"), -1)...)
	c.same("x-every-response", texts(c.desc.Extension("x-every-response")), every)
	limited, _ := c.desc.Components("responses", "RateLimitExceeded")["headers"].(Node)
	c.same("the headers of RateLimitExceeded", sortedKeys(limited), all)
	for _, name := range all {
		kind := "integer"
		if strings.HasSuffix(name, "Scope") || strings.HasSuffix(name, "Warning") {
			kind = "string"
		}
		if got := c.desc.Components("headers", name)["schema"]; !reflect.DeepEqual(got, Node{"type": kind}) {
			c.differf("the header %s is %v, want %s", name, got, kind)
		}
	}
	c.pathParameters()
}

// pathParameters: a build's number is a number, and any other parameter a string.
func (c *comparison) pathParameters() {
	for _, op := range c.desc.Operations {
		for _, segment := range segmentRE.FindAllStringSubmatch(op.Path, -1) {
			want := Node{"type": "string"}
			if segment[1] == "build.number" {
				want = Node{"type": "integer"}
			}
			if got := c.desc.Components("parameters", segment[1])["schema"]; !reflect.DeepEqual(got, want) {
				c.differf("the parameter %s is %v, want %v", segment[1], got, want)
			}
		}
	}
}
