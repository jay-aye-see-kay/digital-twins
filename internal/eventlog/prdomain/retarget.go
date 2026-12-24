package prdomain

import (
	"fmt"
	"maps"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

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

// checkRetarget checks that every open pull request of a.rs based on from
// can move onto to, refusing the cause (ErrRefUnmodelled) if one can't.
func (d *Domain) checkRetarget(a access, from, to string) error {
	for _, n := range slices.Sorted(maps.Keys(a.rs.prs)) {
		pr := a.rs.prs[n]
		if pr.state != Open || pr.base != from {
			continue
		}
		if err := pr.whileQueued("a new base"); err != nil {
			return err
		}
		edit := PREdited{Repo: a.rs.fullName, Number: n, Base: &to}
		err := d.checkNewBase(a, pr, edit)
		if err == nil && !pr.draft {
			err = d.checkRetargetOwners(a.rs, pr, to)
		}
		if err != nil {
			// The base change's own refusal says why; GitHub's answer
			// (automatic_base_change_failed) isn't modelled.
			return fmt.Errorf("%w: %w: #%d can't be retargeted from %q to %q (%s)", eventlog.ErrInvalid, ErrRefUnmodelled, n, from, to, err.Error())
		}
	}
	return nil
}

// retarget moves the open pull requests of rs based on from onto to.
func (rs *repoState) retarget(from, to string) {
	for _, pr := range rs.prs {
		if pr.state == Open && pr.base == from {
			pr.base = to
		}
	}
}

// checkRetargetOwners refuses a retarget that would bring in a code owner the
// pull request never asked: whether GitHub asks them, and who does, isn't known
// (B19).
func (d *Domain) checkRetargetOwners(rs *repoState, pr *pull, to string) error {
	head, _, ok := d.span(rs, pr)
	if !ok {
		return nil
	}
	owners, err := d.broughtOwners(rs, d.git(rs), pr, to, head)
	if err != nil {
		return err
	}
	if len(owners) > 0 {
		return unmodelledOwners("a retarget that brings in %q, a code owner #%d of %s didn't ask", owners[0].Name, pr.number, rs.fullName)
	}
	return nil
}
