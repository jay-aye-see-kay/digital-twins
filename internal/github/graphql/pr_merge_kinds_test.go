package graphql

import (
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/budget"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
)

// TestMergePullRequestKindsRefused: a merge the domain refuses without one
// of a merge's own reasons, which no world the APIs can make has it do
// (what they read first refuses it), is NOT_IMPLEMENTED, naming the kind.
func TestMergePullRequestKindsRefused(t *testing.T) {
	t.Parallel()
	f := mergeWorld(t, false)
	id := mergeNodeID(f, 1)
	limits := ratelimit.New(ratelimit.Raised(1 << 30)...).On(f.tw.Clock())
	for _, c := range []struct {
		kind error
		want string
	}{
		{eventlog.ErrNotAllowed, "a merge the domain refuses (without write, closed, a draft)"},
		{eventlog.ErrInvalid, "an input the domain refuses (a title, branch or state it refuses)"},
		{eventlog.ErrReference, "merging a pull request whose head branch is gone"},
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

// refusingWriter refuses every append as the domain would.
type refusingWriter struct {
	Writer
	refusal error
}

func (w refusingWriter) AppendAll(auth.Credential, ...eventlog.Payload) ([]eventlog.Event, int, error) {
	return nil, 0, w.refusal
}
