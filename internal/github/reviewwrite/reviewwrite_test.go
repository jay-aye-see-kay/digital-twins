package reviewwrite_test

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/reviewwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// TestDraft: a comment joins only a pending review on the pull request's
// head now (card 122b); a submitted review is unrecorded, an earlier head
// not modelled.
func TestDraft(t *testing.T) {
	t.Parallel()

	p := prproj.Pull{HeadSHA: "abc123"}
	for _, c := range []struct {
		name       string
		r          prproj.Review
		refused    bool
		unrecorded bool
	}{
		{"pending on the head", prproj.Review{State: prproj.ReviewPending, CommitSHA: "ABC123"}, false, false},
		{"submitted", prproj.Review{State: prproj.ReviewCommented, CommitSHA: "abc123"}, true, true},
		{"pending on an earlier head", prproj.Review{State: prproj.ReviewPending, CommitSHA: "def456"}, true, false},
	} {
		u := reviewwrite.Draft(p, c.r)
		switch {
		case (u != nil) != c.refused:
			t.Errorf("%s: refused %v, want %v", c.name, u != nil, c.refused)
		case u != nil && u.Unrecorded != c.unrecorded:
			t.Errorf("%s: unrecorded %v, want %v (%s)", c.name, u.Unrecorded, c.unrecorded, u.What)
		}
	}
}
