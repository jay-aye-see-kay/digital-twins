// Package blocks is the one rule both APIs ask before a write to an issue or a pull
// request: whether somebody has blocked the person making it, so that the twin refuses it
// by name before anything is appended (docs/domain.md#blocks has GitHub's words, what each
// write answers and what isn't known). What GitHub answers no capture shows.
//
// The repository's owner, an organisation or a user, is asked about every write but the
// deletion of what is one's own. The author of the issue or pull request is asked about a
// comment on it (a review, a review comment and a reply are comments: our reading) and an
// edit of its title, body or base, and a comment's author about a reaction to it, whoever
// owns the repository. A handler asks where the write would otherwise be taken, so that
// what a role is missing for is refused as it is to anyone, and only of what the viewer has
// been found to see.
//
// Opening an issue asks the domain (prdomain.IssueOpened), which a seed asks too. A seed or
// the control plane may tell every other write of somebody blocked.
package blocks

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// An Author is whose block a write asks about besides the repository's owner's. The zero
// value is nobody's.
type Author struct {
	id int64
	of string
}

// Pull is the author of the pull request a write comments on or edits.
func Pull(p prproj.Pull) Author { return Author{p.Author.ID, "the pull request's author"} }

// Issue is the author of the issue, a pull request's too, a write comments on or edits.
func Issue(is prproj.Issue) Author {
	if is.IsPull() {
		return Author{is.Author.ID, "the pull request's author"}
	}
	return Author{is.Author.ID, "the issue's author"}
}

// Comment is the author of the comment, on an issue or a line, a write reacts to.
func Comment(a orgproj.Account) Author { return Author{a.ID, "the comment's author"} }

// Review is the author of the review a write reacts to.
func Review(rv prproj.Review) Author { return Author{rv.Author.ID, "the review's author"} }

// Refused says who the write is by, "a viewer blocked by the repository owner", if owner or
// author has blocked v, and "" if neither has. Each API answers it not implemented.
func Refused(ctx context.Context, reader *orgproj.Reader, v orgproj.Viewer, owner orgproj.Actor, author Author) (string, error) {
	for _, by := range []Author{{owner.ID, "the repository owner"}, author} {
		if by.of == "" {
			continue
		}
		blocked, err := reader.IsBlocked(ctx, by.id, string(v))
		if err != nil {
			return "", fmt.Errorf("blocked by %s: %w", by.of, err)
		}
		if blocked {
			return "a viewer blocked by " + by.of, nil
		}
	}
	return "", nil
}
