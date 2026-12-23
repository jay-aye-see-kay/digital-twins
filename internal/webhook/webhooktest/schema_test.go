package webhooktest

import (
	"errors"
	"strings"
	"testing"
)

const testSchemas = `{"bodies": {"thing made": "thing-made"}, "schemas": {
"thing-made": {"type": "object", "required": ["action", "thing", "count"], "properties": {
	"action": {"type": "string", "enum": ["made"]}, "count": {"type": "integer"}, "note": {"type": "string"},
	"at": {"type": "string", "format": "date-time", "nullable": true}, "thing": {"$ref": "thing"},
	"owner": {"nullable": true, "anyOf": [{"$ref": "thing"}, {"type": "string"}]},
	"when": {"oneOf": [{"type": "integer"}, {"type": "string"}]},
	"both": {"allOf": [{"type": "object", "properties": {"a": {"type": "string"}}}, {"type": "object", "properties": {"b": {"type": "string"}}}]},
	"things": {"type": "array", "items": {"$ref": "thing"}}, "free": {"type": "object", "additionalProperties": {"type": "string"}}}},
"thing": {"type": "object", "properties": {"url": {"type": "string", "format": "uri"}, "extra": {"type": "string"}}}}}`

const testOmitted = `# a comment
thing-*.note why
?thing.extra sometimes
`

// TestValidatorFindsWhatIsWrong: a payload that breaks its schema fails, and so
// does one with a field too many or too few.
func TestValidatorFindsWhatIsWrong(t *testing.T) {
	t.Parallel()
	v, err := newValidator([]byte(testSchemas), testOmitted)
	if err != nil {
		t.Fatal(err)
	}
	const good = `{"action":"made","count":1,"at":null,"thing":{"url":"http://a.test/"},"owner":null,"when":1,"both":{"a":"x","b":"y"},"things":[{"url":"http://a.test/","extra":"e"}],"free":{"any":"s"}}`
	if got := v.Payload("thing made", []byte(good)); len(got) != 0 {
		t.Fatalf("a good payload: %q", got)
	}
	for _, tc := range []struct{ from, to, want string }{
		{`"action":"made"`, `"action":"lost"`, "action: is lost, not one of"},
		{`"count":1,`, ``, "count: is required and missing"},
		{`"when":1,`, ``, "when: is in GitHub's schema and missing"},
		{`"when":1`, `"when":true`, "when: is true, not of type"},
		{`"count":1`, `"count":1.5`, "count: is 1.5, not of type integer"},
		{`"count":1`, `"count":null`, "count: is null"},
		{`"count":1`, `"count":1,"more":2`, "more: isn't in GitHub's schema"},
		{`"count":1`, `"count":1,"note":"n"`, "note: is in omitted.txt as left out, and is rendered"},
		{`"at":null`, `"at":"yesterday"`, `at: is "yesterday", not a date-time`},
		{`"thing":{"url":"http://a.test/"}`, `"thing":{"url":"nowhere"}`, `thing.url: is "nowhere", not a uri`},
		{`"b":"y"`, `"b":"y","c":"z"`, "both.c: isn't in GitHub's schema"},
		{`"extra":"e"`, `"extra":5`, "things[0].extra: is 5, not of type string"},
		{`"any":"s"`, `"any":5`, "free.any: is 5, not of type string"},
		{`"owner":null`, `"owner":{"url":5}`, "owner"},
	} {
		bad := strings.Replace(good, tc.from, tc.to, 1)
		if bad == good {
			t.Fatalf("%s isn't in the payload", tc.from)
		}
		if got := v.Payload("thing made", []byte(bad)); len(got) == 0 || !strings.Contains(strings.Join(got, "\n"), tc.want) {
			t.Errorf("%s: %q, want %q", tc.to, got, tc.want)
		}
	}
	if got := v.Payload("thing lost", []byte(good)); len(got) != 1 || !strings.Contains(got[0], "events.txt") {
		t.Errorf("a payload not listed: %q", got)
	}
}

// TestOmittedListIsChecked: every line has a reason and names a field there is.
func TestOmittedListIsChecked(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{
		"thing.note why":                         "which no schema has",
		"nothing.url why":                        "which no schema has",
		"thing.url":                              "gives no reason",
		"thing.url why\nthing.url why":           "twice",
		"thing-made.things[].url through a $ref": "which no schema has", // it is thing.url
	} {
		if _, err := newValidator([]byte(testSchemas), line); !errors.Is(err, errSchemas) || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", line, err, want)
		}
	}
	Load(t) // the committed one
}
