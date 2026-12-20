package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// A pull request's diff and patch: GET /repos/{o}/{r}/pulls/{n} with the
// diff or patch media type (docs/rest-pull-requests.md#media-types), which
// `gh pr diff` reads. They are git's own text for the same range as the
// pull request's files and commits (gitmodel's Diff and FormatPatch).

// GitHub refuses a pull request's diff past 300 files: a 406 whose body
// tells the caller to list the files instead (tooManyFiles). It does not
// refuse one for its lines: the lab's diff-lines pull request, 17 files and
// 66,598 lines of diff, was served whole (card 042). Believed, card 136:
// the message, errors entry and documentation_url as gh users report them
// (cli/cli's "diff exceeded the maximum number of files" issues), the cut
// after 300 rather than at it (the message's "exceeded"), and the patch
// refused alike; not recorded, the largest lab pull request has 27 files.
const maxDiffFiles = 300

// tooManyFiles is GitHub's 406 for a diff or patch of more than maxDiffFiles
// files (believed, above).
func (x *exchange) tooManyFiles() error {
	x.problem = &problem{
		status:  http.StatusNotAcceptable,
		message: "Sorry, the diff exceeded the maximum number of files (300). Consider using 'List pull requests files' API or locally cloning the repository instead.",
		docs:    "https://docs.github.com/rest/pulls/pulls#list-pull-requests-files",
		entries: []*obj{newObj().set("resource", "PullRequest").set("field", "diff").set("code", "too_large")},
	}
	return ErrProblem
}

// pullText answers the pull request with its diff or patch, on the exchange
// for apiError to write.
func (s *service) pullText(ctx context.Context, x *exchange, v auth.Viewer, p prproj.Pull) error {
	g, err := s.pulls.PullGit(ctx, v, p.ID)
	if err != nil {
		return fmt.Errorf("pull request git: %w", err)
	}
	diff := g.Diff()
	if p.ChangedFiles > maxDiffFiles {
		return x.tooManyFiles()
	}
	body := diff
	if x.media == mediaPatch {
		body, err = g.Patch()
		if errors.Is(err, gitmodel.ErrBinaryPatch) {
			// Observed on cli/cli: GitHub's patch carries the file as a GIT
			// binary patch, deflated by its zlib.
			return x.notImplemented("the patch of a commit that changes a binary file")
		}
		if err != nil {
			return err //nolint:wrapcheck // PullGit.Patch wraps its errors
		}
	}
	// As GitHub sends it (observed on cli/cli's pull requests, 2026-12-02,
	// and the test org, card 042): the Accept's own media ranges, in UTF-8.
	x.text = &textBody{contentType: x.mediaType + "; charset=utf-8", body: body}
	return errTextBody
}
