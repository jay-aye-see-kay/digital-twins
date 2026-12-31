package rest

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
)

// TestObjEncodesAsEachValueDoes checks that an object's keys and values are written as encoding/json
// writes each, however deep, in the order they were set, and that one it can't write fails.
func TestObjEncodesAsEachValueDoes(t *testing.T) {
	t.Parallel()
	owner := newObj().set("a<b>&c  é\"\\", 1)
	check := func(v any) {
		want, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		got, err := newObj().set("z", v).set("a", []*obj{newObj().set("k", v), nil}).MarshalJSON()
		if want := fmt.Sprintf(`{"z":%s,"a":[{"k":%s},null]}`, want, want); err != nil || string(got) != want {
			t.Errorf("%T: %s, %v, want %s", v, got, err, want)
		}
	}
	for _, v := range []any{
		nil, true, false, 0, -7, int64(1) << 60, 1.5, 1e21, uint8(3), "\xff", "", "plain ~ text",
		[]string{"<", ">"}, map[string]any{"z": owner, "a": 1}, []any{owner, 1.5, nil}, []string(nil), (*obj)(nil), []*obj(nil), []*obj{},
	} {
		check(v)
	}
	for c := range rune(0x2100) { // each byte, and what json.Marshal escapes past them
		check(string(c))
	}
	if _, err := newObj().set("ok", 1).set("inner", newObj().set("nan", math.NaN())).MarshalJSON(); !errors.Is(err, ErrRepresentation) {
		t.Errorf("NaN: %v", err)
	}
}

// TestDecodeIntoFailsOnWhatDoesNotFit checks the representation check:
// a body that fits its type passes, and one with a key the type doesn't have, or
// without one it needs, fails.
func TestDecodeIntoFailsOnWhatDoesNotFit(t *testing.T) {
	t.Parallel()
	label := func() *obj {
		return newObj().set("id", int64(7)).set("node_id", "LA_x").set("url", "http://twin.test/repos/a/b/labels/bug").
			set("name", "bug").set("description", nil).set("color", "d73a4a").set("default", true).
			set("archived_at", nil).set("archived_by", nil)
	}
	var out oas.Label
	if err := decodeInto(label(), &out); err != nil {
		t.Errorf("a label that fits: %v", err)
	}
	err := decodeInto(label().set("unknown_key", 1), &out)
	if !errors.Is(err, ErrRepresentation) || !strings.Contains(err.Error(), `unexpected field "unknown_key"`) {
		t.Errorf("a key the type doesn't have: %v", err)
	}
	lacking := label()
	lacking.without("name")
	if err := decodeInto(lacking, &out); !errors.Is(err, ErrRepresentation) {
		t.Errorf("without a key that is required: %v", err)
	}
}
