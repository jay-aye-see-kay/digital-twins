package orgproj_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// TestTopicsReplace (card 074): a repository's topics are the last list it
// was given, in order; a topic it still has keeps its RepositoryTopic ID, one it
// loses goes, and a topic outlives every repository that had it.
func TestTopicsReplace(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	rd := orgproj.NewReader(w.proj)
	readRepo := func(name string) orgproj.Repo {
		t.Helper()
		r, err := rd.Repo(ctx, "alice", name)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	read := func() orgproj.Repo { return readRepo("acme/web") }
	if got := read().TopicNames(); len(got) != 0 {
		t.Fatalf("a new repository has topics %q", got)
	}
	before := read().UpdatedAt
	w.do("alice", orgdomain.RepoTopicsReplaced{Repo: "acme/web", Names: []string{"go", "api"}})
	first := read()
	// Sorted by name, whatever order they were sent in (captured: org-writes
	// repo-2 017).
	if got := first.TopicNames(); !slices.Equal(got, []string{"api", "go"}) {
		t.Fatalf("topics %q, want api and go, by name", got)
	}
	if !first.UpdatedAt.After(before) {
		t.Errorf("replacing topics left updated_at at %s", first.UpdatedAt)
	}
	w.do("alice", orgdomain.RepoTopicsReplaced{Repo: "acme/web", Names: []string{"cli", "api"}})
	second := read()
	if got := second.TopicNames(); !slices.Equal(got, []string{"api", "cli"}) {
		t.Fatalf("topics %q, want api and cli, by name", got)
	}
	if second.Topics[0].ID != first.Topics[0].ID || second.Topics[0].Topic != first.Topics[0].Topic {
		t.Errorf("api changed identity: %+v then %+v", first.Topics[0], second.Topics[0])
	}
	if second.Topics[1].ID == first.Topics[1].ID {
		t.Errorf("cli took go's RepositoryTopic ID %d", second.Topics[1].ID)
	}
	w.do("alice", orgdomain.RepoTopicsReplaced{Repo: "acme/web", Names: []string{}})
	if got := read().Topics; len(got) != 0 {
		t.Errorf("cleared, still %+v", got)
	}
	topic, err := rd.Topic(ctx, "GO")
	if err != nil || topic != first.Topics[1].Topic {
		t.Errorf("Topic(GO) = %+v, %v; want go, which no repository has now: %+v", topic, err, first.Topics[1].Topic)
	}
	if _, err := rd.Topic(ctx, "never"); !errors.Is(err, orgproj.ErrNotFound) {
		t.Errorf("a topic nothing named: %v, want ErrNotFound", err)
	}
	// A topic another repository is given later is the same topic.
	w.do("alice", orgdomain.RepoTopicsReplaced{Repo: "acme/api", Names: []string{"go"}})
	if api := readRepo("acme/api"); len(api.Topics) != 1 || api.Topics[0].Topic != first.Topics[1].Topic {
		t.Errorf("acme/api's go is %+v, want %+v", api.Topics, first.Topics[1].Topic)
	}
}
