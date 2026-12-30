package workflowplan

import (
	"encoding/json"
	"reflect"
	"testing"
)

// TestKept: a value is the same once it was kept, what isn't known in it too.
func TestKept(t *testing.T) {
	t.Parallel()
	for name, v := range map[string]Value{
		"unknown": {}, "null": Null(), "true": Bool(true), "false": Bool(false), "a number": Number(-1.5), "a text": Text("a\n\"b\""), "an empty text": Text(""),
		"a list": List(Null(), Text("a"), Value{}), "an empty list": List(), "an empty map": Map(),
		"a map":         Map(Field{"b", Number(1)}, Field{"A", Map(Field{"c", List(Text("d"))})}, Field{"e", Value{}}),
		"part of one":   Part(Field{"a", Null()}),
		"with the rest": Vars(Field{"NAME", Text("x")}),
	} {
		text, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var got Value
		if err := json.Unmarshal(text, &got); err != nil {
			t.Fatalf("%s: %s: %v", name, text, err)
		}
		again, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		if told, unknown := v.Told(); string(again) != string(text) || got.open() != v.open() {
			t.Errorf("%s: %s, and then %s", name, text, again)
		} else if toldAgain, unknownAgain := got.Told(); toldAgain != told || !reflect.DeepEqual(unknown, unknownAgain) {
			t.Errorf("%s: it says %s, and then %s", name, told, toldAgain)
		}
	}
}
