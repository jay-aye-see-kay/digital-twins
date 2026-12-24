package orgproj_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

func TestRepoWebhook(t *testing.T) {
	t.Parallel()
	w := newWorld(t, time.Second).base()
	rd := orgproj.NewReader(w.proj)
	repo, err := rd.RepoID(t.Context(), "acme/api")
	if err != nil {
		t.Fatal(err)
	}
	set := orgdomain.Webhook{URL: "http://localhost:8182/hook", ContentType: orgdomain.HookForm}
	id := orgdomain.RepoWebhookID(w.do("alice", orgdomain.RepoWebhookCreated{Repo: "acme/api", Webhook: set, Events: []string{"status", "push"}}).Seq)
	second := orgdomain.RepoWebhookID(w.do("alice", orgdomain.RepoWebhookCreated{Repo: "acme/api", Webhook: set, Events: []string{"pull_request"}}).Seq)
	made, err := rd.RepoWebhook(t.Context(), repo, id)
	if err != nil {
		t.Fatal(err)
	}
	if made.URL != set.URL || made.ContentType != orgdomain.HookForm || made.Secret != nil || made.InsecureSSL || !made.Active ||
		made.RepoID != repo || !slices.Equal(made.Events, []string{"status", "push"}) || !made.CreatedAt.Equal(made.UpdatedAt) {
		t.Errorf("made: %+v", made)
	}
	// An edit is all of it, and moves its updated_at; a ping doesn't.
	set.Secret, set.InsecureSSL, set.Active = "s3cret", true, new(false)
	w.do("alice", orgdomain.RepoWebhookEdited{Repo: "acme/api", ID: id, Webhook: set, Events: []string{orgdomain.AnyWebhookEvent}})
	edited, err := rd.RepoWebhook(t.Context(), repo, id)
	if err != nil {
		t.Fatal(err)
	}
	if edited.Secret == nil || *edited.Secret != "s3cret" || !edited.InsecureSSL || edited.Active || !slices.Equal(edited.Events, []string{"*"}) ||
		!edited.CreatedAt.Equal(made.CreatedAt) || !edited.UpdatedAt.After(made.UpdatedAt) {
		t.Errorf("edited: %+v", edited)
	}
	w.do("alice", orgdomain.RepoWebhookPinged{Repo: "acme/api", ID: id})
	all, err := rd.RepoWebhooks(t.Context(), repo)
	if err != nil || len(all) != 2 || all[0].ID != id || all[1].ID != second || !all[0].UpdatedAt.Equal(edited.UpdatedAt) {
		t.Errorf("listed: %+v (%v)", all, err)
	}
	w.do("alice", orgdomain.RepoWebhookDeleted{Repo: "acme/api", ID: id})
	if _, err := rd.RepoWebhook(t.Context(), repo, id); !errors.Is(err, orgproj.ErrNotFound) {
		t.Errorf("deleted: %v", err)
	}
	// They go with the repository.
	w.do("alice", orgdomain.RepoDeleted{Repo: "acme/api"})
	if all, err := rd.RepoWebhooks(t.Context(), repo); err != nil || len(all) != 0 {
		t.Errorf("without the repository: %+v (%v)", all, err)
	}
}

// Whoever owns the repository: its user, or its organisation's owner with the
// lowest ID, whoever else becomes one.
func TestRepoOwnerCredential(t *testing.T) {
	t.Parallel()
	w := newWorld(t, time.Second).base()
	w.do("dave", orgdomain.RepoCreated{Owner: "dave", Name: "own", Visibility: orgdomain.Private})
	w.do("alice", orgdomain.MemberRoleChanged{Org: "acme", Member: "bob", Role: orgdomain.RoleAdmin})
	rd := orgproj.NewReader(w.proj)
	wants := func(repo, want string) {
		t.Helper()
		id, err := rd.RepoID(t.Context(), repo)
		if err != nil {
			t.Fatal(err)
		}
		if c, err := rd.RepoOwnerCredential(t.Context(), id); err != nil || c.Viewer != orgproj.Viewer(want) {
			t.Errorf("%s: %+v (%v), want %s", repo, c, err, want)
		}
	}
	wants("dave/own", "dave")
	wants("acme/api", "alice")
	w.do("bob", orgdomain.MemberRoleChanged{Org: "acme", Member: "alice", Role: orgdomain.RoleMember})
	wants("acme/api", "bob")
}
