package workflowplan

import (
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
)

// dispatchInputs are what a workflow_dispatch trigger of the text declares.
func dispatchInputs(t *testing.T, inputs string) []workflowfile.Input {
	t.Helper()
	w, refusals := workflowfile.Read([]byte("on:\n  workflow_dispatch:\n    inputs:\n" + inputs + "jobs: {a: {runs-on: x, steps: [{run: a}]}}\n"))
	if len(refusals) > 0 {
		t.Fatal(refusals)
	}
	return w.On[0].Inputs
}

const everyType = `      level: {type: choice, options: [info, warning], default: warning, required: true}
      dry: {type: boolean}
      loud: {type: boolean, default: true}
      count: {type: number}
      size: {type: number, default: 3}
      where: {type: environment}
      tag: {required: true}
      note: {type: string}
`

// TestDispatchInputs: what each type of input is in each of the two contexts, and what is
// refused. The types, the defaults and what each context has are documented; the words are
// remembered, and what an input without a value is, believed (A71):
// https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#onworkflow_dispatchinputs
func TestDispatchInputs(t *testing.T) {
	t.Parallel()
	declared := dispatchInputs(t, everyType)
	got, err := Dispatch(declared, map[string]string{"tag": "v1", "dry": "true", "count": "1.50", "where": "prod"})
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"level": "warning", "dry": "true", "loud": "true", "count": "1.50", "size": "3", "where": "prod", "tag": "v1"}; !maps.Equal(got.Texts, want) {
		t.Errorf("github.event.inputs: %v, want %v", got.Texts, want)
	}
	var b strings.Builder
	got.Context.writeJSON(&b, false, "")
	if want := `{"level":"warning","dry":true,"loud":true,"count":"1.50","size":"3","where":"prod","tag":"v1","note":""}`; b.String() != want {
		t.Errorf("inputs: %s, want %s", b.String(), want)
	}
	if got, err := Dispatch(nil, nil); err != nil || got.Texts != nil {
		t.Errorf("without inputs: %v, %v", got.Texts, err)
	}

	for _, c := range []struct {
		name string
		sent map[string]string
		want error
		says string
	}{
		{"none that is required", nil, ErrInputRefused, "Required input 'tag' not provided"},
		{"an empty one", map[string]string{"tag": ""}, ErrInputRefused, "Required input 'tag' not provided"},
		{"an empty one that has a default", map[string]string{"tag": "x", "level": ""}, ErrInputRefused, "Required input 'level' not provided"},
		{"two that aren't there", map[string]string{"tag": "x", "Tag": "x", "a\"b": "y"}, ErrInputRefused, `Unexpected inputs provided: ["Tag", "a\"b"]`},
		{"no option", map[string]string{"tag": "x", "level": "Info"}, ErrInputRefused, "Provided value 'Info' for input 'level' not in the list of allowed values"},
		{"no boolean", map[string]string{"tag": "x", "dry": "yes"}, ErrInputRefused, "'yes' for input 'dry' is not a boolean"},
		{"a boolean in capitals", map[string]string{"tag": "x", "dry": "True"}, ErrInputUnclear, "open question A71"},
		{"an empty boolean", map[string]string{"tag": "x", "dry": ""}, ErrInputUnclear, "open question A71"},
		{"no number", map[string]string{"tag": "x", "count": "ten"}, ErrInputRefused, "'ten' for input 'count' is not a number"},
		{"a number JSON hasn't", map[string]string{"tag": "x", "count": "0x10"}, ErrInputRefused, "is not a number"},
		{"another", map[string]string{"tag": "x", "count": ".5"}, ErrInputUnclear, "open question A71"},
		{"an empty number", map[string]string{"tag": "x", "count": ""}, ErrInputUnclear, "open question A71"},
	} {
		if _, err := Dispatch(declared, c.sent); !errors.Is(err, c.want) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want %q", c.name, err, c.says)
		}
	}
	for name, inputs := range map[string]string{
		"an expression":            "      a: {default: '${{ github.ref }}'}\n",
		"a boolean that isn't one": "      a: {type: boolean, default: 'on'}\n",
	} {
		if _, err := Dispatch(dispatchInputs(t, inputs), nil); !errors.Is(err, ErrInputUnclear) {
			t.Errorf("a default that is %s: %v", name, err)
		}
	}
}
