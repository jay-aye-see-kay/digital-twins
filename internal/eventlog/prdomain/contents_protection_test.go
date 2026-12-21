package prdomain_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// A review rule or a checks-only rule protects the branch for all three
// contents commands. The twin models the admin bypass, not the refusal body.
func TestProtectedContentsWrites(t *testing.T) {
	t.Parallel()
	const repo, branch = "acme/api", "feature"
	for _, rule := range []eventlog.Payload{
		prdomain.ReviewRuleSet{Repo: repo, Branch: branch, RequiredApprovals: 1},
		prdomain.BranchChecksRuleSet{Repo: repo, Branch: branch, Checks: []prdomain.RequiredCheck{{Context: "build"}}},
	} {
		t.Run(string(rule.EventType()), func(t *testing.T) {
			t.Parallel()
			w := base()
			w.Do("alice", orgdomain.CollaboratorAdded{Repo: repo, User: "carol", Permission: orgdomain.Maintain})
			w.Do("alice", rule)
			l, err := w.Log()
			if err != nil {
				t.Fatal(err)
			}
			api := w.Repo(repo)
			for _, command := range []func(string) eventlog.Payload{
				func(string) eventlog.Payload {
					return prdomain.FileCommitted{Repo: repo, Branch: branch, Path: "notes.md", ContentBase64: "aGkK", Message: "Add notes"}
				},
				func(string) eventlog.Payload {
					return prdomain.FileDeleted{Repo: repo, Branch: branch, Path: "a.txt", SHA: gitmodel.BlobSHA("one\ntwo\nthree\n"), Message: "Drop a.txt"}
				},
				func(tip string) eventlog.Payload {
					return prdomain.BranchCommitted{Repo: repo, Branch: branch, ExpectedHeadID: tip, Headline: "Add another file",
						Additions: []prdomain.File{{Path: "other.md", ContentBase64: "aGkK"}}}
				},
			} {
				tip := api.RefSHA(branch)
				payload := command(tip)
				for _, actor := range []string{"bob", "carol"} { // write, maintain
					_, err := l.Append(eventlog.Draft{Actor: actor, At: w.Now(), Payload: payload})
					if !errors.Is(err, prdomain.ErrContentsUnmodelled) {
						t.Fatalf("%s by %s: got %v, want %v", payload.EventType(), actor, err, prdomain.ErrContentsUnmodelled)
					}
					if got := api.RefSHA(branch); got != tip {
						t.Fatalf("ref moved after refusing %s by %s: %s -> %s", payload.EventType(), actor, tip, got)
					}
				}
				w.Do("alice", payload)
				w.Check(t)
				if got := api.RefSHA(branch); got == "" || got == tip {
					t.Fatalf("admin's %s did not move %s off %s: got %q", payload.EventType(), branch, tip, got)
				}
			}
		})
	}
}
