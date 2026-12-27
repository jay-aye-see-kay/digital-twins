package workflowplan

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
)

// What a workflow_dispatch gives its workflow (card 338, docs/actions.md#inputs): the inputs
// that were sent, by what the file says of each.

// Why a dispatch's inputs aren't taken.
var (
	// ErrInputRefused is GitHub's refusal. What follows its words is GitHub's message, which
	// is remembered and not captured (A71).
	ErrInputRefused = errors.New("the workflow refuses its inputs")
	// ErrInputUnclear is a value that GitHub may take or not: the twin's refusal.
	ErrInputUnclear = errors.New("what GitHub makes of an input isn't known (docs/actions.md, open question A71)")
)

// The types of an input whose value isn't any text.
const (
	inputBoolean = "boolean"
	inputNumber  = "number"
	inputChoice  = "choice"
)

// Dispatched are the inputs of a run that was dispatched.
type Dispatched struct {
	// Texts are `github.event.inputs`, "where all input values are strings": what was sent,
	// and the default of what wasn't. One with neither isn't there (believed). It is nil if
	// there is none.
	Texts map[string]string
	// Context is `inputs`, where "boolean inputs are Booleans, and all other declared types,
	// including number, are strings". It has every input of the file: one with neither value
	// nor default is false or empty, as a called workflow's is (believed for a dispatch).
	Context Value
}

// Dispatch reads what was sent for the inputs that a workflow_dispatch trigger declares.
func Dispatch(declared []workflowfile.Input, sent map[string]string) (Dispatched, error) {
	var unexpected []string
	for _, name := range slices.Sorted(maps.Keys(sent)) {
		if !slices.ContainsFunc(declared, func(in workflowfile.Input) bool { return in.Name == name }) {
			unexpected = append(unexpected, strconv.Quote(name))
		}
	}
	if len(unexpected) > 0 {
		return Dispatched{}, fmt.Errorf("%w: Unexpected inputs provided: [%s]", ErrInputRefused, strings.Join(unexpected, ", "))
	}
	out := Dispatched{}
	fields := make([]Field, 0, len(declared))
	for _, in := range declared {
		text, given := sent[in.Name]
		if in.Required && text == "" && (given || in.Default == nil) {
			return Dispatched{}, fmt.Errorf("%w: Required input '%s' not provided", ErrInputRefused, in.Name)
		}
		if given {
			if err := checkInput(in, text); err != nil {
				return Dispatched{}, err
			}
		} else if in.Default != nil {
			text, given = in.Default.Text, true
			if strings.Contains(text, "${{") || checkInput(in, text) != nil {
				return Dispatched{}, fmt.Errorf("%w: the default %q of %q, which is a %s", ErrInputUnclear, text, in.Name, in.Type)
			}
		}
		if given {
			if out.Texts == nil {
				out.Texts = map[string]string{}
			}
			out.Texts[in.Name] = text
		}
		value := Text(text)
		if in.Type == inputBoolean {
			value = Bool(text == "true")
		}
		fields = append(fields, Field{Name: in.Name, Value: value})
	}
	out.Context = Map(fields...)
	return out, nil
}

// checkInput checks a value by its input's type. An environment is any text: the twin has
// none to look it up in.
func checkInput(in workflowfile.Input, text string) error {
	unclear := fmt.Errorf("%w: %q for %q, which is a %s", ErrInputUnclear, text, in.Name, in.Type)
	switch in.Type {
	case inputBoolean:
		switch {
		case text == "true" || text == "false":
			return nil
		case text == "" || strings.EqualFold(text, "true") || strings.EqualFold(text, "false"):
			return unclear
		}
		return fmt.Errorf("%w: Provided value '%s' for input '%s' is not a boolean", ErrInputRefused, text, in.Name)
	case inputNumber:
		if _, err := strconv.ParseFloat(text, 64); text == "" || err == nil && !json.Valid([]byte(text)) {
			return unclear
		} else if err != nil {
			return fmt.Errorf("%w: Provided value '%s' for input '%s' is not a number", ErrInputRefused, text, in.Name)
		}
	case inputChoice:
		switch {
		case slices.Contains(in.Options, text):
			return nil
		case text == "":
			return unclear
		}
		return fmt.Errorf("%w: Provided value '%s' for input '%s' not in the list of allowed values", ErrInputRefused, text, in.Name)
	}
	return nil
}

// Texts is a map of texts as a value.
func Texts(of map[string]string) Value {
	fields := make([]Field, 0, len(of))
	for _, name := range slices.Sorted(maps.Keys(of)) {
		fields = append(fields, Field{Name: name, Value: Text(of[name])})
	}
	return Map(fields...)
}
