package catalogue_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/catalogue"
	"github.com/jay-aye-see-kay/digital-twins/internal/catalogue/sample"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

type domain struct{ payload eventlog.Payload }

func (d domain) Payloads() []eventlog.Payload { return []eventlog.Payload{d.payload} }
func (domain) Check(eventlog.Event) error     { return nil }
func (domain) Apply(eventlog.Event)           {}

func render(p eventlog.Payload, words map[reflect.Type]string, seeds ...string) (string, error) {
	t := catalogue.Twin{Name: "a-twin", Intro: "A test's.", Domains: []catalogue.Domain{{Title: "One", Domain: domain{p}}}, Words: words}
	for _, s := range seeds {
		t.Seeds = append(t.Seeds, []byte(s))
	}
	text, err := catalogue.Render("../..", t)
	return string(text), err //nolint:wrapcheck // the error is what is tested
}

func TestRender(t *testing.T) {
	t.Parallel()
	text, err := render(sample.Happened{}, nil,
		`{"extends":"x"}`+"\n\n"+`{"seq":1,"at":"2026-01-01T00:00:00Z","actor":"a","type":"happened","payload":{"name":"longer"}}`+"\n"+
			`{"actor":"a","type":"happened","payload":{"name":"<b>"}}`+"\n"+`{"actor":"a","type":"happened","payload":{"name":"c d"}}`+"\n",
		`{"actor":"a","type":"other","payload":{"name":"`+strings.Repeat("x", 700)+`"}}`)
	if err != nil {
		t.Fatal(err)
	}
	const want = "\n## One\n\n### `happened`\n\nSomething happening, or not. ([source](../internal/catalogue/sample/sample.go))\n\n" +
		"**It can't be scheduled**: its time is no later than the clock's.\n\n" +
		"Has `name`, `colour` (`\"red\"` or `\"blue\"`), `at` (a time), `log` (a text, or for a large one the `digest` and `size` of a blob put at `/_twin/blobs`), `n` (a number). " +
		"May have `parts` (a list of [Part](#part)), `labels` (an object of texts), `raw` (any JSON), `yes` (true or false), `clear` (a text or null).\n\n" +
		"```json\n{\"actor\":\"a\",\"type\":\"happened\",\"payload\":{\"name\":\"<b>\"}}\n```\n\n" +
		"## What members have\n\n### Part\n\nA part, with another in it.\n\nHas `within` ([Within](#within)).\n\n### Within\n\nThe innermost.\n\nHas nothing: `{}`.\n"
	if _, got, _ := strings.Cut(text, "the event is held to.\n"); got != want {
		t.Errorf("it is\n%s\nwant\n%s", got, want)
	}
	if text, err := render(sample.Odd{}, map[reflect.Type]string{reflect.TypeFor[sample.Own](): "one"}); err != nil || !strings.Contains(text, "\nHas `own` (one).\n") {
		t.Errorf("a type with words: %v\n%s", err, text)
	}
}

func TestWhatCantBeDescribed(t *testing.T) {
	t.Parallel()
	for want, p := range map[string]eventlog.Payload{
		"has no comment that says what it is": sample.Undescribed{},
		"has no name in JSON":                 sample.Nameless{},
		"no words for a complex128":           sample.Unwritable{},
		"writes its own JSON":                 sample.Odd{},
	} {
		if _, err := render(p, nil); !errors.Is(err, catalogue.ErrCatalogue) || !strings.Contains(err.Error(), want) {
			t.Errorf("%v, want %s", err, want)
		}
	}
	if _, err := render(sample.Happened{}, nil, "nope\n"); !errors.Is(err, catalogue.ErrCatalogue) {
		t.Errorf("a seed that isn't JSON: %v", err)
	}
}
