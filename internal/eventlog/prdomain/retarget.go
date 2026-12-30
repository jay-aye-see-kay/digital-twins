package prdomain

// A retarget moves the open pull requests of a repository based on one
// branch onto another, as GitHub does when the branch goes away under them
// (card 133c: the head branch of a merged pull request deleted, onto that
// pull request's base; card 135 reuses it for a branch renamed). It is not a
// cause of its own: GitHub's rule, applied by the cause that removes the
// branch, and derived again by the projection (prproj's retargets), so a
// seed never has to model it. Each pull request moved is checked as a base
// change by its author would be (checkNewBase), and a move that fails it
// (GitHub's automatic_base_change_failed, whose effects aren't known) is
// refused as not modelled.

// retarget moves the open pull requests of rs based on from onto to.
func (rs *repoState) retarget(from, to string) {
	for _, pr := range rs.prs {
		if pr.state == Open && pr.base == from {
			pr.base = to
		}
	}
}
