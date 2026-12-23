package prdomain_test

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// TestWriteTogether: each event of one write says how many branches and tags it
// had, another ref counting as neither, and one alone says nothing.
func TestWriteTogether(t *testing.T) {
	t.Parallel()
	alone := []eventlog.Payload{prdomain.RefDeleted{Ref: "refs/tags/v1"}}
	prdomain.WriteTogether(alone, false)
	if got := prdomain.WrittenTogether(alone[0]); got != nil {
		t.Errorf("one ref alone: %+v", got)
	}
	ps := []eventlog.Payload{
		prdomain.CommitsPushed{Branch: "main"}, prdomain.RefCreated{Ref: "refs/heads/b"}, prdomain.RefUpdated{Ref: "refs/tags/v1"},
		prdomain.RefDeleted{Ref: "refs/tags/v2"}, prdomain.RefCreated{Ref: "refs/tags/v3"}, prdomain.RefCreated{Ref: "refs/notes/n"},
	}
	prdomain.WriteTogether(ps, true)
	for i, p := range ps {
		if got := prdomain.WrittenTogether(p); got == nil || *got != (prdomain.RefsTogether{Branches: 2, Tags: 3, API: true}) {
			t.Errorf("event %d: %+v", i, got)
		}
	}
}
