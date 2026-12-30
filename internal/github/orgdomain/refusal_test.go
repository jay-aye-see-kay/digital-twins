package orgdomain_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

var errOther = errors.New("the projection failed")

// TestRefusalOf: each sentinel a check wraps is its kind, a block before
// the ErrInvalid it is wrapped beside, and anything else is no refusal.
func TestRefusalOf(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		err  error
		want orgdomain.Refusal
	}{
		{nil, orgdomain.NotRefused},
		{errOther, orgdomain.NotRefused},
		{fmt.Errorf("x: %w", write.ErrNotAllowed), orgdomain.RefusedNotAllowed},
		{fmt.Errorf("x: %w", write.ErrExists), orgdomain.RefusedExists},
		{fmt.Errorf("x: %w", write.ErrInvalid), orgdomain.RefusedInvalid},
		{fmt.Errorf("x: %w", write.ErrReference), orgdomain.RefusedReference},
		{fmt.Errorf("%w: %w", write.ErrInvalid, orgdomain.ErrBlocked), orgdomain.RefusedBlocked},
		{fmt.Errorf("%w: %w", write.ErrNotAllowed, orgdomain.ErrFlagged), orgdomain.RefusedFlagged},
	} {
		if got := orgdomain.RefusalOf(c.err); got != c.want {
			t.Errorf("RefusalOf(%v) = %d, want %d", c.err, got, c.want)
		}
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
