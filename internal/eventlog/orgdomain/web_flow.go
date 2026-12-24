package orgdomain

// GitHub's web-flow account commits what GitHub makes itself: a repository's
// initial commit, a merge, createCommitOnBranch's commit. It is a user on
// GitHub, in no world's events, and does nothing but commit: no event has it as
// its actor, and nobody can take its login. Its login, ID and address are
// captured (new-repos 019, merge-ok 030, git-rest 303).
const (
	WebFlow            = "web-flow"
	WebFlowID    int64 = 19864447
	WebFlowEmail       = "noreply@github.com"
)

// IsWebFlow reports whether login is GitHub's web-flow account's.
func IsWebFlow(login string) bool { return fold(login) == WebFlow }
