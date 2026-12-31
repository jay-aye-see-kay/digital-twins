package orgdomain

import (
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// ErrAppPermission is an App's bot whose installation, or job whose token, doesn't have the
// permission that a write needs on the repository (GitHub: "Resource not accessible by
// integration"). It wraps write.ErrNotAllowed.
var ErrAppPermission = fmt.Errorf("%w: the App's installation doesn't grant this", write.ErrNotAllowed)

// ErrUnmapped means that a check refused an API's write in a way that the operation has no answer
// of GitHub's for: a bug of the twin's, never a guess. The operation should have looked first, or
// have mapped it.
var ErrUnmapped = errors.New("the domain refused a write its operation doesn't map")

// Refusals are what an API's operation answers as the check refuses its write, by the kind of
// refusal (package write's sentinels) or by a particular one. Each gives the operation's
// error, or nil where the write is none and GitHub calls that a success. One that is nil leaves
// that refusal unmapped (ErrUnmapped). Both APIs answer by it, so that they can't read one refusal
// as two (docs/writes.md#writes).
type Refusals struct {
	NotAllowed func() error // write.ErrNotAllowed: a rule says no
	Exists     func() error // write.ErrExists: the name or thing is taken
	Invalid    func() error // write.ErrInvalid: a value the check refuses
	Reference  func() error // write.ErrReference: something named isn't there
	// Blocked is ErrBlocked, a refusal because of a block (card 078); nil leaves it to
	// Invalid, which it is wrapped beside.
	Blocked func() error
	// Flagged is ErrFlagged, a refusal because the account is flagged; nil leaves it to
	// NotAllowed, which it is wrapped beside.
	Flagged func() error
	// Cases are answers to particular refusals, ahead of the kinds above: the first whose
	// error the refusal wraps answers it (card 107: a ref's "Update is not a fast forward" and
	// "Object is not a commit" are both a domain's ErrInvalid or ErrNotAllowed).
	Cases []RefusalCase
}

// RefusalCase answers a refusal that wraps Err: by Answer, or by Detail where the domain's reason
// is needed to say it.
type RefusalCase struct {
	Err    error
	Answer func() error
	Detail func(error) error
}

// Of is what the operation of that name answers to err, its check's refusal.
func (r Refusals) Of(operation string, err error) error {
	for _, c := range r.Cases {
		if errors.Is(err, c.Err) {
			if c.Detail != nil {
				return c.Detail(err)
			}
			return c.Answer()
		}
	}
	if answer := r.kind(err); answer != nil {
		return answer()
	}
	return fmt.Errorf("%w: %s: %w", ErrUnmapped, operation, err)
}

func (r Refusals) kind(err error) func() error {
	switch {
	case r.Blocked != nil && errors.Is(err, ErrBlocked):
		return r.Blocked
	case r.Flagged != nil && errors.Is(err, ErrFlagged):
		return r.Flagged
	case errors.Is(err, write.ErrNotAllowed):
		return r.NotAllowed
	case errors.Is(err, write.ErrExists):
		return r.Exists
	case errors.Is(err, write.ErrInvalid):
		return r.Invalid
	case errors.Is(err, write.ErrReference):
		return r.Reference
	}
	return nil
}

// Refused says that err is a check's refusal, and not a fault of the twin's.
func Refused(err error) bool {
	return errors.Is(err, write.ErrNotAllowed) || errors.Is(err, write.ErrExists) || errors.Is(err, write.ErrInvalid) || errors.Is(err, write.ErrReference)
}
