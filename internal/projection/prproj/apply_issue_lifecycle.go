package prproj

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Card 091's causes: a closed issue's reason changed, and an issue's type.

// issueLifecycleFeature is card 091's: a closed issue's reason and an issue's
// type, both columns of issues.
func issueLifecycleFeature() feature {
	return feature{
		Name: "issue reason and type",
		Writes: map[eventlog.Type]projection.Write{
			prdomain.TypeIssueReasonChanged: projection.Checked(checkIssueReasonChanged, applyIssueReasonChanged),
			prdomain.TypeIssueTypeChanged:   projection.Checked(checkIssueTypeChanged, applyIssueTypeChanged),
		},
		Bumps: issueLifecycleBumpRules(),
	}
}

func issueLifecycleBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		prdomain.TypeIssueReasonChanged: issue("domain-issues.md updatedAt: issue_reason_changed (issues-rest 063)"),
		prdomain.TypeIssueTypeChanged:   issue("domain-issues.md updatedAt: issue_type_changed (issues-rest 259 and 263)"),
	}
}

// applyIssueReasonChanged changes a closed issue's state_reason (and
// duplicate_of), leaving closed_at and the closer (captured 2026-12-03,
// issues-rest 063).
func applyIssueReasonChanged(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.IssueReasonChanged) error {
	id, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	var dup any
	if p.DuplicateOf != 0 {
		dup = p.DuplicateOf
	}
	return execOne(ctx, tx, `UPDATE issues SET state_reason = ?, duplicate_of = ? WHERE id = ?`, string(p.Reason), dup, id)
}

func applyIssueTypeChanged(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.IssueTypeChanged) error {
	id, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	if p.Type == "" {
		return execOne(ctx, tx, `UPDATE issues SET type_id = NULL WHERE id = ?`, id)
	}
	return setIssueType(ctx, tx, id, p.Type)
}

// setIssueType gives the issue its repository owner's type of that name, in
// any case: orgproj's issue_types row (the domain checked it is there).
func setIssueType(ctx context.Context, tx projection.Tx, id int64, name string) error {
	return execOne(ctx, tx, `UPDATE issues SET type_id = (SELECT t.id FROM issue_types t JOIN repos r ON r.owner_id = t.org_id
		WHERE r.id = issues.repo_id AND t.name_key = ?) WHERE id = ?`, key(name), id)
}

// runIssueTypesCleared is the issue_types_cleared system: when an
// organisation's issue type is deleted (orgdomain's issue_type_deleted,
// applied by orgproj, which owns the row), the issues that had it have no
// type (believed: docs/domain-issues.md; GitHub's docs say deleting a type
// removes it from its issues). It doesn't bump them (believed: no capture
// reads an issue after its type is deleted). The event names the type by its
// database ID, since orgproj has already deleted the row when systems run.
func runIssueTypesCleared(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
	p, ok := ev.Payload.(orgdomain.IssueTypeDeleted)
	if !ok {
		return nil
	}
	return exec(ctx, tx, `UPDATE issues SET type_id = NULL WHERE type_id = ?`, p.ID)
}

// runCollaboratorUnassigned takes a removed collaborator off the assignees of
// the repository's issues and pull requests ("Unassigns the user from any
// issues", remove-collaborator's description; believed), and someone blocked
// off those of the blocker's repositories (orgdomain.UserBlocked). Whether that moves
// updated_at or shows in a timeline isn't said, so it does neither (open:
// docs/domain-issues.md#assignees-and-reactions).
func runCollaboratorUnassigned(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
	const unassign = `DELETE FROM issue_assignees WHERE user_id = (SELECT id FROM actors WHERE login_key = ?)
		AND issue_id IN (SELECT i.id FROM issues i JOIN repos r ON r.id = i.repo_id WHERE `
	switch p := ev.Payload.(type) {
	case orgdomain.CollaboratorRemoved:
		return exec(ctx, tx, unassign+`r.full_name_key = ?)`, key(p.User), key(p.Repo))
	case orgdomain.UserBlocked:
		return exec(ctx, tx, unassign+`r.owner_id = (SELECT id FROM actors WHERE login_key = ?))`, key(p.User), key(p.Blocker))
	}
	return nil
}
