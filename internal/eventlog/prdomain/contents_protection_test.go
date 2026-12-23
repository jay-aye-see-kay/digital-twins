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
// contents commands, and an admin gets past it.
func TestProtectedContentsWrites(t *testing.T) {
	t.Parallel()
	const repo, branch = "acme/api", "feature"
	for name, words := range map[string]string{"reviews": "Changes must be made through a pull request.", "checks": `Required status check "build" is expected.`} {
		rule := map[string]prdomain.ProtectionRule{"reviews": reviewing(1), "checks": checking("build")}[name]
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := base()
			w.Do("alice", orgdomain.CollaboratorAdded{Repo: repo, User: "carol", Permission: orgdomain.Maintain})
			w.Do("alice", protect(repo, branch, rule))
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
					if !errors.Is(err, prdomain.ErrBranchProtected) || prdomain.ProtectionWords(err) != words {
						t.Fatalf("%s by %s: got %v, want %q", payload.EventType(), actor, err, words)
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
