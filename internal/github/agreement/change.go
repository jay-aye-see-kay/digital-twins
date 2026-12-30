package agreement

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// with returns the env reporting to t, for a subtest that appends events or
// moves the clock.
func (e *env) with(t *testing.T) *env {
	t.Helper()
	c := *e
	c.t = t
	return &c
}

// seen says whether each API shows a repository to a viewer.
func seen(cl *client, v world.Viewer, repo string) (restSees, gqlSees bool) {
	restSees = cl.get(v, "/repos/"+repo).status == http.StatusOK
	r := cl.graphql(v, fmt.Sprintf(`{ %s { id } }`, gqlRepoRoot(repo)))
	return restSees, obj(r.data["repository"]) != nil
}

// wantSeen asserts both APIs show (or hide) a repository from a viewer, so a
// change that neither API shows can't pass as agreement.
func wantSeen(t *testing.T, en *env, login, repo string, want bool) {
	t.Helper()
	v := viewerNamed(login)
	if login == "" {
		// Anonymous GraphQL is refused: ask as the non-member that stands in.
		rest := en.client(t, "", 100).get(v, "/repos/"+repo).status == http.StatusOK
		if rest != want {
			t.Errorf("anonymous REST sees %s: %v, want %v", repo, rest, want)
		}
		return
	}
	rest, gql := seen(en.client(t, "", 100), v, repo)
	if rest != want || gql != want {
		t.Errorf("%s sees %s: REST %v, GraphQL %v, want both %v", login, repo, rest, gql, want)
	}
}

// wantForkPull is the pull request opened from alice/api: found by REST's
// head=owner:branch, and cross-repository on GraphQL.
func wantForkPull(en *env) {
	c, alice := en.client(en.t, "", 100), viewerNamed("alice")
	r := c.get(alice, "/repos/acme/api/pulls?head=alice:from-fork")
	list, _ := r.body.([]any)
	if len(list) != 1 || obj(obj(obj(list[0])["head"])["repo"])["full_name"] != "alice/api" {
		en.t.Errorf("REST head=alice:from-fork: %s", r.raw)
	}
	g := c.graphql(alice, `{ repository(owner: "acme", name: "api") { pullRequests(headRefName: "from-fork", first: 5) { nodes { isCrossRepository maintainerCanModify headRepositoryOwner { login } headRepository { nameWithOwner } } } } }`)
	if !strings.Contains(g.raw, `{"isCrossRepository":true,"maintainerCanModify":true,"headRepositoryOwner":{"login":"alice"},"headRepository":{"nameWithOwner":"alice/api"}}`) {
		en.t.Errorf("GraphQL from-fork: %s", g.raw)
	}
}

// underChangeSteps are TestAgreementUnderChange's steps.
func underChangeSteps() []step {
	changes := []struct {
		name   string
		events []eventlog.Draft
		then   func(en *env)
	}{
		{"a repository is created", []eventlog.Draft{eventlog.By("owen", orgdomain.RepoCreated{Owner: "acme", Name: "web", Visibility: orgdomain.Public, AutoInit: true, Description: "The website"})},
			func(en *env) {
				wantSeen(en.t, en, "erin", "acme/web", true)
				wantSeen(en.t, en, "", "acme/web", true)
			}},
		// Its protection rule needs a paid plan to come along.
		{"a public repository becomes private", []eventlog.Draft{
			eventlog.By("twin", orgdomain.OrgPlanSet{Org: "acme", Name: "team", Space: 976562499, PrivateRepos: 10000, Seats: 10}),
			eventlog.By("owen", orgdomain.RepoVisibilityChanged{Repo: "acme/api", Visibility: orgdomain.Private}),
		},
			func(en *env) {
				wantSeen(en.t, en, "erin", "acme/api", false)
				wantSeen(en.t, en, "", "acme/api", false)
				wantSeen(en.t, en, "dana", "acme/api", true)
			}},
		{"a non-member is granted access", []eventlog.Draft{eventlog.By("owen", orgdomain.CollaboratorAdded{Repo: "acme/ops", User: "frank", Permission: orgdomain.Write})},
			func(en *env) {
				wantSeen(en.t, en, "frank", "acme/ops", true)
				wantSeen(en.t, en, "erin", "acme/ops", false)
			}},
		{"a member leaves a repository's collaborators", []eventlog.Draft{eventlog.By("owen", orgdomain.CollaboratorRemoved{Repo: "acme/ops", User: "bob"})}, nil},
		{"the base permission drops to none", []eventlog.Draft{eventlog.By("owen", orgdomain.OrgSettingChanged{Org: "acme", DefaultRepositoryPermission: new(orgdomain.None)})},
			func(en *env) {
				wantSeen(en.t, en, "dana", "acme/ops", false) // dana had only base read
				wantSeen(en.t, en, "alice", "acme/ops", true) // alice has a direct grant
			}},
		{"someone joins", []eventlog.Draft{
			eventlog.By("zed", orgdomain.UserCreated{Login: "zed", Name: "Zed"}),
			eventlog.By("owen", orgdomain.MemberInvited{Org: "acme", Invitee: "zed", Role: orgdomain.RoleAdmin}),
			eventlog.By("zed", orgdomain.InvitationAccepted{Org: "acme", Invitee: "zed"}),
			eventlog.By("zed", orgdomain.MembershipPublicised{Org: "acme", Member: "zed"}),
		}, nil},
		{"the organisation's profile changes", []eventlog.Draft{eventlog.By("owen", orgdomain.OrgProfileChanged{Org: "acme", Name: new("Acme Inc"), Description: new("Renamed"), Location: new("Hobart")})}, nil},
		{"a repository is forked", []eventlog.Draft{eventlog.By("alice", orgdomain.RepoForked{Source: "acme/api", Owner: "alice", Name: "api"})},
			func(en *env) {
				wantSeen(en.t, en, "alice", "alice/api", true)
				wantSeen(en.t, en, "erin", "alice/api", false)
			}},
		{"a pull request is opened from the fork", []eventlog.Draft{
			eventlog.By("alice", prdomain.CommitsPushed{Repo: "alice/api", Branch: "from-fork", From: "main", Commits: []prdomain.PushedCommit{{Message: "From the fork", Files: []prdomain.File{{Path: "fork.txt", Content: "fork\n"}}}}}),
			eventlog.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "From the fork", Base: "main", Head: "from-fork", HeadRepo: "alice/api", MaintainerCanModify: true}),
		},
			wantForkPull},
		{"a repository is archived", []eventlog.Draft{eventlog.By("owen", orgdomain.RepoArchived{Repo: "acme/billing"})}, nil},
		{"follows, keys and social accounts change", []eventlog.Draft{
			eventlog.By("erin", orgdomain.UserUnfollowed{Login: "erin", Target: "alice"}),
			eventlog.By("zed", orgdomain.UserFollowed{Login: "zed", Target: "alice"}),
			eventlog.By("alice", orgdomain.UserFollowed{Login: "alice", Target: "zed"}),
			eventlog.By("zed", orgdomain.SSHKeyAdded{Login: "zed", Use: orgdomain.SSHAuthentication, Title: "Zed's", Key: zedKey}),
			eventlog.By("frank", orgdomain.SocialAccountRemoved{Login: "frank", URLs: []string{"https://bsky.app/profile/frank.bsky.social"}}),
			eventlog.By("zed", orgdomain.SocialAccountAdded{Login: "zed", URLs: []string{"https://www.youtube.com/@zed"}}),
		}, nil},
	}
	steps := make([]step, 0, len(changes)+1)
	for _, c := range changes {
		// Each change lands on its own second, so updated_at moves.
		steps = append(steps, step{name: c.name, events: c.events, advance: time.Hour, then: c.then})
	}
	return append(steps, commitCommentStep())
}

// commitCommentStep (card 354) has people comment on the commits that the base world's
// acme/api and acme/ops begin with, by then both private.
func commitCommentStep() step {
	return step{
		name: "commits are commented on", advance: time.Hour,
		events: []eventlog.Draft{
			eventlog.By("owen", prdomain.CommitCommentPosted{Repo: "acme/api", SHA: apiMainSHA, Body: "Does this change the default timeout?"}),
			eventlog.By("alice", prdomain.CommitCommentPosted{Repo: "acme/api", SHA: apiMainSHA, Body: "It doesn't."}),
			eventlog.By("alice", prdomain.CommitCommentPosted{Repo: "acme/ops", SHA: opsMainSHA, Body: "Rolled out on Tuesday."}),
		},
		// Card 355: and reacted to. The comments' IDs are their events' sequences, which a
		// step's text can't know, so these events are made once those are read.
		late: func(en *env) string {
			var out []string
			for i, c := range list(en.client(en.t, "", 100).get(viewerNamed("alice"), "/repos/acme/api/comments").body) {
				id := num(obj(c)["id"])
				out = append(out, eventlog.By("alice", prdomain.CommitCommentReactionAdded{Repo: "acme/api", Comment: int64(id), Content: prdomain.Eyes}))
				if i == 0 {
					out = append(out, eventlog.By("owen", prdomain.CommitCommentReactionAdded{Repo: "acme/api", Comment: int64(id), Content: prdomain.ThumbsUp}),
						eventlog.By("owen", prdomain.CommitCommentReactionAdded{Repo: "acme/api", Comment: int64(id), Content: prdomain.Eyes}))
				}
			}
			return strings.Join(out, "\n")
		},
		then: func(en *env) {
			for repo, want := range map[string]int{"acme/api": 2, "acme/ops": 1} {
				if got := len(list(en.client(en.t, "", 100).get(viewerNamed("alice"), "/repos/"+repo+"/comments").body)); got != want {
					en.t.Errorf("%s has %d commit comments, want %d", repo, got, want)
				}
			}
		},
	}
}

// The tips of main in the base world's acme/api and acme/ops, which are the same in every
// run: a step's events are text, and can't read them.
const (
	apiMainSHA = "712d8d3f13faa4dc7587b77d59cc8f58e501e5ae"
	opsMainSHA = "87bb88ad659d5eba6a9e2134eb96a89e51ea517f"
)
