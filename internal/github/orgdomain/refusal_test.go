package orgdomain_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

var errOther = errors.New("the state failed")

// TestRefusalsAnswerByTheKind: a particular refusal comes before its kind, a block and a flag before
// what they are wrapped beside unless nothing is said of them, and what isn't mapped is a fault that
// names the operation.
func TestRefusalsAnswerByTheKind(t *testing.T) {
	t.Parallel()
	says := func(what string) func() error { return func() error { return fmt.Errorf("%w: %s", errOther, what) } }
	some := orgdomain.Refusals{NotAllowed: says("not allowed"), Exists: says("exists"), Invalid: says("invalid"), Reference: says("reference")}
	all := some
	all.Blocked, all.Flagged = says("blocked"), says("flagged")
	all.Cases = []orgdomain.RefusalCase{
		{Err: orgdomain.ErrBuiltinApp, Answer: func() error { return nil }},
		{Err: orgdomain.ErrAppPermission, Detail: func(err error) error { return fmt.Errorf("the case: %w", err) }},
	}
	blocked, flagged := fmt.Errorf("%w: %w", write.ErrInvalid, orgdomain.ErrBlocked), fmt.Errorf("%w: %w", write.ErrNotAllowed, orgdomain.ErrFlagged)
	for _, c := range []struct {
		by   orgdomain.Refusals
		err  error
		want string
	}{
		{some, write.ErrNotAllowed, "the state failed: not allowed"},
		{some, fmt.Errorf("x: %w", write.ErrExists), "the state failed: exists"},
		{some, write.ErrInvalid, "the state failed: invalid"},
		{some, write.ErrReference, "the state failed: reference"},
		{some, blocked, "the state failed: invalid"},
		{some, flagged, "the state failed: not allowed"},
		{all, blocked, "the state failed: blocked"},
		{all, flagged, "the state failed: flagged"},
		{all, orgdomain.ErrAppPermission, "the case: " + orgdomain.ErrAppPermission.Error()},
		{orgdomain.Refusals{}, write.ErrExists, orgdomain.ErrUnmapped.Error() + ": op: " + write.ErrExists.Error()},
	} {
		if got := c.by.Of("op", c.err); got == nil || got.Error() != c.want {
			t.Errorf("%v: %v, want %s", c.err, got, c.want)
		}
		if !orgdomain.Refused(c.err) {
			t.Errorf("%v is a refusal", c.err)
		}
	}
	if err := all.Of("op", orgdomain.ErrBuiltinApp); err != nil {
		t.Errorf("answered as a success: %v", err)
	}
	if orgdomain.Refused(errOther) || orgdomain.Refused(nil) {
		t.Error("a fault is no refusal")
	}
}

// TestNewRepoVisibility: both APIs' spellings of public and private, and
// internal or anything else not modelled.
func TestNewRepoVisibility(t *testing.T) {
	t.Parallel()
	for asked, want := range map[string]orgdomain.Visibility{
		"public": orgdomain.Public, "PUBLIC": orgdomain.Public, "private": orgdomain.Private, "PRIVATE": orgdomain.Private,
	} {
		if got, err := orgdomain.NewRepoVisibility(asked); got != want || err != nil {
			t.Errorf("NewRepoVisibility(%q) = %q, %v", asked, got, err)
		}
	}
	for _, asked := range []string{"internal", "INTERNAL", "", "secret"} {
		if _, err := orgdomain.NewRepoVisibility(asked); !errors.Is(err, orgdomain.ErrVisibilityNotModelled) {
			t.Errorf("NewRepoVisibility(%q): %v, want ErrVisibilityNotModelled", asked, err)
		}
	}
}
