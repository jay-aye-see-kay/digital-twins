package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Reactions to a release (card 356, docs/domain-releases.md#reactions):
// listed, made and taken back as an issue's are (service_reaction_write.go),
// with the six emoji GitHub's description gives a release. Believed: an
// issue's answers are captured, a release's are not.

const opReactionsCreateForRelease = "reactions/create-for-release"

// releaseContents are the six emoji a release takes, as REST spells them, in
// the order the create operation's enum has them.
func releaseContents() []string {
	out := make([]string, 0, len(prdomain.ReleaseContents()))
	for _, c := range prdomain.ReleaseContents() {
		out = append(out, string(c))
	}
	return out
}

// withReleaseReactions adds a release's reaction rollup to its body, when
// somebody has reacted to it: a release nobody reacted to has no such key
// (observed 2026-12-28 on the public cli/cli and jqlang/jq: present with all
// ten keys, -1 and confused at zero, on each release with a reaction, and
// absent from the others).
func (s *service) withReleaseReactions(ctx context.Context, x *exchange, v auth.Viewer, o *obj, repo string, rel prproj.Release) (*obj, error) {
	if rel.Draft {
		return o, nil
	}
	rollup, err := s.reactions(ctx, v, 0, prdomain.OnRelease, rel.ID, fmt.Sprintf("%s/releases/%d", x.repoAPI(repo), rel.ID))
	if err != nil {
		return nil, err
	}
	if n, _ := rollup.vals["total_count"].(int); n == 0 {
		return o, nil
	}
	return o.set("reactions", rollup), nil
}

// reactedRelease is the release a reaction request names, as the viewer sees
// it: the releases' own 404 for one that isn't there. A draft's reactions
// aren't implemented: nothing says whether GitHub has any.
func (s *service) reactedRelease(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string, id int) (orgproj.Repo, prproj.Release, error) {
	r, err := s.repo(ctx, x, v, owner, repo)
	if err != nil {
		return r, prproj.Release{}, err
	}
	rel, err := s.pulls.Release(ctx, v, r.ID, int64(id))
	if err != nil {
		return r, prproj.Release{}, releaseRead(x, err)
	}
	if rel.Draft {
		return r, prproj.Release{}, x.unrecorded("the reactions of a draft release")()
	}
	return r, rel, nil
}

// ReactionsListForRelease is GET /repos/{owner}/{repo}/releases/{release_id}/reactions.
// A content outside the six lists every reaction, as one outside the eight
// does for an issue (observed there).
func (s *service) ReactionsListForRelease(ctx context.Context, params oas.ReactionsListForReleaseParams) (oas.ReactionsListForReleaseRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, rel, err := s.reactedRelease(ctx, x, v, params.Owner, params.Repo, params.ReleaseID)
	if err != nil {
		return nil, err
	}
	items, link, err := s.reactionList(ctx, x, v, 0, prdomain.OnRelease, rel.ID,
		reactionsParams{params.Content.Value, params.PerPage.Value, params.Page.Value},
		fmt.Sprintf("/repositories/%d/releases/%d/reactions", r.ID, rel.ID))
	if err != nil {
		return nil, err
	}
	return &oas.ReactionsListForReleaseOKHeaders{Link: link, Response: items}, nil
}

// releaseForReaction is the release a reaction write names, after the write
// gate and the repository's checks.
func (s *service) releaseForReaction(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string, id int) (orgproj.Repo, prproj.Release, error) {
	if err := s.writeGate(x, v); err != nil {
		return orgproj.Repo{}, prproj.Release{}, err
	}
	r, rel, err := s.reactedRelease(ctx, x, v, owner, repo, id)
	if err != nil {
		return r, rel, err
	}
	if r.Archived {
		return r, rel, x.fail(http.StatusForbidden, msgArchived)
	}
	return r, rel, s.notBlocked(ctx, x, v, r)
}

// ReactionsCreateForRelease is POST /repos/{owner}/{repo}/releases/{release_id}/reactions:
// anyone signed in who reads the repository. 201 with the reaction, or 200
// with the one the viewer has already (documented: "A response with a Status:
// 200 OK means that you already added the reaction type to this release").
func (s *service) ReactionsCreateForRelease(ctx context.Context, req *oas.ReactionsCreateForReleaseReq, params oas.ReactionsCreateForReleaseParams) (oas.ReactionsCreateForReleaseRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, rel, err := s.releaseForReaction(ctx, x, v, params.Owner, params.Repo, params.ReleaseID)
	if err != nil {
		return nil, err
	}
	content := prdomain.Content(req.Content)
	have, err := s.pulls.Reactions(ctx, v, 0, prdomain.OnRelease, rel.ID, prproj.ReactionQuery{Content: content, Page: childPage()})
	if err != nil {
		return nil, fmt.Errorf("reactions: %w", err)
	}
	for _, rc := range have.Items {
		if strings.EqualFold(rc.User.Login, string(v)) {
			out, err := x.reactionRead(rc)
			return (*oas.ReactionsCreateForReleaseOK)(&out), err
		}
	}
	ev, err := s.commandEvent(x, v, prdomain.ReleaseReactionAdded{Repo: r.FullName(), Release: rel.ID, Content: content},
		refusals{notAllowed: x.notFound, reference: x.notFound, invalid: x.unrecorded("a reaction to a release that it refuses")})
	if err != nil {
		return nil, err
	}
	rc, err := s.pulls.ReactionByID(ctx, v, ev.Seq)
	if err != nil {
		return nil, fmt.Errorf("the written reaction: %w", err)
	}
	out, err := x.reactionRead(rc)
	return (*oas.ReactionsCreateForReleaseCreated)(&out), err
}

// ReactionsDeleteForRelease is DELETE
// /repos/{owner}/{repo}/releases/{release_id}/reactions/{reaction_id}: by the
// reaction's own user, 204; another's is 403 and one that is gone, or is on
// something else, 404 (believed: an issue's answers, which are captured).
func (s *service) ReactionsDeleteForRelease(ctx context.Context, params oas.ReactionsDeleteForReleaseParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, rel, err := s.releaseForReaction(ctx, x, v, params.Owner, params.Repo, params.ReleaseID)
	if err != nil {
		return err
	}
	rc, err := s.pulls.ReactionByID(ctx, v, int64(params.ReactionID))
	if errors.Is(err, prproj.ErrNotFound) || (err == nil && (rc.Subject != prdomain.OnRelease || rc.SubjectID != rel.ID)) {
		return x.notFound()
	}
	if err != nil {
		return fmt.Errorf("reaction: %w", err)
	}
	if !strings.EqualFold(rc.User.Login, string(v)) {
		return x.needRepoAdmin()
	}
	return s.command(x, v, prdomain.ReleaseReactionRemoved{Repo: r.FullName(), Release: rel.ID, Content: rc.Content},
		refusals{notAllowed: x.needRepoAdmin, reference: x.notFound})
}
