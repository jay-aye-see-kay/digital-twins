package prdomain_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// teams is base with alice's teams: core (closed, read on acme/api), its
// child web (closed, no grant of its own), hidden (secret, read on
// acme/api, alice's alone) and idle (closed, no grant).
func teams() *story.World {
	w := base()
	w.Do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Core", Privacy: orgdomain.TeamClosed})
	w.Do("alice", orgdomain.TeamRepoAdded{Org: "acme", Team: "core", Repo: "acme/api", Permission: orgdomain.Read})
	w.Do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Web", Parent: "core"})
	w.Do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Hidden", Privacy: orgdomain.TeamSecret, Repos: []string{"acme/api"}})
	w.Do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Idle", Privacy: orgdomain.TeamClosed})
	return w
}

func asked(team string) prdomain.PRReviewRequested {
	return prdomain.PRReviewRequested{Repo: "acme/api", Number: 1, Team: team}
}

// TestTeamReviewRequests: a team is asked by slug when the actor has write,
// sees the team, and the team (or a parent) has a grant on the repository;
// once, until it is taken back. A request names a user or a team, not both
// or neither, and a deleted team is asked no longer.
func TestTeamReviewRequests(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		setup func(w *story.World)
		actor string
		p     eventlog.Payload
		err   error
	}{
		{"a team with a grant", nil, "alice", asked("core"), nil},
		{"a team by its parent's grant, in another case", nil, "alice", asked("WEB"), nil},
		{"a secret team by its owner", nil, "alice", asked("hidden"), nil},
		{"a team without access", nil, "alice", asked("idle"), eventlog.ErrNotAllowed},
		{"no such team", nil, "alice", asked("nobody"), eventlog.ErrReference},
		// bob has write on acme/api and, a member, sees closed teams.
		{"a closed team by a member with write", nil, "bob", asked("core"), nil},
		{"a secret team by a member outside it", nil, "bob", asked("hidden"), eventlog.ErrReference},
		{"without write", nil, "carol", asked("core"), eventlog.ErrNotAllowed},
		{"twice", func(w *story.World) { w.Do("alice", asked("core")) }, "alice", asked("Core"), eventlog.ErrExists},
		{"a user and a team", nil, "alice", prdomain.PRReviewRequested{Repo: "acme/api", Number: 1, Reviewer: "carol", Team: "core"}, eventlog.ErrInvalid},
		{"neither", nil, "alice", prdomain.PRReviewRequested{Repo: "acme/api", Number: 1}, eventlog.ErrInvalid},
		{"taken back", func(w *story.World) { w.Do("alice", asked("core")) }, "alice",
			prdomain.PRReviewRequestRemoved{Repo: "acme/api", Number: 1, Team: "core"}, nil},
		{"taken back when not asked", nil, "alice", prdomain.PRReviewRequestRemoved{Repo: "acme/api", Number: 1, Team: "core"}, eventlog.ErrReference},
		{"taken back after the team is deleted", func(w *story.World) {
			w.Do("alice", asked("core"))
			w.Do("alice", orgdomain.TeamDeleted{Org: "acme", Team: "core"})
		}, "alice", prdomain.PRReviewRequestRemoved{Repo: "acme/api", Number: 1, Team: "core"}, eventlog.ErrReference},
		{"a new team of a deleted one's name is a new team", func(w *story.World) {
			w.Do("alice", asked("core"))
			w.Do("alice", orgdomain.TeamDeleted{Org: "acme", Team: "core"})
			w.Do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Core", Privacy: orgdomain.TeamClosed, Repos: []string{"acme/api"}})
		}, "alice", asked("core"), nil},
	} {
		w := teams()
		if c.setup != nil {
			c.setup(w)
		}
		w.Do(c.actor, c.p)
		if err := w.Err(); !errors.Is(err, c.err) || (c.err == nil && err != nil) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
	}
}
