package webhook

import (
	"maps"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// AboutRef is what a create or delete payload is about: a branch or a tag, by
// its name without refs/heads/ or refs/tags/.
type AboutRef struct {
	Name string
	Tag  bool
	// Made is create's: the repository's default branch and description go with
	// a ref that is made.
	Made bool
}

// Why the twin can't make a create or a delete delivery.
const (
	refRenamed  = "whether renaming a branch is announced as one deleted and one created isn't documented (open question W110)"
	refNewRepo  = "whether a new repository's first branches are announced as created isn't documented (open question W111)"
	refOfGroup  = "whether the branch a merge queue makes or deletes for a group is announced beside its push isn't documented (open question Q70)"
	refTogether = "GitHub's docs cap the tags created or deleted at once, and don't say whether those GraphQL's updateRefs writes count, nor whether push's cap on branches holds (open question W112)"
)

// create is the create event: every branch and tag that an event makes,
// whatever the event, by push's comparison of the refs before it and after. Those of
// a merge queue's groups are withheld.
func create(known []write.Payload) Family {
	return Family{Event: "create", Causes: refCauses(known, func(p write.Payload, was, now prdb.PushState) []Notice {
		made := refsIn(p, now, was)
		for i := range made {
			if about, ok := made[i].About.(AboutRef); ok {
				about.Made = true
				made[i].About = about
			}
		}
		return made
	}, func(g groupMoves, _, _ prdb.PushState) []Notice { return groupRefs(len(g.made)) })}
}

// groupRefs withholds the create or delete of so many groups' branches.
func groupRefs(n int) []Notice {
	return slices.Repeat([]Notice{{Withheld: refOfGroup, Sender: orgdomain.MergeQueueBot}}, n)
}

// refsIn are what an event owes for the branches and tags that are in one of
// its two states and not in the other, by full name: was and then now for those
// deleted, the other way round for those made. The docs speak of a branch
// or a tag, so any other ref owes nothing.
func refsIn(p write.Payload, in, out prdb.PushState) []Notice {
	refs := slices.DeleteFunc(slices.Sorted(maps.Keys(in.Refs)), func(ref string) bool {
		_, both := out.Refs[ref]
		return both || isGroupRef(ref) || !strings.HasPrefix(ref, gitmodel.HeadsPrefix) && !strings.HasPrefix(ref, gitmodel.TagsPrefix)
	})
	if len(refs) == 0 {
		return nil
	}
	switch p.(type) {
	case prdomain.BranchRenamed:
		return []Notice{{Withheld: refRenamed}}
	case orgdomain.RepoCreated, orgdomain.RepoForked, orgdomain.RepoGenerated:
		return []Notice{{Withheld: refNewRepo}}
	}
	together := prdomain.WrittenTogether(p)
	notices := make([]Notice, 0, len(refs))
	for _, ref := range refs {
		name, tag := strings.CutPrefix(ref, gitmodel.TagsPrefix)
		n := Notice{About: AboutRef{Name: strings.TrimPrefix(name, gitmodel.HeadsPrefix), Tag: tag}}
		switch {
		case together == nil:
		case tag && together.Tags > maxPushedTags && !together.API:
			continue // documented: "when more than three tags are created at once"
		case tag && together.Tags > maxPushedTags, !tag && together.Branches > maxPushedBranches:
			n.Withheld = refTogether
		}
		notices = append(notices, n)
	}
	return notices
}
