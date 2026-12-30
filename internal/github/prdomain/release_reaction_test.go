package prdomain_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Who reacts to a release, and with what (card 356; believed): anyone who
// reads the repository, with one of the six emoji a release takes, once of
// each; a draft takes none; a reaction is taken back by who made it.
func TestReleaseReactions(t *testing.T) {
	t.Parallel()
	const repo = "acme/api"
	for _, c := range []struct {
		name, actor string
		then        func(published, draft int64) write.Payload
		err         error
	}{
		{"a reader reacts", "carol", func(id, _ int64) write.Payload {
			return prdomain.ReleaseReactionAdded{Repo: repo, Release: id, Content: prdomain.Rocket}
		}, nil},
		{"the same again", "bob", func(id, _ int64) write.Payload {
			return prdomain.ReleaseReactionAdded{Repo: repo, Release: id, Content: prdomain.Hooray}
		}, write.ErrExists},
		{"with -1, which a release doesn't take", "carol", func(id, _ int64) write.Payload {
			return prdomain.ReleaseReactionAdded{Repo: repo, Release: id, Content: prdomain.ThumbsDown}
		}, write.ErrInvalid},
		{"with confused", "carol", func(id, _ int64) write.Payload {
			return prdomain.ReleaseReactionAdded{Repo: repo, Release: id, Content: prdomain.Confused}
		}, write.ErrInvalid},
		{"to a draft", "bob", func(_, draft int64) write.Payload {
			return prdomain.ReleaseReactionAdded{Repo: repo, Release: draft, Content: prdomain.Rocket}
		}, prdomain.ErrDraftReaction},
		{"to none", "bob", func(id, _ int64) write.Payload {
			return prdomain.ReleaseReactionAdded{Repo: repo, Release: id + 100, Content: prdomain.Rocket}
		}, write.ErrReference},
		{"its maker takes it back", "bob", func(id, _ int64) write.Payload {
			return prdomain.ReleaseReactionRemoved{Repo: repo, Release: id, Content: prdomain.Hooray}
		}, nil},
		{"nobody else's is there to take", "carol", func(id, _ int64) write.Payload {
			return prdomain.ReleaseReactionRemoved{Repo: repo, Release: id, Content: prdomain.Hooray}
		}, write.ErrReference},
	} {
		w := releaseWorld()
		api := w.Repo(repo)
		published := api.Release("v1").By("bob").Publish().Reacts("bob", prdomain.Hooray)
		draft := api.Release("v2").By("bob").Draft()
		w.Do(c.actor, c.then(published.ID(), draft.ID()))
		if err := w.Err(); !errors.Is(err, c.err) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
	}
}
