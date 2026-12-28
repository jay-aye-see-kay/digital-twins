package prdomain

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// The workflows on `release` (docs/actions.md#releases): what a release's event did, by the
// activity types of the page, run for the release's commit as its tag.

const eventRelease = "release"

// The activity types of `release` that only it has.
const (
	donePublished   = "published"
	doneReleased    = "released"
	donePrereleased = "prereleased"
)

const unknownPrerelease = "event-unclear: whether a release that is changed into a pre-release is `prereleased` isn't documented (A78)"

// releaseBefore is the release an event names as it was, nil for none.
func (d *Domain) releaseBefore(p eventlog.Payload) *release {
	var (
		repo string
		id   int64
	)
	switch p := p.(type) {
	case ReleaseEdited:
		repo, id = p.Repo, p.Release
	case ReleasePublished:
		repo, id = p.Repo, p.Release
	case ReleaseDeleted:
		repo, id = p.Repo, p.Release
	default:
		return nil
	}
	rs := d.current(repo)
	if rs == nil || rs.releases == nil || rs.releases.all[id] == nil {
		return nil
	}
	was := *rs.releases.all[id]
	return &was
}

// releaseActivity is something that was done to a release, and whether the twin knows that
// GitHub calls it so.
type releaseActivity struct{ activity, unknown string }

// releaseActivities are what an event did to a release, for workflows: none for a draft, as
// "workflows are not triggered for the created, edited, or deleted activity types for draft
// releases" (documented).
//
//   - Made, published: `created` ("a release or pre-release was published without
//     previously being saved as a draft"), `published`, and `released` or `prereleased`.
//   - A draft published: `published`, and `released` unless it is a pre-release: "the
//     prereleased type will not trigger for pre-releases published from draft releases".
//   - Edited: `edited`, and `released` for "a pre-release [that] was changed to a release".
//   - Deleted: `deleted`.
func releaseActivities(p eventlog.Payload, was *release) (repo string, id int64, done []releaseActivity) {
	is := func(names ...string) []releaseActivity {
		out := make([]releaseActivity, len(names))
		for i, name := range names {
			out[i] = releaseActivity{activity: name}
		}
		return out
	}
	switch p := p.(type) {
	case ReleaseCreated:
		switch {
		case p.Draft:
		case p.Prerelease:
			done = is(doneCreated, donePublished, donePrereleased)
		default:
			done = is(doneCreated, donePublished, doneReleased)
		}
		return p.Repo, 0, done
	case ReleasePublished:
		if was != nil && was.draft {
			done = is(donePublished)
			if !was.prerelease {
				done = append(done, releaseActivity{activity: doneReleased})
			}
		}
		return p.Repo, p.Release, done
	case ReleaseEdited:
		if was != nil && !was.draft {
			done = is(doneEdited)
			switch {
			case p.Prerelease == nil || *p.Prerelease == was.prerelease:
			case was.prerelease:
				done = append(done, releaseActivity{activity: doneReleased})
			default:
				done = append(done, releaseActivity{donePrereleased, unknownPrerelease})
			}
		}
		return p.Repo, p.Release, done
	case ReleaseDeleted:
		if was != nil && !was.draft {
			done = is(doneDeleted)
		}
		return p.Repo, p.Release, done
	}
	return "", 0, nil
}

// releaseTriggers are the runs that an event of a release starts: of the workflow files of
// the release's commit, with "Last commit in the tagged release" as their commit and "Tag
// ref of release refs/tags/<tag_name>" as their ref (documented). What a job does with its
// own token starts none.
func (d *Domain) releaseTriggers(ev eventlog.Event, was runsBefore) []trigger {
	repo, id, done := releaseActivities(ev.Payload, was.release)
	if len(done) == 0 || causedByAJob(ev.Actor) {
		return nil
	}
	rs := d.current(repo)
	if rs == nil {
		return nil
	}
	r := was.release // of one that is gone
	if id == 0 {
		id = ev.Seq
	}
	if now := rs.rel().all[id]; now != nil {
		r = now
	}
	if r == nil {
		return nil
	}
	c, ok := commitAt(d.git(rs), r.commit)
	if !ok {
		return nil
	}
	var out []trigger
	for _, a := range done {
		payload := func() []workflowplan.Field {
			return []workflowplan.Field{field(eventRelease, workflowplan.Part(
				field("id", workflowplan.Number(float64(r.id))), field("tag_name", workflowplan.Text(r.tag)),
				field("draft", workflowplan.Bool(r.draft)), field("prerelease", workflowplan.Bool(r.prerelease)),
			))}
		}
		for _, t := range d.otherTrigger(rs, otherActivity{event: eventRelease, activity: a.activity, title: r.tag, unknown: a.unknown, payload: payload}, ev.Actor) {
			t.from, t.sha, t.branch, t.ref = c, c.SHA, r.tag, gitmodel.TagsPrefix+r.tag
			t.known = func() map[string]workflowplan.Value {
				return d.withEvent(rs, eventRelease, ev.Actor, d.knownOf(rs, c, r.tag, refTag), a.activity, payload()...)
			}
			out = append(out, t)
		}
	}
	return out
}
