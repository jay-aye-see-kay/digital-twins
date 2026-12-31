package graphql

import (
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/budget"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// TestMergePullRequestKindsRefused: a merge the check refuses without one
// of a merge's own reasons, which no world the APIs can make has it do
// (what they read first refuses it), is NOT_IMPLEMENTED, naming the kind.
func TestMergePullRequestKindsRefused(t *testing.T) {
	t.Parallel()
	f := mergeWorld(t)
	id := mergeNodeID(f, 1)
	limits := ratelimit.New(ratelimit.Raised(1<<30)...).On(f.tw, f.tw.Clock())
	for _, c := range []struct {
		kind error
		want string
	}{
		{write.ErrNotAllowed, "a merge the domain refuses (without write, closed, a draft)"},
		{write.ErrInvalid, "an input the domain refuses (a title, branch or state it refuses)"},
		{write.ErrReference, "merging a pull request whose head branch is gone"},
	} {
		h, err := New(auth.New(f.tw.Reader(), f.tw.Clock()), budget.New(f.tw.Reader(), limits, f.tw.Clock()), f.tw.Reader(), f.tw.Pulls(),
			refusingWriter{Writer: f.tw.Writer(), refusal: c.kind})
		if err != nil {
			t.Fatal(err)
		}
		f.h = h
		f.ask(bobTok, fmt.Sprintf(mergeMut, id, "")).wantError(t, typeNotImplemented, `["mergePullRequest"]`,
			"not implemented: Mutation.mergePullRequest: GitHub's answer to "+c.want)
	}
}

// refusingWriter refuses every write as the domain would.
type refusingWriter struct {
	Writer
	refusal error
}

func (w refusingWriter) WriteAll(auth.Credential, ...write.Payload) ([]write.Write, int, error) {
	return nil, 0, w.refusal
}
