package pullwrite

import (
	"context"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/reviewwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// GitHub's words for refusing auto-merge, all believed: observed in public
// issues and logs (docs/domain-pull-requests.md#auto-merge cites each).
const (
	msgAutoMergeOff        = "Auto merge is not allowed for this repository"
	msgAutoMergeNoRule     = "Pull request Protected branch rules not configured for this branch"
	msgAutoMergeRestricted = "Pull request User is not authorized for this protected branch"
	msgAutoMergeMethodOff  = "Merge method merge commits are not allowed on this repository"
	msgAutoMergeClean      = "Pull request Pull request is in clean status"
	msgAutoMergeUnstable   = "Pull request Pull request is in unstable status"
)

// AutoMergeAnswer is what enabling auto-merge comes to. The zero value is that
// it can be enabled.
type AutoMergeAnswer struct {
	// Enqueue says there is nothing to wait for and the base has a merge queue:
	// GitHub adds the pull request to it instead (autoMergeQueued).
	Enqueue bool
	// On says it is enabled already: GitHub answers with what is there.
	On bool
	// Message is GitHub's refusal, "" for none.
	Message string
	// Unsupported is a case whose answer isn't known.
	Unsupported *reviewwrite.Unsupported
	// Off says it can't be enabled, though Unsupported is why the words aren't
	// known.
	Off bool
}

// EnableAutoMerge decides whether the viewer can enable auto-merge on p, which
// they have read, with the method. The domain refuses the same again, and the few
// cases only it can tell.
func EnableAutoMerge(ctx context.Context, reader *prproj.Reader, v prproj.Viewer, p prproj.Pull, method gitmodel.MergeMethod) (AutoMergeAnswer, error) {
	refused := func(message string) (AutoMergeAnswer, error) { return AutoMergeAnswer{Message: message}, nil }
	unknown := func(what string) (AutoMergeAnswer, error) { return autoMergeUnknown(what), nil }
	switch {
	case !p.Repository.Permission.AtLeast(orgdomain.Write):
		return unknown("without write")
	case p.State != prdomain.Open:
		return unknown("on a pull request that isn't open")
	case p.IsDraft:
		return unknown("on a draft")
	case !p.Repository.Settings.AllowAutoMerge:
		return refused(msgAutoMergeOff)
	case p.AutoMerge != nil:
		return AutoMergeAnswer{On: true}, nil
	}
	by, layers, err := reader.LayersFor(ctx, v, p.Repository, p.BaseBranch)
	if err != nil {
		return AutoMergeAnswer{}, fmt.Errorf("the rule on %s: %w", p.BaseBranch, err)
	}
	holding, _ := prdomain.Holding(by, layers, prdomain.BlockRestricted, true)
	switch {
	case len(layers) == 0:
		return refused(msgAutoMergeNoRule)
	case !slices.ContainsFunc(layers, prdomain.Layer.AsksOfMerge):
		answer, _ := unknown("where the base branch has only a ruleset that asks nothing of a merge (R51)")
		answer.Off = true // there is nothing to wait for
		return answer, nil
	case prdomain.AsksOf(holding).Restricted:
		return refused(msgAutoMergeRestricted)
	case prdomain.ExemptFromMerge(by, layers):
		return unknown("as someone who is, or may be, exempt from a ruleset of the base branch (R160)")
	case p.HasMergeQueue: // which has a method of its own
		return autoMergeQueued(p), nil
	}
	return autoMergeWith(p, layers, method), nil
}

// autoMergeWith is EnableAutoMerge's answer where the merge will be made with the method.
func autoMergeWith(p prproj.Pull, layers []prdomain.Layer, method gitmodel.MergeMethod) AutoMergeAnswer {
	switch {
	case !prdomain.MethodAllowed(p.Repository.Settings, layers, method):
		if method == gitmodel.MergeCommit {
			return AutoMergeAnswer{Message: msgAutoMergeMethodOff}
		}
		return autoMergeUnknown("with a method the repository doesn't allow (" + string(method) + ")")
	case prdomain.AsksOf(layers).LinearHistory && method == gitmodel.MergeCommit:
		return autoMergeUnknown("with a merge commit where the base branch's rule asks for a linear history")
	case p.HeadDeleted:
		return autoMergeUnknown("on a pull request whose head branch is gone")
	}
	return autoMergeState(p, method)
}

func autoMergeUnknown(what string) AutoMergeAnswer {
	return AutoMergeAnswer{Unsupported: &reviewwrite.Unsupported{What: "enabling auto-merge " + what, Unrecorded: true}}
}

// autoMergeQueued is EnableAutoMerge's answer where the base has a merge queue: what
// GitHub's own CLI tells its users of the request ("If required checks have not yet
// passed, auto-merge will be enabled. If required checks have passed, the pull request
// will be added to the merge queue", docs/merge-queue.md Q16). The queue doesn't ask for
// an up-to-date head, nor for what isn't required.
func autoMergeQueued(p prproj.Pull) AutoMergeAnswer {
	switch {
	case p.Queued:
		return autoMergeUnknown("on a pull request in a merge queue (docs/merge-queue.md Q82)")
	case p.HeadDeleted:
		return autoMergeUnknown("on a pull request whose head branch is gone")
	}
	switch p.MergeState() {
	case prproj.MergeStateDirty:
		return autoMergeUnknown("on a pull request that conflicts with its base")
	case prproj.MergeStateUnknown:
		return autoMergeUnknown("while the pull request's merge state is unknown")
	case prproj.MergeStateBlocked:
		return AutoMergeAnswer{}
	}
	return AutoMergeAnswer{Enqueue: true}
}

// autoMergeState is EnableAutoMerge's answer by p's merge state, once nothing
// else refuses: there has to be something to wait for.
func autoMergeState(p prproj.Pull, method gitmodel.MergeMethod) AutoMergeAnswer {
	switch p.MergeState() {
	case prproj.MergeStateClean:
		return AutoMergeAnswer{Message: msgAutoMergeClean}
	case prproj.MergeStateUnstable:
		return AutoMergeAnswer{Message: msgAutoMergeUnstable}
	case prproj.MergeStateDirty:
		return autoMergeUnknown("on a pull request that conflicts with its base")
	case prproj.MergeStateUnknown:
		return autoMergeUnknown("while the pull request's merge state is unknown")
	}
	if known, ok := p.Rebaseable(); method == gitmodel.Rebase && known && !ok {
		return autoMergeUnknown("with a rebase that can't be made")
	}
	return AutoMergeAnswer{}
}

// AutoMergeMethod is a method auto-merge could be enabled with on p, for a viewer
// asking whether it can at all: the first the settings and the base branch's layers
// all allow, else a merge commit.
func AutoMergeMethod(ctx context.Context, reader *prproj.Reader, v prproj.Viewer, p prproj.Pull) (gitmodel.MergeMethod, error) {
	_, layers, err := reader.LayersFor(ctx, v, p.Repository, p.BaseBranch)
	if err != nil {
		return "", fmt.Errorf("the rule on %s: %w", p.BaseBranch, err)
	}
	methods := []gitmodel.MergeMethod{gitmodel.MergeCommit, gitmodel.Squash, gitmodel.Rebase}
	i := slices.IndexFunc(methods, func(m gitmodel.MergeMethod) bool {
		return prdomain.MethodAllowed(p.Repository.Settings, layers, m) && (!prdomain.AsksOf(layers).LinearHistory || m != gitmodel.MergeCommit)
	})
	return methods[max(i, 0)], nil
}

// DisableAutoMerge names why the viewer can't disable p's auto-merge; nil when
// they can: the author, or anyone with write (GitHub's docs), while it is open
// with auto-merge enabled.
func DisableAutoMerge(p prproj.Pull, author bool) *reviewwrite.Unsupported {
	var what string
	switch {
	case p.AutoMerge == nil:
		what = "disabling auto-merge on a pull request without it"
	case p.State != prdomain.Open:
		what = "disabling auto-merge on a pull request that isn't open"
	case !author && !p.Repository.Permission.AtLeast(orgdomain.Write):
		what = "disabling auto-merge without write on someone else's pull request"
	default:
		return nil
	}
	return &reviewwrite.Unsupported{What: what, Unrecorded: true}
}
