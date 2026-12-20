package rest

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pullwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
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
// (commandAll). state "closed" on a merged pull request is its REST state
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
	b := req.Value
	if base, ok := b.Base.Get(); ok && base != p.BaseBranch {
		if u := pullwrite.BaseChange(p, base); u != nil {
			return nil, x.unsupported(u)
		}
	}
	if m, ok := b.MaintainerCanModify.Get(); ok && m != p.MaintainerCanModify {
		return nil, x.notImplemented("a change of maintainer_can_modify")
	}
	causes := pullUpdateCauses(x, p, b)
	if _, err := s.commandAll(x, v, causes); err != nil {
		return nil, err
	}
	if len(causes) > 0 {
		if p, err = s.pull(ctx, x, v, params.Owner, params.Repo, params.PullNumber); err != nil {
			return nil, err
		}
	}
	o, err := s.pullObj(ctx, x, v, p, true)
	if err != nil {
		return nil, err
	}
	var out oas.PullRequest
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// pullUpdateCauses are a PATCH body's causes against the pull request as it
// is: the edit, then the state.
func pullUpdateCauses(x *exchange, p prproj.Pull, b oas.PullsUpdateReq) []cause {
	repo := p.Repository.FullName()
	var causes []cause
	var title, body, base *string
	if t, ok := b.Title.Get(); ok && t != p.Title {
		title = &t
	}
	if s, ok := b.Body.Get(); ok && s != deref(p.Body) {
		body = &s
	}
	if s, ok := b.Base.Get(); ok && s != p.BaseBranch {
		base = &s
	}
	if title != nil || body != nil || base != nil {
		rf := refusals{
			notAllowed: x.unrecorded("a pull request edit by someone who may not edit it"),
			invalid:    x.unrecorded("a pull request title it refuses"),
		}
		if base != nil {
			// One edit, so one base_ref_changed and one bump, as one request
			// is (believed).
			rf = refusals{
				notAllowed: x.unrecorded(pullwrite.BaseNotAllowed),
				invalid:    x.unrecorded("a pull request title or " + pullwrite.BaseInvalid),
				reference:  x.unrecorded(pullwrite.BaseMissing),
				exists:     x.unrecorded(pullwrite.BaseDuplicate),
				cases:      []refusalCase{{err: prdomain.ErrBaseChangeUnmodelled, answer: func() error { return x.notImplemented(pullwrite.BaseUnmodelled) }}},
			}
		}
		causes = append(causes, cause{
			payload:  prdomain.PREdited{Repo: repo, Number: p.Number, Title: title, Body: body, Base: base},
			refusals: rf,
		})
	}
	st, ok := b.State.Get()
	switch {
	case !ok:
	case st == oas.PullsUpdateReqStateClosed && p.State == prdomain.Open:
		causes = append(causes, cause{
			payload: prdomain.PRClosed{Repo: repo, Number: p.Number},
			refusals: refusals{
				notAllowed: x.unrecorded("closing a pull request by someone who may not close it"),
				invalid:    x.unrecorded("closing a pull request it refuses"),
			},
		})
	case st == oas.PullsUpdateReqStateOpen && p.State != prdomain.Open:
		causes = append(causes, cause{
			payload: prdomain.PRReopened{Repo: repo, Number: p.Number},
			refusals: refusals{
				notAllowed: x.unrecorded("reopening a pull request it can't reopen (merged, its head or base branch gone, or by someone who may not)"),
				invalid:    x.unrecorded("reopening a pull request it refuses"),
				reference:  x.unrecorded("reopening a pull request whose head branch is missing"),
				exists:     x.unrecorded("reopening a pull request another open one duplicates"),
			},
		})
	}
	return causes
}
