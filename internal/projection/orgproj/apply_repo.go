package orgproj

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
)

// repoFeature is repositories and who is given access to them.
func repoFeature() feature {
	return feature{
		Name:   "repositories",
		Tables: repoTables(),
		Handlers: map[eventlog.Type]handler{
			orgdomain.TypeWorkflowRunsDismissed: handle(func(context.Context, projection.Tx, eventlog.Event, orgdomain.WorkflowRunsDismissed) error {
				return nil // as the next
			}),
			orgdomain.TypeWorkflowRunsSet: handle(func(context.Context, projection.Tx, eventlog.Event, orgdomain.WorkflowRunsSet) error {
				return nil // the domain's alone: no table holds it
			}),
			orgdomain.TypeRepoCreated:                   handle(applyRepoCreated),
			orgdomain.TypeRepoForked:                    handle(applyRepoForked),
			orgdomain.TypeRepoGenerated:                 handle(applyRepoGenerated),
			orgdomain.TypeRepoDeleted:                   handle(applyRepoDeleted),
			orgdomain.TypeRepoSettingsChanged:           handle(applyRepoSettingsChanged),
			orgdomain.TypeRepoVisibilityChanged:         handle(applyRepoVisibilityChanged),
			orgdomain.TypeRepoArchived:                  handle(applyRepoArchived),
			orgdomain.TypeRepoUnarchived:                handle(applyRepoUnarchived),
			orgdomain.TypeCollaboratorAdded:             handle(applyCollaboratorAdded),
			orgdomain.TypeCollaboratorPermissionChanged: handle(applyCollaboratorPermissionChanged),
			orgdomain.TypeCollaboratorRemoved:           handle(applyCollaboratorRemoved),
		},
		Bumps: repoBumpRules(),
	}
}

func repoBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		orgdomain.TypeWorkflowRunsSet:       none("the harness's setting, not GitHub's"),
		orgdomain.TypeWorkflowRunsDismissed: none("the harness's word, not GitHub's"),
		orgdomain.TypeRepoCreated:           none("creation sets it; whether it bumps the owner is open (domain.md question 8)"),
		orgdomain.TypeRepoForked:            none("creation sets it"),
		orgdomain.TypeRepoGenerated:         none("creation sets it"),
		orgdomain.TypeRepoDeleted:           none("the repository is gone; whether it bumps the owner is open (domain.md question 8)"),
		orgdomain.TypeRepoSettingsChanged: on("the repository", "domain.md Repository: settings changed",
			func(p orgdomain.RepoSettingsChanged) bump { return repoBump(p.Repo) }),
		// A guess: visibility and archiving are settings in GitHub's UI.
		orgdomain.TypeRepoVisibilityChanged: on("the repository", "domain.md Repository (a setting in GitHub's UI)",
			func(p orgdomain.RepoVisibilityChanged) bump { return repoBump(p.Repo) }),
		orgdomain.TypeRepoArchived: on("the repository", "domain.md Repository (a setting in GitHub's UI)",
			func(p orgdomain.RepoArchived) bump { return repoBump(p.Repo) }),
		orgdomain.TypeRepoUnarchived: on("the repository", "domain.md Repository (a setting in GitHub's UI)",
			func(p orgdomain.RepoUnarchived) bump { return repoBump(p.Repo) }),
		orgdomain.TypeCollaboratorAdded:             none("open: domain.md question 8"),
		orgdomain.TypeCollaboratorPermissionChanged: none("open: domain.md question 8"),
		orgdomain.TypeCollaboratorRemoved:           none("open: domain.md question 8; the star it takes back bumps nothing either"),
	}
}

const (
	ownerID = `(SELECT id FROM actors WHERE login_key = ? AND kind IN ('User', 'Organization'))`
	repoID  = `(SELECT id FROM repos WHERE full_name_key = ?)`
)

// applyRepoCreated: a repository starts empty unless AutoInit stands in for
// the initial commit. Either way GitHub finishes creating it
// repo_setup_delay after created_at (set_up_at), and its updated_at and
// pushed_at are that moment, with no push for an empty one (captured:
// docs/domain.md "Repository"), once a read's clock reaches it; created_at
// until then (repoUpdatedAt). Its default branch is
// orgdomain.Domain.NewRepoBranch's rule in SQL: the one the event names, else its organisation's
// default_repository_branch, else orgdomain.DefaultBranchName. Its settings
// start as orgdomain.DefaultRepoSettings with the event's asked-for changes
// (card 073), and it is the root of its own fork network.
//
// The features start as asked, GitHub's defaults where nothing was, except
// that a repository that can't have a wiki (noWiki) starts without one.
func applyRepoCreated(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.RepoCreated) error {
	delays, err := consistproj.Load(ctx, tx)
	if err != nil {
		return fmt.Errorf("repository set-up: %w", err)
	}
	setUp := projection.FormatTime(ev.At.Add(time.Duration(delays.RepoSetupDelay) * time.Second))
	st := orgdomain.DefaultRepoSettings()
	p.Change(&st)
	settings, err := settingsJSON(st)
	if err != nil {
		return err
	}
	if err := execOne(ctx, tx, `INSERT INTO repos (id, owner_id, name, full_name_key, visibility, description, homepage,
			default_branch, is_empty, is_template, has_issues, has_projects, has_discussions, has_wiki,
			settings, network_id, created_at, updated_at, pushed_at, set_up_at)
		VALUES (?, `+ownerID+`, ?, ?, ?, ?, ?,
			COALESCE(NULLIF(?, ''), (SELECT json_extract(settings, '$.default_repository_branch') FROM orgs WHERE actor_id = `+ownerID+`), ?),
			?, ?, ?, ?, ?, ?,
			?, ?, ?, ?, ?, ?)`,
		ev.Seq, key(p.Owner), p.Name, key(p.Owner+"/"+p.Name), string(p.Visibility), null(p.Description), null(p.Homepage),
		p.DefaultBranch, key(p.Owner), orgdomain.DefaultBranchName,
		b2i(!p.AutoInit), b2i(p.IsTemplate), b2i(boolOr(p.HasIssues, true)), b2i(boolOr(p.HasProjects, true)),
		b2i(boolOr(p.HasDiscussions, false)), b2i(boolOr(p.HasWiki, true)),
		settings, ev.Seq, ts(ev), ts(ev), ts(ev), setUp); err != nil {
		return err
	}
	if err := exec(ctx, tx, `UPDATE repos AS r SET has_wiki = 0 WHERE r.id = ? AND `+noWiki, ev.Seq); err != nil {
		return err
	}
	return grantCreator(ctx, tx, ev, p)
}

// grantCreator is orgdomain's rule for who created a repository: a member
// of the owning organisation who isn't an owner gets orgdomain.CreatorGrant
// directly. In a user's account, or for an owner, it inserts nothing.
func grantCreator(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.RepoCreated) error {
	return exec(ctx, tx, `INSERT INTO collaborations (repo_id, user_id, permission)
		SELECT ?, u.id, ? FROM actors u JOIN orgs o ON o.actor_id = `+ownerID+`
		WHERE u.login_key = ? AND u.kind = 'User' AND NOT EXISTS (SELECT 1 FROM memberships m
			WHERE m.org_id = o.actor_id AND m.user_id = u.id AND m.state = 'active' AND m.role = ?)`,
		ev.Seq, string(orgdomain.CreatorGrant), key(p.Owner), key(ev.Actor), string(orgdomain.RoleAdmin))
}

// boolOr is *p, or def when p is nil.
func boolOr(p *bool, def bool) bool {
	if p == nil {
		return def
	}
	return *p
}

// settingsJSON is settings as the settings columns hold them.
func settingsJSON(settings any) (string, error) {
	b, err := json.Marshal(settings)
	if err != nil {
		return "", fmt.Errorf("%w: settings: %w", projection.ErrDatabase, err)
	}
	return string(b), nil
}

func applyRepoSettingsChanged(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.RepoSettingsChanged) error {
	setDesc, desc := optStr(p.Description)
	// A homepage sent as "" is kept as "", not cleared to null (captured:
	// org-writes repo-2 098, cap-writes' PATCH answered "").
	setHome, home := opt(p.Homepage)
	setBranch, branch := opt(p.DefaultBranch)
	setIssues, issues := optBool(p.HasIssues)
	setWiki, wiki := optBool(p.HasWiki)
	setProjects, projects := optBool(p.HasProjects)
	setDisc, disc := optBool(p.HasDiscussions)
	setPRs, prs := optBool(p.HasPullRequests)
	setTmpl, tmpl := optBool(p.IsTemplate)
	if err := execOne(ctx, tx, `UPDATE repos SET
			description = CASE WHEN ? THEN ? ELSE description END,
			homepage = CASE WHEN ? THEN ? ELSE homepage END,
			default_branch = CASE WHEN ? THEN ? ELSE default_branch END,
			has_issues = CASE WHEN ? THEN ? ELSE has_issues END,
			has_wiki = CASE WHEN ? THEN ? ELSE has_wiki END,
			has_projects = CASE WHEN ? THEN ? ELSE has_projects END,
			has_discussions = CASE WHEN ? THEN ? ELSE has_discussions END,
			has_pull_requests = CASE WHEN ? THEN ? ELSE has_pull_requests END,
			is_template = CASE WHEN ? THEN ? ELSE is_template END
		WHERE full_name_key = ?`,
		setDesc, desc, setHome, home, setBranch, branch, setIssues, issues, setWiki, wiki,
		setProjects, projects, setDisc, disc, setPRs, prs, setTmpl, tmpl, key(p.Repo)); err != nil {
		return err
	}
	return changeJSON(ctx, tx, `repos`, `full_name_key = ?`, key(p.Repo), p.Change)
}

func applyRepoVisibilityChanged(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.RepoVisibilityChanged) error {
	if p.Visibility == orgdomain.Private {
		if err := eraseStars(ctx, tx, p.Repo); err != nil {
			return err
		}
	}
	return execOne(ctx, tx, `UPDATE repos SET visibility = ? WHERE full_name_key = ?`, string(p.Visibility), key(p.Repo))
}

// applyRepoArchived records when, GraphQL's archivedAt (believed: the time
// of the archiving, and null again once unarchived, from the field's
// description; not recorded).
func applyRepoArchived(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.RepoArchived) error {
	return execOne(ctx, tx, `UPDATE repos SET archived = 1, archived_at = ? WHERE full_name_key = ?`,
		projection.FormatTime(ev.At), key(p.Repo))
}

func applyRepoUnarchived(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.RepoUnarchived) error {
	return execOne(ctx, tx, `UPDATE repos SET archived = 0, archived_at = NULL WHERE full_name_key = ?`, key(p.Repo))
}

// applyRepoForked copies what a fork starts with from its source: visibility
// (believed, as in orgdomain), description, default branch, and whether it has
// content and when it was last pushed (captured 2026-12-02, forks: a fork
// carries its source's commits, so its pushed_at is the source's). Its
// updated_at is its created_at, with no set-up time, and it has issues off
// (captured: has_issues false, and updated_at equal to created_at).
//
// A fork joins its source's fork network, and starts with
// orgdomain.DefaultRepoSettings, as the domain's index does (believed: no
// lab fork changed a setting of its source first).
func applyRepoForked(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.RepoForked) error {
	settings, err := settingsJSON(orgdomain.DefaultRepoSettings())
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO repos (id, owner_id, name, full_name_key, visibility, description,
			default_branch, is_empty, fork, parent_id, has_issues, settings, network_id, created_at, updated_at, pushed_at)
		SELECT ?, `+ownerID+`, ?, ?, visibility, description, default_branch, is_empty, 1, id, 0, ?, network_id, ?, ?,
			CASE WHEN set_up_at <= ? THEN max(pushed_at, set_up_at) ELSE pushed_at END
		FROM repos WHERE full_name_key = ?`,
		ev.Seq, key(p.Owner), p.Name, key(p.Owner+"/"+p.Name), settings, ts(ev), ts(ev), ts(ev), key(p.Source))
}

// applyRepoGenerated makes a repository from a template (orgdomain's
// RepoGenerated): a new repository, in its own network, with GitHub's
// default settings and features, the template's default branch, and
// content if the template has any, pushed when it was made. It isn't a
// template itself (believed: GitHub's docs).
func applyRepoGenerated(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.RepoGenerated) error {
	settings, err := settingsJSON(orgdomain.DefaultRepoSettings())
	if err != nil {
		return err
	}
	if err := execOne(ctx, tx, `INSERT INTO repos (id, owner_id, name, full_name_key, visibility, description,
			default_branch, is_empty, settings, network_id, created_at, updated_at, pushed_at)
		SELECT ?, `+ownerID+`, ?, ?, ?, ?, default_branch, is_empty, ?, ?, ?, ?, CASE WHEN is_empty THEN NULL ELSE ? END
		FROM repos WHERE full_name_key = ?`,
		ev.Seq, key(p.Owner), p.Name, key(p.Owner+"/"+p.Name), string(p.Visibility), null(p.Description),
		settings, ev.Seq, ts(ev), ts(ev), ts(ev), key(p.Template)); err != nil {
		return err
	}
	if err := exec(ctx, tx, `UPDATE repos AS r SET has_wiki = 0 WHERE r.id = ? AND `+noWiki, ev.Seq); err != nil {
		return err
	}
	return exec(ctx, tx, `INSERT INTO collaborations (repo_id, user_id, permission)
		SELECT ?, u.id, ? FROM actors u JOIN orgs o ON o.actor_id = `+ownerID+`
		WHERE u.login_key = ? AND u.kind = 'User' AND NOT EXISTS (SELECT 1 FROM memberships m
			WHERE m.org_id = o.actor_id AND m.user_id = u.id AND m.state = 'active' AND m.role = ?)`,
		ev.Seq, string(orgdomain.CreatorGrant), key(p.Owner), key(ev.Actor), string(orgdomain.RoleAdmin))
}

// applyRepoDeleted deletes the repository's row. Every row that belongs to
// it, in this module and the others (collaborations, permissions, pull
// requests, labels, commits), references it ON DELETE CASCADE, so it goes too:
// a table that references repos must say so, or the delete fails the tick.
func applyRepoDeleted(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.RepoDeleted) error {
	return execOne(ctx, tx, `DELETE FROM repos WHERE full_name_key = ?`, key(p.Repo))
}

func applyCollaboratorAdded(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.CollaboratorAdded) error {
	return execOne(ctx, tx, `INSERT INTO collaborations (repo_id, user_id, permission) VALUES (`+repoID+`, `+userID+`, ?)`,
		key(p.Repo), key(p.User), string(p.Permission))
}

func applyCollaboratorPermissionChanged(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.CollaboratorPermissionChanged) error {
	return execOne(ctx, tx, `UPDATE collaborations SET permission = ? WHERE repo_id = `+repoID+` AND user_id = `+userID,
		string(p.Permission), key(p.Repo), key(p.User))
}

// applyCollaboratorRemoved removes the grant, cancels the invitations to the
// repository the collaborator sent and takes back their star on it
// (orgdomain.CollaboratorRemoved).
func applyCollaboratorRemoved(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.CollaboratorRemoved) error {
	if err := execOne(ctx, tx, `DELETE FROM collaborations WHERE repo_id = `+repoID+` AND user_id = `+userID,
		key(p.Repo), key(p.User)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM repo_invitations WHERE repo_id = `+repoID+` AND inviter_id = `+userID,
		key(p.Repo), key(p.User)); err != nil {
		return fmt.Errorf("%w: cancel %s's invitations to %s: %w", projection.ErrDatabase, p.User, p.Repo, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM stars WHERE repo_id = `+repoID+` AND user_id = `+userID,
		key(p.Repo), key(p.User)); err != nil {
		return fmt.Errorf("%w: unstar %s for %s: %w", projection.ErrDatabase, p.Repo, p.User, err)
	}
	return nil
}

// RecordPush is what a push does to a repository's own row: it is no longer
// empty, and it was pushed at the given time. The pull request module calls it
// from the apply of commits_pushed (and of a merge, which moves a branch), so
// the rule stays beside the schema (docs/projection.md "Who owns
// repos.pushed_at and is_empty"). Whether a push also bumps updated_at is open
// (question 4 in docs/domain.md) and would be a bump rule.
func RecordPush(ctx context.Context, tx projection.Tx, repoID int64, at time.Time) error {
	return execOne(ctx, tx, `UPDATE repos SET is_empty = 0, pushed_at = ? WHERE id = ?`, projection.FormatTime(at), repoID)
}

// RecordBranchDeleted is what deleting a branch does to a repository's own
// row: GitHub's pushed_at moves to it, as for a push (captured 2026-12-02:
// branches deleted through the git refs API, read by pr-orders). The pull
// request module calls it from the apply of head_ref_deleted.
func RecordBranchDeleted(ctx context.Context, tx projection.Tx, repoID int64, at time.Time) error {
	return execOne(ctx, tx, `UPDATE repos SET pushed_at = ? WHERE id = ?`, projection.FormatTime(at), repoID)
}
