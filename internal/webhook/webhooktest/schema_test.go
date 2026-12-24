package webhooktest

import (
	"errors"
	"strings"
	"testing"
)

const testSchemas = `{"bodies": {"thing made": "thing-made"}, "schemas": {
"thing-made": {"type": "object", "required": ["action", "thing", "count"], "properties": {
	"action": {"type": "string", "enum": ["made"]}, "tags": {"type": "array", "maxItems": 2, "items": {"type": "string", "enum": ["old"]}}, "count": {"type": "integer", "minimum": 0, "maximum": 10}, "note": {"type": "string"},
	"at": {"type": "string", "format": "date-time", "nullable": true}, "thing": {"$ref": "thing"},
	"owner": {"nullable": true, "anyOf": [{"$ref": "thing"}, {"type": "string"}]},
	"when": {"oneOf": [{"type": "integer"}, {"type": "string"}]},
	"both": {"allOf": [{"type": "object", "properties": {"a": {"type": "string"}, "in": {"type": "object", "properties": {"c": {"type": "string"}}}}}, {"type": "object", "properties": {"b": {"type": "string"}, "in": {"type": "object", "properties": {"d": {"type": "string"}}}}}]},
	"things": {"type": "array", "items": {"$ref": "thing"}}, "deep": {"type": "object", "required": ["id", "undescribed"], "properties": {"id": {"type": "integer"}, "by": {"type": "object", "properties": {"id": {"type": "integer"}, "email": {"type": "string"}}}}}, "free": {"type": "object", "additionalProperties": {"type": "string"}},
	"may": {"type": "object", "properties": {"read": {"type": "string"}, "write": {"type": "string"}, "in": {"type": "object", "properties": {"it": {"type": "string"}}}}}}},
"thing": {"type": "object", "properties": {"url": {"type": "string", "format": "uri"}, "extra": {"type": "string"}}}}}`

const testOmitted = `# a comment
thing-*.note why
?thing.extra sometimes
thing-*.*.by.email at any depth
?thing-made.may.* every member
`

const testCorrected = `# a comment
thing-made.deep.more extra captured
thing-made.*.by.id null captured
thing-made.tags[] value:new the list is behind
thing-made.tags[] value:novel the list is behind
`

// TestValidatorFindsWhatIsWrong: a payload that breaks its schema fails, and so
// does one with a field too many or too few.
func TestValidatorFindsWhatIsWrong(t *testing.T) {
	t.Parallel()
	v, err := newValidator([]byte(testSchemas), testOmitted, testCorrected)
	if err != nil {
		t.Fatal(err)
	}
	const good = `{"action":"made","tags":["novel","new"],"count":1,"at":null,"thing":{"url":"http://a.test/"},"owner":null,"when":1,"both":{"a":"x","b":"y","in":{"c":"x","d":"y"}},"things":[{"url":"http://a.test/","extra":"e"}],"deep":{"id":1,"undescribed":true,"more":1,"by":{"id":null}},"free":{"any":"s"},"may":{"write":"w","in":{"it":"i"}}}`
	if got := v.Payload("thing made", []byte(good)); len(got) != 0 {
		t.Fatalf("a good payload: %q", got)
	}
	for _, tc := range []struct{ from, to, want string }{
		{`"action":"made"`, `"action":"lost"`, "action: is lost, not one of"},
		{`"novel","new"`, `"newer"`, "tags[0]: is newer, not one of"},
		{`"novel","new"`, `"old","old","old"`, "tags: has 3 items, more than the schema's 2"},
		{`"count":1,`, ``, "count: is required and missing"},
		{`"when":1,`, ``, "when: is in GitHub's schema and missing"},
		{`"when":1`, `"when":true`, "when: is true, not of type"},
		{`"count":1`, `"count":1.5`, "count: is 1.5, not of type integer"},
		{`"count":1`, `"count":-1`, "count: is -1, out of the range"},
		{`"count":1`, `"count":11`, "count: is 11, out of the range"},
		{`"count":1`, `"count":null`, "count: is null"},
		{`"count":1`, `"count":1,"more":2`, "more: isn't in GitHub's schema"},
		{`"count":1`, `"count":1,"note":"n"`, "note: is in omitted.txt as left out, and is rendered"},
		{`"at":null`, `"at":"yesterday"`, `at: is "yesterday", not a date-time`},
		{`"thing":{"url":"http://a.test/"}`, `"thing":{"url":"nowhere"}`, `thing.url: is "nowhere", not a uri`},
		{`"b":"y"`, `"b":"y","c":"z"`, "both.c: isn't in GitHub's schema"},
		{`"d":"y"`, `"d":5`, "both.in.d: is 5, not of type string"},
		{`"d":"y"`, `"d":"y","e":"z"`, "both.in.e: isn't in GitHub's schema"},
		{`"extra":"e"`, `"extra":5`, "things[0].extra: is 5, not of type string"},
		{`"any":"s"`, `"any":5`, "free.any: is 5, not of type string"},
		{`"undescribed":true,`, ``, "deep.undescribed: is required and missing"},
		{`"more":1`, `"most":1`, "deep.most: isn't in GitHub's schema"},
		{`"deep":{"id":1`, `"deep":{"id":null`, "deep.id: is null"},
		{`"by":{"id":null}`, `"by":{"id":null,"email":"e"}`, "deep.by.email: is in omitted.txt as left out, and is rendered"},
		{`"owner":null`, `"owner":{"url":5}`, "owner"},
		{`"it":"i"`, ``, "may.in.it: is in GitHub's schema and missing"},
		{`,"may":{"write":"w","in":{"it":"i"}}`, ``, "may: is in GitHub's schema and missing"},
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

// TestEmailFormat: a bot's noreply address is one, brackets and all.
func TestEmailFormat(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{
		"alice@example.com": true,
		"49699333+dependabot[bot]@users.noreply.github.com": true,
		"dependabot[bot]@example.com":                       false,
		"[bot]@users.noreply.github.com":                    false,
		"alice":                                             false,
	} {
		if got := isFormat("email", text); got != want {
			t.Errorf("%q is an email: %v, want %v", text, got, want)
		}
	}
}

// TestOmittedListIsChecked: every line has a reason and names a field there is,
// or for an extra one there isn't.
func TestOmittedListIsChecked(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{
		"thing.note why":                         "which no schema has",
		"nothing.url why":                        "which no schema has",
		"thing.url":                              "gives no reason",
		"thing.url why\nthing.url why":           "twice",
		"thing-made.*.by.name why":               "which no schema has",
		"thing-made.things[].url through a $ref": "which no schema has", // it is thing.url
	} {
		if _, err := newValidator([]byte(testSchemas), line, ""); !errors.Is(err, errSchemas) || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", line, err, want)
		}
	}
	for line, want := range map[string]string{
		"thing.more extra":                               "gives no reason",
		"thing.url extra why":                            "a field a schema lacks",
		"thing.more null why":                            "one there is",
		"thing.url other why":                            "want extra",
		"thing.url value: why":                           "want extra",
		"thing-made.count[] value:new why":               "want extra",
		"thing.more extra why\nthing.more extra why too": "twice",
		"thing-made.tags[] value:new why\nthing-made.tags[] value:new why too": "twice",
	} {
		if _, err := newValidator([]byte(testSchemas), "", line); !errors.Is(err, errSchemas) || !strings.Contains(err.Error(), want) {
			t.Errorf("corrected, %q: %v, want %q", line, err, want)
		}
	}
	Load(t) // the committed ones
}
