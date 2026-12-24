package gitmodel

// NewTestCommit hashes a commit with any parents and tree, as finish does:
// the merge oracle builds histories whose merge commits no plan would make
// (a conflict resolved by hand).
func NewTestCommit(parents []string, files map[string]string, modes map[string]Mode, author, committer Signature, message string) *Commit {
	return finish(parents, files, modes, author, committer, message)
}
