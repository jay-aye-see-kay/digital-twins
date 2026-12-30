package control

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// What the twins' own Arranges share.

// Tokens are the writes that have somebody hold these tokens, by their own strings, and not the
// null ones. One that is so already takes none. held says whose a token is, "" for one that
// nobody has, and whether it is t, and change is the write that makes it t, or that takes it
// away for nil.
func Tokens[T any](who string, tokens map[string]*T, held func(token string, t *T) (holder string, is bool, err error), change func(token string, t *T) eventlog.Payload) (writes []eventlog.Draft, err error) {
	for _, token := range slices.Sorted(maps.Keys(tokens)) {
		t := tokens[token]
		holder, is, err := held(token, t)
		switch {
		case err != nil:
			return nil, err
		case t == nil && holder != "" && !strings.EqualFold(holder, who):
			return nil, fmt.Errorf("%w: %s has no token %q", eventlog.ErrReference, who, token)
		case t == nil && holder != "", t != nil && !is:
			writes = append(writes, eventlog.Draft{Actor: eventlog.HarnessActor, Payload: change(token, t)})
		}
	}
	return writes, nil
}

// Same refuses to change what is said once, as something is made, and told again.
func Same[T comparable](what string, told *T, is T) error {
	if told == nil || *told == is {
		return nil
	}
	return fmt.Errorf("%w: the %s is %v since it was made, and the twin has it change no more", eventlog.ErrInvalid, what, is)
}
