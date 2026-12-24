package prdomain

import (
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// A write of several refs (RefsTogether) is an event for each, one after another,
// but one write to GitHub, which looks at the repository as it was before it
// (inferred, R130). So what "other branches" reach is asked of the branches as they
// were: a new branch's or tag's commits are new in whatever order the client named
// the refs.

// refsWrite is a write of several refs part of which is applied.
type refsWrite struct {
	actor string
	at    time.Time
	of    RefsTogether
	left  int      // how many of its branches and tags are still to come
	tips  []string // of every branch before it
}

// writtenRef is the repository and ref of an event that a write of several refs may
// hold, "" for one that is neither a branch nor a tag, which such a write doesn't
// count.
func writtenRef(p eventlog.Payload) (repo, ref string) {
	switch p := p.(type) {
	case CommitsPushed:
		return p.Repo, gitmodel.HeadsPrefix + p.Branch
	case RefCreated:
		repo, ref = p.Repo, p.Ref
	case RefUpdated:
		repo, ref = p.Repo, p.Ref
	case RefDeleted:
		repo, ref = p.Repo, p.Ref
	}
	if !strings.HasPrefix(ref, gitmodel.HeadsPrefix) && !strings.HasPrefix(ref, gitmodel.TagsPrefix) {
		return repo, ""
	}
	return repo, ref
}

// holds says the event is of the write too.
func (w *refsWrite) holds(ev eventlog.Event) bool {
	t := WrittenTogether(ev.Payload)
	return w != nil && t != nil && w.left > 0 && *t == w.of && w.actor == ev.Actor && w.at.Equal(ev.At)
}

// trackWrite notes a branch's or a tag's event of a write of several refs, before it is
// applied.
func (d *Domain) trackWrite(ev eventlog.Event) {
	t := WrittenTogether(ev.Payload)
	repo, ref := writtenRef(ev.Payload)
	if t == nil || ref == "" {
		return
	}
	rs := d.state(repo)
	if !rs.writing.holds(ev) {
		rs.writing = &refsWrite{actor: ev.Actor, at: ev.At, of: *t, left: t.Branches + t.Tags, tips: tipsOf(d.git(rs))}
	}
	if rs.writing.left--; rs.writing.left <= 0 {
		rs.writing = nil
	}
}

// tipsBefore are the tips of the repository's branches, whose store this is, before
// the write the event is of.
func (rs *repoState) tipsBefore(ev eventlog.Event, store *gitmodel.Store) []string {
	if rs.writing.holds(ev) {
		return rs.writing.tips
	}
	return tipsOf(store)
}

func tipsOf(store *gitmodel.Store) []string {
	branches := store.Branches()
	out := make([]string, 0, len(branches))
	for _, b := range branches {
		if c, ok := store.Tip(b); ok {
			out = append(out, c.SHA)
		}
	}
	return out
}
