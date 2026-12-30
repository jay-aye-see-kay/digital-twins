package control

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// What the twins' own Arranges share.

// Tokens are the writes that have somebody hold these tokens, by their own strings. A T is what
// a body says of one: it is put onto how the token is, null takes it away, and one that is so
// already takes no write. held says whose a token is, "" for one that nobody has, and how it is;
// issue is the write that has it be a T, and revoke the one that takes it away.
func Tokens[T any](who string, tokens map[string]json.RawMessage, held func(token string) (holder string, is T, err error), issue func(token string, t T) eventlog.Payload, revoke func(token string) eventlog.Payload) (writes []Write, err error) {
	for _, token := range slices.Sorted(maps.Keys(tokens)) {
		member, gone := "tokens."+token, string(tokens[token]) == "null"
		holder, t, err := held(token)
		switch {
		case err != nil:
			return nil, err
		case holder != "" && !strings.EqualFold(holder, who):
			return nil, Of(member, fmt.Errorf("%w: it is the token of %s", eventlog.ErrNotAllowed, holder))
		case gone && holder == "":
			continue
		case gone:
			writes = append(writes, By(eventlog.HarnessActor, member, revoke(token)))
			continue
		}
		was, _ := json.Marshal(issue(token, t)) //nolint:errchkjson // it was read from one
		if err := Onto(tokens[token], &t); err != nil {
			return nil, Of(member, err)
		}
		p := issue(token, t)
		if now, _ := json.Marshal(p); holder == "" || !bytes.Equal(now, was) { //nolint:errchkjson // as above
			writes = append(writes, By(eventlog.HarnessActor, member, p))
		}
	}
	return writes, nil
}

// Merged is what there is by name, with what a body says of some: null takes one away.
func Merged[V any](is map[string]V, told map[string]*V) map[string]V {
	if told == nil {
		return is
	}
	out := map[string]V{}
	maps.Copy(out, is)
	for name, v := range told {
		if v == nil {
			delete(out, name)
		} else {
			out[name] = *v
		}
	}
	return out
}

// Same refuses to change a member that is said once, as something is made, and told again.
func Same[T comparable](member string, told *T, is T) error {
	if told == nil || *told == is {
		return nil
	}
	return Of(member, fmt.Errorf("%w: it was made with %v, and the twin has that change no more", eventlog.ErrInvalid, is))
}
