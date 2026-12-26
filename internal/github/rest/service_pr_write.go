package rest

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/blocks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pullwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
)

// A pull request's own writes (milestone 4, docs/rest-pull-requests.md#writes):
// PATCH /repos/{owner}/{repo}/pulls/{pull_number} edits its title and body,
// and closes and reopens it, as a command handler (write.go) on the domain's
// pr_edited, pr_closed and pr_reopened (the same events a seed tells and
// issues/update makes for a pull request's issue facet). Captured: every
// 200 in pr-bumps (021 title, 029 body, 367 close, 375 reopen) and the
// cleanup closes of ten other scenarios, all by the pull request's author or
// an admin. No refusal of this operation was captured, so each refusal the
// domain makes answers not implemented, naming it, rather than a guess.

// PullsUpdate is PATCH /repos/{owner}/{repo}/pulls/{pull_number}: the
// author, or someone with write, retitles, edits the body of, closes or
// reopens a pull request (the domain's rule, prdomain.PREdited, PRClosed and
// PRReopened; GitHub's docs: "you must have write access to the head or the
// source branch"). It answers 200 with the pull request as pulls/get shows
// it (captured: the same keys, pr-bumps 021).
//
// A field at its current value causes nothing, so a client restating the
// pull request appends nothing and bumps nothing (believed, as issues/update
// is captured to: issues-rest 036 and 049). A changed title, body and base
// are one pr_edited, and a state change follows it, in one request
// (pullwrite.Update). state "closed" on a merged pull request is its REST state
// already, so it changes nothing (believed). A base change (card 132,
// believed) moves an open pull request onto another branch of the
// repository; the projection derives its commits, files, outdated threads,
// test merge and base_ref_changed item.
//
// Not implemented, as the twin doesn't model them or no capture shows
// GitHub's answer: a maintainer_can_modify other than the current value, a
// base change under an approval a stale-approval rule might dismiss, and
// every refusal (another user's pull request without write, an empty title,
// reopening a merged pull request or one whose head branch is gone, a base
// change pullwrite.BaseChange or the domain refuses).
func (s *service) PullsUpdate(ctx context.Context, req oas.OptPullsUpdateReq, params oas.PullsUpdateParams) (oas.PullsUpdateRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	p, err := s.pull(ctx, x, v, params.Owner, params.Repo, params.PullNumber)
	if err != nil {
		return nil, err
	}
	if err := x.issueWritable(p.Repository, false); err != nil {
		return nil, err
	}
	ask := pullUpdateAsk(req.Value)
	if err := s.mayUpdate(ctx, x, v, p.Repository, p.Author.Login, ask.Title != nil || ask.Body != nil || ask.Base != nil, blocks.Pull(p)); err != nil {
		return nil, err
	}
	out, err := pullwrite.Update(p, ask, s.appender(x, v))
	if err != nil {
		return nil, err //nolint:wrapcheck // the append function's answer
	}
	if out.Result != pullwrite.Updated {
		return nil, x.pullUpdateRefusal(out)
	}
	if len(out.Events) > 0 {
		if p, err = s.pull(ctx, x, v, params.Owner, params.Repo, params.PullNumber); err != nil {
			return nil, err
		}
	}
	o, err := s.pullObj(ctx, x, v, p, true)
	if err != nil {
		return nil, err
	}
	var res oas.PullRequest
	if err := decodeInto(o, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

// pullUpdateAsk is a PATCH body as the update it asks for.
func pullUpdateAsk(b oas.PullsUpdateReq) pullwrite.PullUpdate {
	var ask pullwrite.PullUpdate
	if t, ok := b.Title.Get(); ok {
		ask.Title = &t
	}
	if s, ok := b.Body.Get(); ok {
		ask.Body = &s
	}
	if s, ok := b.Base.Get(); ok {
		ask.Base = &s
	}
	if m, ok := b.MaintainerCanModify.Get(); ok {
		ask.MaintainerCanModify = &m
	}
	if st, ok := b.State.Get(); ok {
		ask.State = prdomain.State(st)
	}
	return ask
}

// pullUpdateRefusal is pulls/update's answer to an update that wasn't made. No refusal
// of it was captured, so each is not implemented, by name.
func (x *exchange) pullUpdateRefusal(out pullwrite.UpdateOutcome) error {
	var rf refusals
	switch out.Result {
	case pullwrite.UpdateBaseUnsupported:
		return x.unsupported(out.Unsupported)
	case pullwrite.UpdateMaintainersUnsupported:
		return x.notImplemented("a change of maintainer_can_modify")
	case pullwrite.UpdateEditRefused:
		rf = refusals{
			notAllowed: x.unrecorded("a pull request edit by someone who may not edit it"),
			invalid:    x.unrecorded("a pull request title it refuses"),
		}
	case pullwrite.UpdateBaseRefused:
		rf = refusals{
			notAllowed: x.unrecorded(pullwrite.BaseNotAllowed),
			invalid:    x.unrecorded("a pull request title or " + pullwrite.BaseInvalid),
			reference:  x.unrecorded(pullwrite.BaseMissing),
			exists:     x.unrecorded(pullwrite.BaseDuplicate),
			cases:      []refusalCase{{err: prdomain.ErrBaseChangeUnmodelled, answer: func() error { return x.notImplemented(pullwrite.BaseUnmodelled) }}},
		}
	case pullwrite.UpdateCloseRefused:
		rf = refusals{
			notAllowed: x.unrecorded("closing a pull request by someone who may not close it"),
			invalid:    x.unrecorded("closing a pull request it refuses"),
		}
	case pullwrite.UpdateReopenRefused:
		rf = refusals{
			notAllowed: x.unrecorded("reopening a pull request it can't reopen (merged, its head or base branch gone, or by someone who may not)"),
			invalid:    x.unrecorded("reopening a pull request it refuses"),
			reference:  x.unrecorded("reopening a pull request whose head branch is missing"),
			exists:     x.unrecorded("reopening a pull request another open one duplicates"),
		}
	case pullwrite.Updated, pullwrite.UpdateFacetRefused: // it asks for no facets
	}
	return x.domainRefused(rf, out.Refusal)
}
