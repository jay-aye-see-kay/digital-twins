package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/optable"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// What a block does to what was there before it, over both APIs: GitHub's two pages on
// blocking say (docs/domain.md#blocks; believed, not captured)
//
//   - of an organisation's and of a personal account's: "The user's stars and issue
//     assignments are removed from your repositories";
//   - of a personal account's alone: "You are removed as a collaborator on their
//     repositories";
//   - and that afterwards they cannot "Fork, watch, pin, or star" the blocker's.
//
// https://docs.github.com/en/communities/maintaining-your-safety-on-github/blocking-a-user-from-your-organization
// https://docs.github.com/en/communities/maintaining-your-safety-on-github/blocking-a-user-from-your-personal-account

// blockOwners are who owns a public repository, OWNER/shared, that erin has write on, and who
// administers it: an organisation, a user and another user.
var blockOwners = [][2]string{{world.Org, world.Owner}, {world.Frank, world.Frank}, {world.Dana, world.Dana}} //nolint:gochecknoglobals // a constant list

// herCollaborators have write on erin's own private repository, erin/own.
var herCollaborators = []string{world.Dana, world.Frank, world.Owner} //nolint:gochecknoglobals // a constant list

// blockScene is a twin where erin is assigned in each of the three repositories to an open
// issue (1, with bob), a closed one (2), a pull request (3) and an open issue alone (4), and
// frank and owen in hers.
// Each repository, hers too, has a webhook of what a block may change.
type blockScene struct {
	t *testing.T
	f *fixture
}

func newBlockScene(t *testing.T) blockScene {
	t.Helper()
	f := serveEventsAs(t, "", world.BaseJSONL(), time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC))
	s := blockScene{t, f}
	tell(t, f, `{"actor":"erin","type":"token_issued","payload":{"token":"erin-all","login":"erin","scopes":["repo","notifications"]}}`)
	for _, o := range blockOwners {
		owner, admin := o[0], o[1]
		repo := owner + "/shared"
		s.say(admin, "repo_created", `"owner":%q,"name":"shared","visibility":"public","auto_init":true`, owner)
		for _, login := range []string{world.Bob, world.Erin} {
			s.say(admin, "collaborator_added", `"repo":%q,"user":%q,"permission":"write"`, repo, login)
		}
		s.say(world.Erin, "commits_pushed", `"repo":%q,"branch":"one","from":"main","commits":[{"message":"m","files":[{"path":"one.txt","content":"1\n"}]}]`, repo)
		s.say(admin, "issue_opened", `"repo":%q,"title":"Open","assignees":["bob","erin"]`, repo)
		s.say(admin, "issue_opened", `"repo":%q,"title":"Closed","assignees":["erin"]`, repo)
		s.say(admin, "issue_closed", `"repo":%q,"number":2`, repo)
		s.say(world.Bob, "pr_opened", `"repo":%q,"title":"Pull","base":"main","head":"one"`, repo)
		s.say(admin, "issue_assigned", `"repo":%q,"number":3,"user":"erin"`, repo)
		s.say(admin, "issue_opened", `"repo":%q,"title":"Hers alone","assignees":["erin"]`, repo)
		s.hook(admin, repo)
	}
	s.say(world.Erin, "repo_created", `"owner":"erin","name":"own","visibility":"private","auto_init":true`)
	for _, login := range herCollaborators {
		s.say(world.Erin, "collaborator_added", `"repo":"erin/own","user":%q,"permission":"write"`, login)
	}
	s.say(world.Erin, "issue_opened", `"repo":"erin/own","title":"Hers","assignees":["frank","owen"]`)
	s.hook(world.Erin, "erin/own")
	return s
}

func (s blockScene) say(actor, typ, payload string, args ...any) {
	s.t.Helper()
	tell(s.t, s.f, fmt.Sprintf(`{"actor":%q,"type":%q,"payload":{%s}}`, actor, typ, fmt.Sprintf(payload, args...)))
}

// hook gives the repository a webhook of what a block may change there.
func (s blockScene) hook(admin, repo string) {
	s.t.Helper()
	if r := s.f.do(http.MethodPost, "/repos/"+repo+"/hooks", world.Token(admin), `{"config":{"url":"http://127.0.0.1:1/hook"},"events":["issues","pull_request","member","star"]}`); r.status != http.StatusCreated {
		s.t.Fatalf("a webhook on %s: %d %s", repo, r.status, r.body)
	}
}

func (s blockScene) saved() string {
	s.t.Helper()
	return s.f.do(http.MethodGet, "/_twin/events", "", "").body
}

// blockSeen is what the APIs show of the scene, by what it is.
type blockSeen map[string]string

// seen reads the scene over REST and GraphQL, which must agree: who each issue and pull
// request is assigned to with when it was updated, how many of its events there are, and who
// collaborates on erin's repository.
func (s blockScene) seen() blockSeen {
	s.t.Helper()
	out := blockSeen{}
	for _, o := range append([][2]string{{world.Erin, world.Erin}}, blockOwners...) {
		repo, name, numbers := o[0]+"/shared", "shared", 4
		if o[0] == world.Erin {
			repo, name, numbers = "erin/own", "own", 1
		}
		for n := 1; n <= numbers; n++ {
			at := fmt.Sprintf("%s#%d", repo, n)
			out[at] = s.assigned(o[0], name, o[1], n)
			var timeline []map[string]any
			s.rest(o[1], fmt.Sprintf("/repos/%s/issues/%d/timeline", repo, n), &timeline)
			for _, ev := range timeline {
				if ev["event"] == "unassigned" {
					s.t.Errorf("%s: its timeline has %v", at, ev)
				}
			}
			out[at] += fmt.Sprintf(" %d events", len(timeline))
		}
	}
	out["collaborators"] = s.collaborators()
	return out
}

func (s blockScene) rest(login, path string, out any) {
	s.t.Helper()
	readerDecode(s.t, s.f.do(http.MethodGet, path, world.Token(login), ""), http.StatusOK, out)
}

func (s blockScene) graph(login, query string, out any) {
	s.t.Helper()
	body, err := json.Marshal(map[string]string{"query": query})
	if err != nil {
		s.t.Fatal(err)
	}
	answer := struct {
		Data   any               `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}{Data: out}
	readerDecode(s.t, s.f.do(http.MethodPost, "/graphql", world.Token(login), string(body)), http.StatusOK, &answer)
	if len(answer.Errors) > 0 {
		s.t.Fatalf("%s: %s", query, answer.Errors)
	}
}

type blockLogins []struct{ Login string }

func (l blockLogins) String() string {
	out := make([]string, 0, len(l))
	for _, a := range l {
		out = append(out, a.Login)
	}
	slices.Sort(out)
	return strings.Join(out, ",")
}

// assigned is who the issue or pull request is assigned to and when it was updated.
func (s blockScene) assigned(owner, name, viewer string, number int) string {
	s.t.Helper()
	var rest struct {
		Assignees blockLogins
		UpdatedAt string `json:"updated_at"`
	}
	s.rest(viewer, fmt.Sprintf("/repos/%s/%s/issues/%d", owner, name, number), &rest)
	var graph struct {
		Repository struct {
			Item struct {
				Assignees struct{ Nodes blockLogins }
				UpdatedAt string
			}
		}
	}
	const fields = `assignees(first: 10) { nodes { login } } updatedAt`
	s.graph(viewer, fmt.Sprintf(`{ repository(owner: %q, name: %q) { item: issueOrPullRequest(number: %d) { ... on Issue { %s } ... on PullRequest { %s } } } }`, owner, name, number, fields, fields), &graph)
	is, was := rest.Assignees.String()+" "+rest.UpdatedAt, graph.Repository.Item.Assignees.Nodes.String()+" "+graph.Repository.Item.UpdatedAt
	if is != was {
		s.t.Errorf("%s/%s#%d is %q over REST and %q over GraphQL", owner, name, number, is, was)
	}
	return is
}

// collaborators are who has write on erin's private repository, and nobody else reads it.
func (s blockScene) collaborators() string {
	s.t.Helper()
	var rest blockLogins
	s.rest(world.Erin, "/repos/erin/own/collaborators", &rest)
	var graph struct {
		Repository struct {
			Collaborators struct{ Nodes blockLogins }
		}
	}
	s.graph(world.Erin, `{ repository(owner: "erin", name: "own") { collaborators(first: 10) { nodes { login } } } }`, &graph)
	if got := graph.Repository.Collaborators.Nodes.String(); got != rest.String() {
		s.t.Errorf("erin/own's collaborators are %s over REST and %s over GraphQL", rest, got)
	}
	for _, login := range herCollaborators {
		status := http.StatusNotFound
		if strings.Contains(rest.String(), login) {
			status = http.StatusOK
		}
		if r := s.f.do(http.MethodGet, "/repos/erin/own", world.Token(login), ""); r.status != status {
			s.t.Errorf("%s reads erin/own: %d, want %d", login, r.status, status)
		}
	}
	return rest.String()
}

// TestBlockEffects blocks erin as an organisation, as a user who owns a repository, as an owner
// of the organisation for himself and as another user, and checks what it takes: her
// assignments in the blocker's own repositories, the blocker's access to hers if it is a
// user's block, and nothing of anybody else's.
func TestBlockEffects(t *testing.T) {
	t.Parallel()
	for _, k := range []struct {
		name, actor, path, blocker string
		takes                      string   // whose repositories erin is no longer assigned in
		left                       string   // erin/own's collaborators afterwards
		told                       []string // the deliveries that change with it
	}{
		{"an organisation's", world.Owner, "/orgs/acme/blocks/erin", world.Org, world.Org, "dana,erin,frank,owen", []string{
			"pull_request unassigned W205", "issues unassigned W205", "issues unassigned W205", "issues unassigned W205", "issues status_changed W84", "member removed W142",
		}},
		{"a user's", world.Frank, "/user/blocks/erin", world.Frank, world.Frank, "dana,erin,owen", []string{
			"pull_request unassigned W205", "issues unassigned W205", "issues unassigned W205", "issues unassigned W205", "issues status_changed W84", "member removed W142", "member removed W142",
		}},
		{"an owner of the organisation's own", world.Owner, "/user/blocks/erin", world.Owner, "", "dana,erin,frank", []string{"member removed W142"}},
		{"another user's", world.Dana, "/user/blocks/erin", world.Dana, world.Dana, "erin,frank,owen", []string{
			"pull_request unassigned W205", "issues unassigned W205", "issues unassigned W205", "issues unassigned W205", "issues status_changed W84", "member removed W142", "member removed W142",
		}},
	} {
		t.Run(k.name, func(t *testing.T) {
			t.Parallel()
			s := newBlockScene(t)
			want := s.seen()
			seq := s.f.twin.Status().Seq
			if r := s.f.do(http.MethodPut, k.path, world.Token(k.actor), ""); r.status != http.StatusNoContent {
				t.Fatalf("block: %d %s", r.status, r.body)
			}
			if got := s.f.twin.Status().Seq; got != seq+1 {
				t.Errorf("the block appended %d events, want its own", got-seq)
			}
			for at, was := range want {
				if k.takes != "" && strings.HasPrefix(at, k.takes+"/shared#") {
					want[at] = strings.Replace(strings.Replace(was, "bob,erin ", "bob ", 1), "erin ", " ", 1)
				}
			}
			want["collaborators"] = k.left
			s.wantSeen("blocked", want)
			if told := withheldFor(owedAfter(t, s.f, seq)); !slices.Equal(told, k.told) {
				t.Errorf("told %q, want %q", told, k.told)
			}
			s.sameHoweverTold(k.actor, k.blocker, want)
			if k.takes != "" { // the domain has unassigned her too
				line := fmt.Sprintf(`{"actor":%q,"type":"issue_unassigned","payload":{"repo":"%s/shared","number":1,"user":"erin"}}`, k.actor, k.takes)
				if r := s.f.do(http.MethodPost, "/_twin/events", "", line); r.status != http.StatusUnprocessableEntity {
					t.Errorf("unassigned again: %d %s", r.status, r.body)
				}
			}
			s.forks(k.takes)

			// Unblocking gives nothing back (believed: neither page says).
			if r := s.f.do(http.MethodDelete, k.path, world.Token(k.actor), ""); r.status != http.StatusNoContent {
				t.Fatalf("unblock: %d %s", r.status, r.body)
			}
			s.wantSeen("unblocked", want)
		})
	}
}

func (s blockScene) wantSeen(when string, want blockSeen) {
	s.t.Helper()
	got := s.seen()
	for at, w := range want {
		if got[at] != w {
			s.t.Errorf("%s: %s is %q, want %q", when, at, got[at], w)
		}
	}
}

// sameHoweverTold checks that the scene just blocked over REST is what a harness's event makes
// it, and a seed that ends with the block, to the byte of the log each saves.
func (s blockScene) sameHoweverTold(actor, blocker string, want blockSeen) {
	s.t.Helper()
	saved := s.saved()
	harness := newBlockScene(s.t)
	harness.say(actor, "user_blocked", `"blocker":%q,"user":"erin"`, blocker)
	seed := blockScene{s.t, serveEventsAs(s.t, s.f.srv.URL, []byte(saved), s.f.twin.ReadClock().Now)}
	for how, other := range map[string]blockScene{"a harness's event": harness, "a seed": seed} {
		if got := other.saved(); got != saved {
			s.t.Errorf("%s saves another log", how)
		}
		other.wantSeen(how, want)
	}
	checkWebhookReplay(s.t, s.f)
}

// forks checks that erin can fork each of the repositories but the blocker's, whatever she
// asks of the fork, and that a harness can't tell of one either.
func (s blockScene) forks(refused string) {
	s.t.Helper()
	for _, o := range blockOwners {
		repo := o[0] + "/shared"
		fork := func(body string) string {
			seq := s.f.twin.Status().Seq
			r := s.f.do(http.MethodPost, "/repos/"+repo+"/forks", "erin-all", body)
			if appended := s.f.twin.Status().Seq - seq; (r.status == http.StatusAccepted) != (appended == 1) || appended > 1 {
				s.t.Errorf("fork %s: %d, with %d events", repo, r.status, appended)
			}
			return fmt.Sprint(r.status, " ", asMessage(s.t, r))
		}
		if o[0] != refused {
			if got := fork(fmt.Sprintf(`{"name":"of-%s"}`, o[0])); got != "202 " {
				s.t.Errorf("fork %s: %s", repo, got)
			}
			continue
		}
		for _, body := range []string{``, `{"default_branch_only":true}`, `{"name":"own"}`, `{"organization":"acme"}`} {
			if got := fork(body); got != "403 Forbidden" {
				s.t.Errorf("fork %s with %s: %s", repo, body, got)
			}
		}
		line := fmt.Sprintf(`{"actor":"erin","type":"repo_forked","payload":{"source":%q,"owner":"erin","name":"told"}}`, repo)
		if r := s.f.do(http.MethodPost, "/_twin/events", "", line); r.status != http.StatusUnprocessableEntity || !strings.Contains(r.body, orgdomain.ErrBlocked.Error()) {
			s.t.Errorf("a harness's fork of %s: %d %s", repo, r.status, r.body)
		}
	}
}

// TestLogsWithABlockBefore checks what docs/releases/v0.0.9-blocks.md says of a log saved by v0.0.8:
// which events after a block stop it from loading, with what error, and that each of its two
// repairs loads and changes no number.
func TestLogsWithABlockBefore(t *testing.T) {
	t.Parallel()
	s := newBlockScene(t)
	now := s.f.twin.ReadClock().Now
	base := strings.TrimSpace(controltest.Events(s.saved()))
	next := strings.Count(base, "\n") + 2
	log := func(lines ...string) string {
		out := append(make([]string, 0, 1+len(lines)), base)
		for i, l := range lines {
			out = append(out, fmt.Sprintf(`{"seq":%d,"at":%q,%s}`, next+i, now.Format(time.RFC3339), l))
		}
		return strings.Join(out, "\n") + "\n"
	}
	load := func(jsonl string) error {
		clk, err := clock.NewStep(now, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		tw, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: strings.NewReader(jsonl)})
		if err != nil {
			return err //nolint:wrapcheck // the error is what is tested
		}
		if got, want := tw.Status().Seq, int64(strings.Count(jsonl, "\n")); got != want {
			t.Errorf("%d events of %d lines", got, want)
		}
		return tw.Close()
	}
	const block = `"actor":"frank","type":"user_blocked","payload":{"blocker":"frank","user":"erin"}`
	harmless := func(token string) string {
		return fmt.Sprintf(`"actor":"twin","type":"token_issued","payload":{"token":%q,"login":"erin","scopes":[]}`, token)
	}
	written := append(make([]string, 0, 6), harmless("first")) // the four lines and the block follow
	for _, k := range []struct {
		line, want string
		done       bool // the block has done it
	}{
		{`"actor":"erin","type":"repo_forked","payload":{"source":"frank/shared","owner":"erin","name":"shared"}`, `(repo_forked): invalid event: blocked: frank has blocked "erin"`, false},
		{`"actor":"frank","type":"issue_unassigned","payload":{"repo":"frank/shared","number":1,"user":"erin"}`, `(issue_unassigned): unknown reference: "erin" is not assigned to #1`, true},
		{`"actor":"frank","type":"commits_pushed","payload":{"repo":"erin/own","branch":"main","commits":[{"message":"m","files":[{"path":"x.txt","content":"x"}]}]}`, `(commits_pushed): unknown reference: repository "erin/own"`, false},
		{`"actor":"erin","type":"collaborator_removed","payload":{"repo":"erin/own","user":"frank"}`, `(collaborator_removed): unknown reference: "frank" is not a collaborator on erin/own`, true},
	} {
		if err := load(log(block, k.line)); err == nil || !strings.HasSuffix(err.Error(), fmt.Sprintf("line %d: event %d %s", next+1, next+1, k.want)) {
			t.Errorf("%s: %v, want %s", k.line, err, k.want)
		}
		if err := load(log(k.line, block)); err != nil {
			t.Errorf("%s before the block: %v", k.line, err)
		}
		if k.done {
			if err := load(log(block, harmless("instead"))); err != nil {
				t.Errorf("another in its place: %v", err)
			}
		}
		written = append(written, k.line)
	}
	if err := load(log(append(written, block)...)); err != nil {
		t.Errorf("all four, and the block last: %v", err)
	}
}

// asMessage is an answer's message, "" for none.
func asMessage(t *testing.T, r reply) string {
	t.Helper()
	var got struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(r.body), &got); err != nil {
		t.Fatalf("%s: %v", r.body, err)
	}
	return got.Message
}

// TestForkRoutes checks that REST's create-fork, which TestBlockEffects asks, is the one
// operation that makes a fork.
func TestForkRoutes(t *testing.T) {
	t.Parallel()
	var makes []string
	for id, row := range optable.Must() {
		if slices.Contains(row.Events, orgdomain.TypeRepoForked) {
			makes = append(makes, id)
		}
	}
	if !slices.Equal(makes, []string{"repos/create-fork"}) {
		t.Errorf("%v make forks: someone blocked has to be refused by each", makes)
	}
}

// TestBlockTakesNothing checks that a block of somebody who has nothing in the blocker's
// repositories is one event, which tells an App nothing but the block.
func TestBlockTakesNothing(t *testing.T) {
	t.Parallel()
	s := newBlockScene(t)
	want := s.seen()
	seq := s.f.twin.Status().Seq
	s.say(world.Dana, "user_blocked", `"blocker":"dana","user":"frank"`)
	if got := s.f.twin.Status().Seq; got != seq+1 {
		t.Errorf("appended %d events, want one", got-seq)
	}
	if told := owedAfter(t, s.f, seq); len(told) != 0 {
		t.Errorf("told %q", withheldFor(told))
	}
	s.wantSeen("blocked", want)
}
