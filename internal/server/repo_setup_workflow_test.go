package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerSeesANewRepositorySetUp: a consumer that creates a repository and
// reads it before GitHub would have finished creating it sees no time to come,
// and then the ones GitHub gives, 2 s after created_at (captured, new-repos)
// and its labels after that, over both APIs. Only the creation's own answer has
// them at once, as GitHub gives it when it has finished
// (docs/consistency.md#repository-set-up).
func TestConsumerSeesANewRepositorySetUp(t *testing.T) {
	t.Parallel()
	c := newSetUp(t)
	const fresh = "/repos/acme/fresh"
	if got, want := c.create("fresh"), (repoTimes{c.second(0), c.second(2), c.second(2)}); got != want {
		t.Errorf("the creation answers %v, want %v", got, want)
	}
	c.shows("fresh", 0, 0, 0, 0)
	if r := c.f.do(http.MethodPut, fresh+"/contents/a.txt", world.Token(world.Owner), oneFile); r.status < http.StatusBadRequest {
		t.Errorf("a write before the set-up: %d %s", r.status, r.body)
	}
	// A change in the meantime is a bump of its own, and doesn't lose the set-up's.
	c.move(1)
	c.ask(http.MethodPatch, fresh, `{"description":"New"}`, http.StatusOK)
	c.shows("fresh", 1, 0, 0, 0)
	c.move(2)
	c.shows("fresh", 2, 2, 0, 0)
	c.move(3) // five of the labels are made: they show it with the others
	c.shows("fresh", 2, 2, 0, 0)
	c.move(4)
	c.shows("fresh", 2, 2, 3, 4)
	c.ask(http.MethodPut, fresh+"/contents/a.txt", oneFile, http.StatusCreated)
}

// TestHarnessTurnsRepositorySetUpOff: with repo_setup_delay 0 a new repository
// has all its times at once, and may be written to in the second it is created.
func TestHarnessTurnsRepositorySetUpOff(t *testing.T) {
	t.Parallel()
	c := newSetUp(t)
	if r := c.f.do(http.MethodPost, "/_twin/consistency", "", `{"repo_setup_delay":0}`); r.status != http.StatusOK {
		t.Fatalf("set: %d %s", r.status, r.body)
	}
	if got, want := c.create("instant"), (repoTimes{c.second(0), c.second(0), c.second(0)}); got != want {
		t.Errorf("the creation answers %v, want %v", got, want)
	}
	c.ask(http.MethodPut, "/repos/acme/instant/contents/a.txt", oneFile, http.StatusCreated)
	c.shows("instant", 0, 0, 0, 0)
	c.move(10)
	c.shows("instant", 0, 0, 0, 0)
}

// TestDefaultIssueTypesAreDatedOnceMade: an organisation's default issue types
// are made 2 s after it (captured, issues-rest), and read as made with it before.
func TestDefaultIssueTypesAreDatedOnceMade(t *testing.T) {
	t.Parallel()
	c := newSetUp(t)
	tell(t, c.f, `{"actor":"owen","type":"org_created","payload":{"login":"young"}}`)
	for now, want := range []int{0, 0, 2, 2} {
		c.move(now)
		var types []repoTimes
		c.decode(c.ask(http.MethodGet, "/orgs/young/issue-types", "", http.StatusOK), &types)
		if len(types) != 3 || types[0].Created != c.second(want) || types[0].Updated != c.second(want) {
			t.Errorf("at %d s: issue types %v, want of %s", now, types, c.second(want))
		}
	}
}

const oneFile = `{"message":"Add a file","content":"b25lCg=="}`

type repoTimes struct {
	Created string `json:"created_at"`
	Updated string `json:"updated_at"`
	Pushed  string `json:"pushed_at"`
}

// setUp is a twin of the base world on a manual clock, asked as its owner. Its
// times are in seconds from the start.
type setUp struct {
	t  *testing.T
	f  *fixture
	at time.Time
}

func newSetUp(t *testing.T) setUp {
	t.Helper()
	at := time.Date(2026, time.December, 1, 9, 0, 0, 0, time.UTC)
	clk, err := clock.NewManual(at)
	if err != nil {
		t.Fatal(err)
	}
	return setUp{t: t, f: newFixtureOf(t, clk, world.BaseJSONL()), at: at}
}

func (c setUp) second(n int) string {
	return c.at.Add(time.Duration(n) * time.Second).Format(time.RFC3339)
}

func (c setUp) move(n int) {
	c.t.Helper()
	if _, _, err := c.f.twin.SetClock(c.at.Add(time.Duration(n) * time.Second)); err != nil {
		c.t.Fatal(err)
	}
}

func (c setUp) ask(method, path, body string, want int) string {
	c.t.Helper()
	r := c.f.do(method, path, world.Token(world.Owner), body)
	if r.status != want {
		c.t.Fatalf("%s %s: %d %s, want %d", method, path, r.status, r.body, want)
	}
	return r.body
}

func (c setUp) decode(body string, into any) {
	c.t.Helper()
	if err := json.Unmarshal([]byte(body), into); err != nil {
		c.t.Fatalf("%v: %s", err, body)
	}
}

func (c setUp) create(name string) (answer repoTimes) {
	c.t.Helper()
	c.decode(c.ask(http.MethodPost, "/orgs/acme/repos", fmt.Sprintf(`{"name":%q,"auto_init":true}`, name), http.StatusCreated), &answer)
	return answer
}

// shows checks what both APIs read of a repository created at the start: when
// it was updated and pushed, and when its first and last default labels were
// made.
func (c setUp) shows(name string, updated, pushed, first, last int) {
	c.t.Helper()
	want := repoTimes{c.second(0), c.second(updated), c.second(pushed)}
	var rest repoTimes
	c.decode(c.ask(http.MethodGet, "/repos/acme/"+name, "", http.StatusOK), &rest)
	type times struct {
		Created string `json:"createdAt"`
		Updated string `json:"updatedAt"`
	}
	var answer struct {
		Data struct {
			Repository struct {
				times

				Pushed string `json:"pushedAt"`
				Labels struct {
					Nodes []times `json:"nodes"`
				} `json:"labels"`
			} `json:"repository"`
		} `json:"data"`
	}
	query := `{"query":"{ repository(owner: \"acme\", name: \"` + name + `\") { createdAt updatedAt pushedAt labels(first: 10) { nodes { createdAt updatedAt } } } }"}`
	c.decode(c.ask(http.MethodPost, "/graphql", query, http.StatusOK), &answer)
	got := answer.Data.Repository
	if rest != want || (repoTimes{got.Created, got.Updated, got.Pushed}) != want {
		c.t.Errorf("%s: REST %v, GraphQL %v, want %v", name, rest, got, want)
	}
	labels := got.Labels.Nodes
	if len(labels) != 10 || labels[0] != (times{c.second(first), c.second(first)}) || labels[9] != (times{c.second(last), c.second(last)}) {
		c.t.Errorf("%s: labels %v, want the first of %s and the last of %s", name, labels, c.second(first), c.second(last))
	}
}
