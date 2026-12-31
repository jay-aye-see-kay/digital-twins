package prdb

import (
	"regexp"
	"strings"
)

// coAuthorTrailer is a Co-authored-by trailer: the key in any case, then a
// name and an email in angle brackets.
var coAuthorTrailer = regexp.MustCompile(`(?i)^co-authored-by:\s*(.*?)\s*<([^<>\s]+)>\s*$`)

// coAuthors are the people a commit message's Co-authored-by trailers name,
// GraphQL's Commit.authors after the git author. Believed, from GitHub's docs
// ("Creating a commit with multiple authors"), not captured:
//
//   - trailers are git's: lines of the message's last paragraph, so a
//     message of one paragraph has none, and a line that isn't a trailer
//     there is skipped;
//   - each person is named once, by email in any case, and the author is
//     never named again;
//   - a co-author is dated as the author (Commit.authors' GitActor.date).
func coAuthors(message string, author GitIdentity) []GitIdentity {
	message = strings.TrimRight(message, "\n")
	i := strings.LastIndex(message, "\n\n")
	if i < 0 {
		return nil
	}
	seen := map[string]bool{strings.ToLower(author.Email): true}
	var out []GitIdentity
	for line := range strings.SplitSeq(message[i+2:], "\n") {
		m := coAuthorTrailer.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil || seen[strings.ToLower(m[2])] {
			continue
		}
		seen[strings.ToLower(m[2])] = true
		out = append(out, GitIdentity{Name: m[1], Email: m[2], At: author.At})
	}
	return out
}
