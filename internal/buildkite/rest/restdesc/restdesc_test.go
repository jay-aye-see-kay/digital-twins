package restdesc

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest/docpages"
)

const specs = "../../../../specs/buildkite"

func load(t *testing.T) (*Description, *docpages.Docs) {
	t.Helper()
	desc, err := Load(specs + "/rest.yaml")
	if err != nil {
		t.Fatal(err)
	}
	docs, err := docpages.Read(os.DirFS(specs + "/pages"))
	if err != nil {
		t.Fatal(err)
	}
	return desc, docs
}

// undescribed is the documented endpoints a description has no operation for,
// as "GET /v2/user (user#get-the-current-user)".
func undescribed(ops []Operation, documented []docpages.Endpoint) []string {
	has := map[string]bool{}
	for _, op := range ops {
		has[op.Method+" "+Blank(op.Path)] = true
	}
	var out []string
	for _, e := range documented {
		if !has[e.Method+" "+Blank(e.Path)] {
			out = append(out, e.Method+" "+e.Path+" ("+e.Page+")")
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func TestEveryDocumentedEndpointIsDescribed(t *testing.T) {
	t.Parallel()
	desc, docs := load(t)
	for _, e := range undescribed(desc.Operations, docs.Endpoints()) {
		t.Errorf("the pages document %s, and specs/buildkite/rest.yaml has no operation for it", e)
	}
}

// The test above names what is missing: each operation in turn is taken away.
func TestAMissingEndpointIsNamed(t *testing.T) {
	t.Parallel()
	desc, docs := load(t)
	documented := docs.Endpoints()
	for i, op := range desc.Operations {
		if extension(op) || op.Believed != "" {
			continue // no page has an endpoint for it
		}
		missing := undescribed(slices.Concat(desc.Operations[:i], desc.Operations[i+1:]), documented)
		if len(missing) == 0 || !strings.HasPrefix(Blank(missing[0]), op.Method+" "+Blank(op.Path)) {
			t.Errorf("without %s, the missing endpoints are %q", op.ID, missing)
		}
	}
}

// extension says whether an operation is another format of one the pages have,
// asked for by a file extension.
func extension(op Operation) bool {
	return strings.HasSuffix(op.Path, ".txt") || strings.HasSuffix(op.Path, ".html")
}

// And the other way: an operation is an endpoint of the pages, or a file
// extension its page names, or says why it is here (x-believed).
func TestEveryOperationIsDocumented(t *testing.T) {
	t.Parallel()
	desc, docs := load(t)
	documented := map[string]bool{}
	for _, e := range docs.Endpoints() {
		documented[e.Method+" "+Blank(e.Path)] = true
	}
	for _, op := range desc.Operations {
		has := documented[op.Method+" "+Blank(op.Path)]
		if extension(op) {
			has = docs.Names(op.Page, op.Path[strings.LastIndex(op.Path, "."):])
		}
		if has == (op.Believed != "") {
			t.Errorf("%s: on the pages %t, and x-believed is %q: it should have one or the other", op.ID, has, op.Believed)
		}
	}
}

// Each operation is where its x-page says, with the scopes, the statuses and
// the error bodies the page gives.
func TestOperationsAgreeWithTheirPages(t *testing.T) {
	t.Parallel()
	desc, docs := load(t)
	for _, op := range desc.Operations {
		if _, ok := docs.Section(op.Page); !ok {
			t.Errorf("%s: no section %s on the pages", op.ID, op.Page)
			continue
		}
		if strings.HasPrefix(op.Believed, "the page names") {
			continue // nothing on the page is about it
		}
		if scopes, says := docs.Scopes(op.Page); says != op.HasScopes || !slices.Equal(scopes, op.Scopes) {
			t.Errorf("%s: x-scopes is %v (%t), and the page's %v (%t)", op.ID, op.Scopes, op.HasScopes, scopes, says)
		}
		for _, s := range docs.Successes(op.Page) {
			if !slices.Contains(op.Statuses(), s) {
				t.Errorf("%s: the page has a %s, the description %v", op.ID, s, op.Statuses())
			}
		}
		if described(op) && !extension(op) {
			checkRefusals(t, desc, op, docs.Refusals(op.Page))
		}
	}
}

// described says whether an operation's answers are described, not just named.
func described(op Operation) bool {
	return slices.Contains(op.Statuses(), "429")
}

func checkRefusals(t *testing.T, desc *Description, op Operation, documented []docpages.Refusal) {
	t.Helper()
	bodies := map[string][]string{}
	for _, r := range documented {
		if !slices.Contains(op.Statuses(), r.Status) {
			t.Errorf("%s: the page has a %s, the description %v", op.ID, r.Status, op.Statuses())
		}
		if r.Body != "" {
			bodies[r.Status] = append(bodies[r.Status], r.Body)
		}
	}
	for _, status := range op.Statuses() {
		for _, body := range op.Messages(status) {
			var v any
			if json.Unmarshal([]byte(body), &v) != nil {
				continue // "errors": [ ... ]
			}
			for _, diff := range desc.Check(desc.Answer(op, status), v, nil) {
				t.Errorf("%s: a quoted %s's %s", op.ID, status, diff)
			}
		}
		if got := op.Messages(status); !slices.Equal(got, bodies[status]) {
			t.Errorf("%s: the bodies of a %s are\n%q, and the page's\n%q", op.ID, status, got, bodies[status])
		}
	}
}

// unreadable is the one example that isn't JSON even when mended: a piece of
// its answer is missing from the page.
const unreadable = "pipelines#create-a-visual-step-pipeline"

// seen is what the examples show of a property.
type seen struct{ value, null bool }

// pagesOf is the sections about an operation: two where the pages describe it
// once for each kind of thing it makes.
func pagesOf(op Operation) []string {
	switch op.ID {
	case "pipelines/create-pipeline":
		return []string{op.Page, unreadable}
	case "queues/create-queue":
		return []string{op.Page, "clusters/queues#create-a-buildkite-hosted-queue"}
	}
	return []string{op.Page}
}

// examples checks each example on the pages against the description, and
// returns what they show of each property, by "Schema.property".
func examples(t *testing.T, desc *Description, docs *docpages.Docs) map[string]seen {
	t.Helper()
	shown := map[string]seen{}
	see := func(component, property string, v any) {
		s := shown[component+"."+property]
		shown[component+"."+property] = seen{value: s.value || v != nil, null: s.null || v == nil}
	}
	fit := func(page string, schema Node, bodies []any, err error) {
		t.Helper()
		if errors.Is(err, docpages.ErrNotJSON) && page == unreadable {
			return
		}
		if err != nil {
			t.Error(err)
		}
		for _, body := range bodies {
			for _, diff := range desc.Check(schema, body, see) {
				t.Errorf("%s: the example's %s", page, diff)
			}
		}
	}
	for _, op := range desc.Operations {
		for _, page := range pagesOf(op) {
			if schema := op.Body(); schema != nil {
				sent, err := docs.Sent(page)
				fit(page, schema, sent, err)
			}
			for _, status := range docs.Successes(page) {
				schema := desc.Answer(op, status)
				if schema == nil {
					continue
				}
				answers, err := docs.Examples(page)
				if op.ID == "builds/get-build" && len(answers) == 2 {
					// The second is a trigger step's job, not a build.
					fit(page, Node{"$ref": "#/components/schemas/Job"}, answers[1:], nil)
					answers = answers[:1]
				}
				fit(page, schema, answers, err)
			}
		}
	}
	// The page gives no status for this one, so the loop has passed it by.
	concurrency, err := docs.Examples("jobs#get-job-concurrency")
	fit("jobs#get-job-concurrency", Node{"$ref": "#/components/schemas/JobConcurrency"}, concurrency, err)
	limited, err := docs.Examples("rate-limits#exceeding-the-rate-limit")
	fit("rate-limits#exceeding-the-rate-limit", Node{"$ref": "#/components/schemas/RateLimitExceeded"}, limited, err)
	return shown
}

func TestExamplesFitTheDescription(t *testing.T) {
	t.Parallel()
	desc, docs := load(t)
	shown := examples(t, desc, docs)
	if len(shown) < 200 {
		t.Errorf("the examples show %d properties; want the pages' few hundred", len(shown))
	}
}

// Each field names the page it is from, which names it; and says what is
// believed of it exactly when the pages don't settle it.
func TestFieldsAreLabelled(t *testing.T) {
	t.Parallel()
	desc, docs := load(t)
	shown := examples(t, desc, docs)
	answers := answerSchemas(desc)
	for name, s := range desc.Schemas() {
		schema, _ := s.(Node)
		properties, _ := schema["properties"].(Node)
		for field, p := range properties {
			prop, _ := p.(Node)
			at, page := name+"."+field, str(prop, "x-page")
			if _, ok := docs.Section(page); !ok || !docs.Names(page, field) {
				t.Errorf("%s: its x-page is %q, which doesn't name it", at, page)
			}
			if !answers[name] {
				continue // a request's: nothing the twin says
			}
			believed := strings.Fields(str(prop, "x-believed"))
			if got := slices.Contains(believed, "type"); got == (shown[at].value || onVisualSteps(docs, name, field)) {
				t.Errorf("%s: an example shows a value %t, and its type is marked believed %t", at, !got, got)
			}
			nullable, _ := prop["nullable"].(bool)
			unsaid := nullable && !shown[at].null && !docs.SaysNull(page, field)
			if got := slices.Contains(believed, "nullable"); got != unsaid {
				t.Errorf("%s: nullable is %t, on the pages %t, and marked believed %t", at, nullable, !unsaid, got)
			}
		}
	}
}

// onVisualSteps says whether the unreadable example shows a value of a visual
// step's field: "key": anything but null.
func onVisualSteps(docs *docpages.Docs, schema, field string) bool {
	s, _ := docs.Section(unreadable)
	text := s.Text
	switch schema {
	case "PipelineStep":
	case "TriggerStepBuild": // inside a trigger step's build
		_, text, _ = strings.Cut(text, `"build": {`)
		text, _, _ = strings.Cut(text, "}")
	default:
		return false
	}
	for _, m := range regexp.MustCompile(`"`+field+`": (\S+)`).FindAllStringSubmatch(text, -1) {
		if !strings.HasPrefix(m[1], "null") {
			return true
		}
	}
	return false
}

// answerSchemas is the schemas an answer reaches.
func answerSchemas(desc *Description) map[string]bool {
	reached := map[string]bool{}
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case []any:
			for _, x := range v {
				walk(x)
			}
		case Node:
			if ref := str(v, "$ref"); strings.Contains(ref, "/schemas/") {
				name := ref[strings.LastIndex(ref, "/")+1:]
				if !reached[name] {
					reached[name] = true
					walk(desc.Schemas()[name])
				}
			}
			for x := range maps.Values(v) {
				walk(x)
			}
		}
	}
	for _, op := range desc.Operations {
		for _, status := range op.Statuses() {
			if strings.HasPrefix(status, "2") {
				if schema := desc.Answer(op, status); schema != nil {
					walk(schema)
				}
			}
		}
	}
	return reached
}

// The description is valid, and invalid ones are refused.
func TestInvalidDescriptionsAreRefused(t *testing.T) {
	t.Parallel()
	const head = `{"openapi": "3.0.3", "info": {"title": "t", "version": "1"}, "paths": `
	op := func(id string) string {
		return `{"get": {"operationId": "` + id + `", "responses": {"200": {"description": "OK"}}}}`
	}
	for name, c := range map[string]struct {
		text string
		want error
	}{
		"not YAML":         {"{", ErrInvalid},
		"a lost reference": {head + `{"/a": {"get": {"operationId": "a", "responses": {"200": {"$ref": "#/components/responses/x"}}}}}}`, ErrInvalid},
		"an operationId":   {head + `{"/a": ` + op("x") + `, "/b": ` + op("x") + `}}`, ErrInvalid}, // ogen's own check
		"no operationId":   {head + `{"/a": ` + op("") + `}}`, ErrDuplicate},
		"no paths":         {`{"openapi": "3.0.3", "info": {"title": "t", "version": "1"}}`, ErrShape},
	} {
		if _, err := Parse([]byte(c.text)); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

// Check tells a body that fits from one that doesn't, by where they part.
func TestCheckNamesTheDifference(t *testing.T) {
	t.Parallel()
	desc, docs := load(t)
	user := func(change func(map[string]any)) any {
		bodies, err := docs.Examples("user#get-the-current-user")
		if err != nil || len(bodies) != 1 {
			t.Fatalf("the user's example: %d, %v", len(bodies), err)
		}
		u, _ := bodies[0].(map[string]any)
		change(u)
		return u
	}
	schema := Node{"$ref": "#/components/schemas/User"}
	for name, c := range map[string]struct {
		change func(map[string]any)
		want   []string
	}{
		"the example":      {func(map[string]any) {}, nil},
		"a missing field":  {func(u map[string]any) { delete(u, "email") }, []string{"$: lacks email"}},
		"an unknown field": {func(u map[string]any) { u["login"] = "x" }, []string{"$: login isn't described"}},
		"a null":           {func(u map[string]any) { u["name"] = nil }, []string{"$.name: null, which isn't allowed"}},
		"a type":           {func(u map[string]any) { u["id"] = 1.0 }, []string{"$.id: integer, want string"}},
	} {
		if got := desc.Check(schema, user(c.change), nil); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	if got := desc.Check(Node{"$ref": "#/components/schemas/Artifact"}, map[string]any{"state": "gone"}, nil); !slices.Contains(got, "$.state: gone isn't one of [new error finished deleted expired]") {
		t.Errorf("a state that isn't one: %q", got)
	}
}
