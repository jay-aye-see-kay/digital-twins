package prdomain_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// statusWorld is a repository with two Apps: ci, which may write statuses,
// and builder, whose contents write makes its role write but which has no
// statuses permission. carol is a member with only read.
func statusWorld() (*story.World, string) {
	w := story.New(t0())
	for _, u := range []string{"alice", "bob", "carol"} {
		w.User(u)
	}
	acme := w.Org("acme", "alice")
	acme.Member("bob")
	acme.Member("carol")
	acme.App("ci", "CI").Install(map[string]string{"statuses": "write", "metadata": "read"})
	acme.App("builder", "Builder").Install(map[string]string{"contents": "write", "metadata": "read"})
	acme.Repo("api").AutoInit().Collaborator("bob", orgdomain.Write)
	return w, w.Repo("acme/api").RefSHA("main")
}

// Who may post a commit status, on what, with what (card 139).
func TestStatusPosted(t *testing.T) {
	t.Parallel()

	post := func(sha string) prdomain.StatusPosted {
		return prdomain.StatusPosted{Repo: "acme/api", SHA: sha, State: prdomain.StatusSuccess, Context: "ci/build"}
	}
	cases := []struct {
		name  string
		actor string
		edit  func(*prdomain.StatusPosted)
		err   error
	}{
		{"a writer", "bob", nil, nil},
		{"an App with statuses write", "ci[bot]", nil, nil},
		{"an App with contents write and no statuses", "builder[bot]", nil, eventlog.ErrNotAllowed},
		{"a reader", "carol", nil, eventlog.ErrNotAllowed},
		{"an unknown commit", "bob", func(p *prdomain.StatusPosted) { p.SHA = "0123456789012345678901234567890123456789" }, eventlog.ErrReference},
		{"a branch name in place of a SHA", "bob", func(p *prdomain.StatusPosted) { p.SHA = "main" }, eventlog.ErrReference},
		{"an unknown state", "bob", func(p *prdomain.StatusPosted) { p.State = "passed" }, eventlog.ErrInvalid},
		{"no context", "bob", func(p *prdomain.StatusPosted) { p.Context = "" }, eventlog.ErrInvalid},
	}
	for _, c := range cases {
		w, sha := statusWorld()
		p := post(sha)
		if c.edit != nil {
			c.edit(&p)
		}
		w.Do(c.actor, p)
		if err := w.Err(); !errors.Is(err, c.err) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
	}
}

// A commit has at most 1000 statuses per context, the context matched
// case-insensitively; another context still takes more.
func TestStatusLimitPerContext(t *testing.T) {
	t.Parallel()

	w, sha := statusWorld()
	api := w.Repo("acme/api").By("bob")
	for i := range prdomain.MaxStatusesPerContext {
		ctx := "ci/build"
		if i%2 == 1 {
			ctx = "CI/Build"
		}
		api.Status(sha, ctx).Pending()
	}
	api.Status(sha, "ci/lint").Success()
	if err := w.Err(); err != nil {
		t.Fatal(err)
	}
	api.Status(sha, "Ci/build").Success()
	if err := w.Err(); !errors.Is(err, prdomain.ErrStatusLimit) || !errors.Is(err, eventlog.ErrInvalid) {
		t.Errorf("the 1001st status: %v, want the limit", err)
	}
}
