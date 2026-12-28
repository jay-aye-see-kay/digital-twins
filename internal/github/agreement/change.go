package agreement

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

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
		events string
		then   func(en *env)
	}{
		{"a repository is created", `{"actor":"owen","type":"repo_created","payload":{"owner":"acme","name":"web","visibility":"public","auto_init":true,"description":"The website"}}`,
			func(en *env) {
				wantSeen(en.t, en, "erin", "acme/web", true)
				wantSeen(en.t, en, "", "acme/web", true)
			}},
		// Its protection rule needs a paid plan to come along.
		{"a public repository becomes private", `{"actor":"twin","type":"org_plan_set","payload":{"org":"acme","name":"team","space":976562499,"private_repos":10000,"seats":10}}
{"actor":"owen","type":"repo_visibility_changed","payload":{"repo":"acme/api","visibility":"private"}}`,
			func(en *env) {
				wantSeen(en.t, en, "erin", "acme/api", false)
				wantSeen(en.t, en, "", "acme/api", false)
				wantSeen(en.t, en, "dana", "acme/api", true)
			}},
		{"a non-member is granted access", `{"actor":"owen","type":"collaborator_added","payload":{"repo":"acme/ops","user":"frank","permission":"write"}}`,
			func(en *env) {
				wantSeen(en.t, en, "frank", "acme/ops", true)
				wantSeen(en.t, en, "erin", "acme/ops", false)
			}},
		{"a member leaves a repository's collaborators", `{"actor":"owen","type":"collaborator_removed","payload":{"repo":"acme/ops","user":"bob"}}`, nil},
		{"the base permission drops to none", `{"actor":"owen","type":"org_setting_changed","payload":{"org":"acme","default_repository_permission":"none"}}`,
			func(en *env) {
				wantSeen(en.t, en, "dana", "acme/ops", false) // dana had only base read
				wantSeen(en.t, en, "alice", "acme/ops", true) // alice has a direct grant
			}},
		{"someone joins", `{"actor":"zed","type":"user_created","payload":{"login":"zed","name":"Zed"}}
{"actor":"owen","type":"member_invited","payload":{"org":"acme","invitee":"zed","role":"admin"}}
{"actor":"zed","type":"invitation_accepted","payload":{"org":"acme","invitee":"zed"}}
{"actor":"zed","type":"membership_publicised","payload":{"org":"acme","member":"zed"}}`, nil},
		{"the organisation's profile changes", `{"actor":"owen","type":"org_profile_changed","payload":{"org":"acme","name":"Acme Inc","description":"Renamed","location":"Hobart"}}`, nil},
		{"a repository is forked", `{"actor":"alice","type":"repo_forked","payload":{"source":"acme/api","owner":"alice","name":"api"}}`,
			func(en *env) {
				wantSeen(en.t, en, "alice", "alice/api", true)
				wantSeen(en.t, en, "erin", "alice/api", false)
			}},
		{"a pull request is opened from the fork", `{"actor":"alice","type":"commits_pushed","payload":{"repo":"alice/api","branch":"from-fork","from":"main","commits":[{"message":"From the fork","files":[{"path":"fork.txt","content":"fork\n"}]}]}}
{"actor":"alice","type":"pr_opened","payload":{"repo":"acme/api","title":"From the fork","base":"main","head":"from-fork","head_repo":"alice/api","maintainer_can_modify":true}}`,
			wantForkPull},
		{"a repository is archived", `{"actor":"owen","type":"repo_archived","payload":{"repo":"acme/billing"}}`, nil},
		{"follows, keys and social accounts change", `{"actor":"erin","type":"user_unfollowed","payload":{"login":"erin","target":"alice"}}
{"actor":"zed","type":"user_followed","payload":{"login":"zed","target":"alice"}}
{"actor":"alice","type":"user_followed","payload":{"login":"alice","target":"zed"}}
{"actor":"zed","type":"ssh_key_added","payload":{"login":"zed","use":"authentication","title":"Zed's","key":"` + zedKey + `"}}
{"actor":"frank","type":"social_account_removed","payload":{"login":"frank","urls":["https://bsky.app/profile/frank.bsky.social"]}}
{"actor":"zed","type":"social_account_added","payload":{"login":"zed","urls":["https://www.youtube.com/@zed"]}}`, nil},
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
		events: `{"actor":"owen","type":"commit_comment_posted","payload":{"repo":"acme/api","sha":"` + apiMainSHA + `","body":"Does this change the default timeout?"}}
{"actor":"alice","type":"commit_comment_posted","payload":{"repo":"acme/api","sha":"` + apiMainSHA + `","body":"It doesn't."}}
{"actor":"alice","type":"commit_comment_posted","payload":{"repo":"acme/ops","sha":"` + opsMainSHA + `","body":"Rolled out on Tuesday."}}`,
		// Card 355: and reacted to. The comments' IDs are their events' sequences, which a
		// step's text can't know, so these events are made once those are read.
		late: func(en *env) string {
			var out []string
			for i, c := range list(en.client(en.t, "", 100).get(viewerNamed("alice"), "/repos/acme/api/comments").body) {
				id := num(obj(c)["id"])
				out = append(out, fmt.Sprintf(`{"actor":"alice","type":"commit_comment_reaction_added","payload":{"repo":"acme/api","comment":%.0f,"content":"eyes"}}`, id))
				if i == 0 {
					out = append(out, fmt.Sprintf(`{"actor":"owen","type":"commit_comment_reaction_added","payload":{"repo":"acme/api","comment":%.0f,"content":"+1"}}`, id),
						fmt.Sprintf(`{"actor":"owen","type":"commit_comment_reaction_added","payload":{"repo":"acme/api","comment":%.0f,"content":"eyes"}}`, id))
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

// sameClockSteps are TestAgreementAtTheSameClockTime's steps. At "a second
// before" nothing becomes visible: every response is byte-identical to the
// step before's (branch inv-measure), so only its then checks run after it.
func sameClockSteps() []step {
	at := epoch().Add(10 * time.Minute)
	future := fmt.Sprintf(`{"at":%q,"actor":"owen","type":"repo_created","payload":{"owner":"acme","name":"later","visibility":"public","auto_init":true}}
{"at":%q,"actor":"owen","type":"repo_created","payload":{"owner":"acme","name":"later-private","visibility":"private","auto_init":true}}`,
		at.Format(time.RFC3339), at.Format(time.RFC3339))
	moments := []struct {
		name     string
		events   string
		advance  time.Duration
		want     bool
		thenOnly bool
	}{
		{"scheduled", future, 0, false, false},
		{"a second before", "", 9*time.Minute + 59*time.Second, false, true},
		{"at the time", "", time.Second, true, false},
	}
	steps := make([]step, 0, len(moments))
	for _, m := range moments {
		steps = append(steps, step{
			name: m.name, events: m.events, advance: m.advance, thenOnly: m.thenOnly,
			then: func(en *env) {
				for _, login := range []string{"", "erin", "dana", "owen", world.AppBot} {
					wantSeen(en.t, en, login, "acme/later", m.want)
				}
				wantSeen(en.t, en, "erin", "acme/later-private", false)
				wantSeen(en.t, en, "owen", "acme/later-private", m.want)
			},
		})
	}
	return steps
}
