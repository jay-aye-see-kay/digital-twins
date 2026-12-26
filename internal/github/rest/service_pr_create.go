package rest

import (
	"context"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/blocks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pullwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Opening a pull request over REST (milestone 4,
// docs/rest-pull-requests.md#writes): POST /repos/{owner}/{repo}/pulls as a
// command handler (write.go) on the domain's pr_opened, the event a seed
// tells. Captured: every 201 of the lab (pr-bumps 008, review-decision 007,
// bump-timing 006, ties 005, 008 and 011, edges 005, diffs 052, diff-lines
// 035, merge-gate 007, push-lag 005, merge-ok 007, 039 and 062,
// review-extras 005, graphql-shape 008), each alpha opening from a branch of
// the repository itself, and forks 017, admin opening from their fork with
// head "ghtwin-admin:branch" and maintainer_can_modify. No refusal of this
// operation was captured, so each refusal the domain makes answers not
// implemented, naming it, rather than a guess at GitHub's 422.

// PullsCreate is POST /repos/{owner}/{repo}/pulls: someone who may opens a
// pull request from head into base (the domain's rule, prdomain.PROpened:
// write on the repository for a head in it, read on the base and the fork
// for a head in a fork). It answers 201 with the pull request as pulls/get
// shows it straight after and its API URL in Location (captured: the same
// keys, pr-bumps 008; mergeable null and mergeable_state "unknown" while the
// test merge is pending, every capture).
//
// head is a branch of the repository, or "owner:branch". An owner that is
// the repository's own names the repository itself (believed, from the
// docs: the namespace is for cross-repository pull requests); another is
// that account's fork in the base's fork network (captured: forks 017).
//
// Not implemented, as the twin doesn't model them or no capture shows
// GitHub's answer: converting an issue (issue), head_repo, a fork's pull
// request without maintainer_can_modify (GitHub's default for it isn't
// captured), a head owner with no fork or more than one in the network, and
// every refusal (no title, a missing branch, no commits between the
// branches, an open pull request already joining them, no right to open).
func (s *service) PullsCreate(ctx context.Context, req *oas.PullsCreateReq, params oas.PullsCreateParams) (oas.PullsCreateRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	if err := x.issueWritable(r, false); err != nil {
		return nil, err
	}
	if err := s.notBlocked(ctx, x, v, r, blocks.Author{}); err != nil {
		return nil, err
	}
	if f := sent(sentIf("issue", req.Issue.Set), sentIf("head_repo", req.HeadRepo.Set)); len(f) > 0 {
		return nil, x.notImplemented(strings.Join(f, ", ") + " (an issue converted, or a head repository named apart from head)")
	}
	open := prdomain.PROpened{
		Repo: r.FullName(), Title: req.Title.Or(""), Body: req.Body.Or(""), Base: req.Base, Head: req.Head,
		Draft: req.Draft.Or(false),
	}
	if owner, branch, ok := strings.Cut(req.Head, ":"); ok {
		open.Head = branch
		if orgdomain.Fold(owner) != orgdomain.Fold(r.Owner.Login) {
			if open.HeadRepo, err = s.forkOf(ctx, x, v, r, owner); err != nil {
				return nil, err
			}
		}
	}
	m, set := req.MaintainerCanModify.Get()
	switch {
	case open.Cross() && !set:
		return nil, x.notImplemented("a fork's pull request without maintainer_can_modify (GitHub's default for it isn't captured)")
	case open.Cross():
		open.MaintainerCanModify = m
	case m:
		return nil, x.unrecorded("maintainer_can_modify on a head in the repository itself")()
	}
	evs, err := s.commandAll(x, v, []cause{{payload: open, refusals: refusals{
		notAllowed: x.unrecorded("opening a pull request without the right to (write on the repository for a head in it)"),
		invalid:    x.unrecorded("a pull request it refuses (no title, a branch name it refuses, no commits between the branches, or maintainer_can_modify where it isn't allowed)"),
		reference:  x.unrecorded("a pull request whose base or head branch, or head repository, isn't there"),
		exists:     x.unrecorded("a pull request joining branches an open one already joins"),
	}}})
	if err != nil {
		return nil, err
	}
	p, err := s.pulls.PullByID(ctx, v, evs[len(evs)-1].Seq)
	if err != nil {
		return nil, fmt.Errorf("the new pull request: %w", err)
	}
	o, err := s.pullObj(ctx, x, v, p, true)
	if err != nil {
		return nil, err
	}
	out := oas.PullRequestHeaders{Location: oas.NewOptString(x.pullURLs(p.PullRef).self)}
	if err := decodeInto(o, &out.Response); err != nil {
		return nil, err
	}
	return &out, nil
}

// forkOf is owner's repository in r's fork network that the viewer can see
// (pullwrite.HeadFork, shared with GraphQL's createPullRequest).
func (s *service) forkOf(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, owner string) (string, error) {
	found, u, err := pullwrite.HeadFork(ctx, s.reader, v, r, owner)
	if err != nil {
		return "", fmt.Errorf("the head's fork: %w", err)
	}
	if u != nil {
		return "", x.unsupported(u)
	}
	return found, nil
}
