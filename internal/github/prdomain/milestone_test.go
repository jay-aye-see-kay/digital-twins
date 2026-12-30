package prdomain_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Card 095's rules for milestones and labels. issueWorld has plain issue #2
// in acme/api, bob's; alice owns the organisation, bob writes, carol reads.
func TestMilestoneRules(t *testing.T) {
	t.Parallel()
	closed := prdomain.MilestoneClosed
	retitled := "v2"
	for _, c := range []struct {
		name  string
		setup []write.Payload // by alice
		actor string
		p     write.Payload
		err   error
	}{
		{"creating without triage", nil, "carol", prdomain.MilestoneCreated{Repo: "acme/api", Title: "v1"}, write.ErrNotAllowed},
		{"creating a title the repository has", []write.Payload{prdomain.MilestoneCreated{Repo: "acme/api", Title: "v1"}}, "bob", prdomain.MilestoneCreated{Repo: "acme/api", Title: "v1"}, write.ErrExists},
		{"retitling to another's title", []write.Payload{
			prdomain.MilestoneCreated{Repo: "acme/api", Title: "v1"}, prdomain.MilestoneCreated{Repo: "acme/api", Title: "v2"},
		}, "bob", prdomain.MilestoneChanged{Repo: "acme/api", Number: 1, Title: &retitled}, write.ErrExists},
		{"restating its own title", []write.Payload{prdomain.MilestoneCreated{Repo: "acme/api", Title: "v2"}}, "bob", prdomain.MilestoneChanged{Repo: "acme/api", Number: 1, Title: &retitled}, nil},
		{"closing", []write.Payload{prdomain.MilestoneCreated{Repo: "acme/api", Title: "v1"}}, "bob", prdomain.MilestoneChanged{Repo: "acme/api", Number: 1, State: &closed}, nil},
		{"deleting without triage", []write.Payload{prdomain.MilestoneCreated{Repo: "acme/api", Title: "v1"}}, "carol", prdomain.MilestoneDeleted{Repo: "acme/api", Number: 1}, write.ErrNotAllowed},
		{"deleting one that isn't there", nil, "bob", prdomain.MilestoneDeleted{Repo: "acme/api", Number: 1}, write.ErrReference},
		{"deleting twice", []write.Payload{
			prdomain.MilestoneCreated{Repo: "acme/api", Title: "v1"}, prdomain.MilestoneDeleted{Repo: "acme/api", Number: 1},
		}, "bob", prdomain.MilestoneDeleted{Repo: "acme/api", Number: 1}, write.ErrReference},
		{"milestoning with a deleted milestone", []write.Payload{
			prdomain.MilestoneCreated{Repo: "acme/api", Title: "v1"}, prdomain.MilestoneDeleted{Repo: "acme/api", Number: 1},
		}, "bob", prdomain.IssueMilestoned{Repo: "acme/api", Number: 2, Milestone: 1}, write.ErrReference},
		{"a deleted title is free again", []write.Payload{
			prdomain.MilestoneCreated{Repo: "acme/api", Title: "v1"}, prdomain.MilestoneDeleted{Repo: "acme/api", Number: 1},
		}, "bob", prdomain.MilestoneCreated{Repo: "acme/api", Title: "v1"}, nil},
	} {
		w := issueWorld()
		for _, p := range c.setup {
			w.Do("alice", p)
		}
		if err := w.Err(); err != nil {
			t.Fatalf("%s: setting up: %v", c.name, err)
		}
		w.Do(c.actor, c.p)
		if err := w.Err(); !errors.Is(err, c.err) || (c.err == nil && err != nil) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
	}
}

// A milestone's number is never used again, and deleting it takes the issues
// out of it (a later milestone, and a later milestoning, are by number).
func TestMilestoneNumbersRise(t *testing.T) {
	t.Parallel()
	w := issueWorld()
	w.Do("alice", prdomain.MilestoneCreated{Repo: "acme/api", Title: "v1"})
	w.Do("alice", prdomain.IssueMilestoned{Repo: "acme/api", Number: 2, Milestone: 1})
	w.Do("alice", prdomain.MilestoneDeleted{Repo: "acme/api", Number: 1})
	w.Do("alice", prdomain.MilestoneCreated{Repo: "acme/api", Title: "v2"})
	// The issue left the first, so it can be taken out of nothing no more,
	// and number 1 is not there to put it in.
	w.Do("alice", prdomain.IssueDemilestoned{Repo: "acme/api", Number: 2})
	if err := w.Err(); !errors.Is(err, write.ErrInvalid) {
		t.Fatalf("demilestoning an issue the deletion already took out: %v", err)
	}
	w = issueWorld()
	w.Do("alice", prdomain.MilestoneCreated{Repo: "acme/api", Title: "v1"})
	w.Do("alice", prdomain.MilestoneDeleted{Repo: "acme/api", Number: 1})
	w.Do("alice", prdomain.MilestoneCreated{Repo: "acme/api", Title: "v2"})
	w.Do("alice", prdomain.IssueMilestoned{Repo: "acme/api", Number: 2, Milestone: 1})
	if err := w.Err(); !errors.Is(err, write.ErrReference) {
		t.Fatalf("milestone 1 is not the new milestone: %v", err)
	}
	w = issueWorld()
	w.Do("alice", prdomain.MilestoneCreated{Repo: "acme/api", Title: "v1"})
	w.Do("alice", prdomain.MilestoneDeleted{Repo: "acme/api", Number: 1})
	w.Do("alice", prdomain.MilestoneCreated{Repo: "acme/api", Title: "v2"})
	w.Do("alice", prdomain.IssueMilestoned{Repo: "acme/api", Number: 2, Milestone: 2})
	if err := w.Err(); err != nil {
		t.Fatalf("the second milestone is number 2: %v", err)
	}
}

func TestLabelDescriptionLimit(t *testing.T) {
	t.Parallel()
	long := make([]byte, prdomain.MaxLabelDescription+1)
	for i := range long {
		long[i] = 'x'
	}
	w := issueWorld()
	w.Do("alice", prdomain.LabelCreated{Repo: "acme/api", Name: "wordy", Description: string(long)})
	if err := w.Err(); !errors.Is(err, write.ErrInvalid) {
		t.Errorf("a description of %d characters: %v", len(long), err)
	}
}
