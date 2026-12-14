package orgproj

import (
	"context"
	"database/sql"
	"fmt"
	"maps"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// bump is one row an event moves updated_at on: the table, its lookup column
// and the value to look for.
type bump struct {
	table  table
	column column
	value  any
}

// table and column name the tables and lookup columns a bump can use. They
// are typed constants, never taken from an event, so they are safe in the
// statement.
type (
	table  string
	column string
)

// bumpsNothing is the Bumps of a rule that moves no updated_at.
const bumpsNothing = "nothing"

const (
	tblActors        table = "actors"
	tblRepos         table = "repos"
	tblInstallations table = "installations"
	tblApps          table = "apps"

	loginKey    column = "login_key"
	fullNameKey column = "full_name_key"
	idColumn    column = "id"
	slugKey     column = "slug_key"
)

// rule is a bump rule and the rows it names. rows is nil for a rule that
// bumps nothing.
type rule struct {
	projection.BumpRule
	rows func(ctx context.Context, tx *sql.Tx, p eventlog.Payload) ([]bump, error)
}

// bumpRules is the one table from event type to the rows whose updated_at it
// moves (card 013). Every organisation-domain event type has a row, so a new
// event type can't forget its rule (TestEveryEventTypeHasABumpRule). Creating
// a row sets its updated_at to created_at without a bump, so creations bump
// nothing here.
//
// Everything is believed, from docs/domain.md: the captures of 2026-11-29
// were about pull requests, and the organisation's own questions (4 and 8:
// what a push, a membership or a repository change bumps) are open.
func bumpRules() map[eventlog.Type]rule {
	rules := orgBumpRules()
	maps.Copy(rules, appBumpRules())
	maps.Copy(rules, teamBumpRules())
	maps.Copy(rules, socialBumpRules())
	maps.Copy(rules, profileBumpRules())
	maps.Copy(rules, starBumpRules())
	maps.Copy(rules, issueTypeBumpRules())
	return rules
}

func appBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		orgdomain.TypeAppRegistered: none("creation sets it"),
		orgdomain.TypeAppInstalled:  none("creation sets it"),
		orgdomain.TypeAppInstallationChanged: {
			Bumps: "the installation", Status: projection.Believed, Source: "domain.md Apps: the installation's own updated_at",
			rows: installationBump,
		},
		orgdomain.TypeAppUninstalled: none("the installation is gone"),
		// Captured: the lab App's updated_at is when its permissions last
		// changed (org-apps 002), after its created_at.
		orgdomain.TypeAppPermissionsChanged: {
			Bumps: "the App", Status: projection.Captured, Source: "org-apps",
			rows: func(_ context.Context, _ *sql.Tx, p eventlog.Payload) ([]bump, error) {
				c, ok := p.(orgdomain.AppPermissionsChanged)
				if !ok {
					return nil, fmt.Errorf("%w: %T", ErrPayload, p)
				}
				return []bump{{tblApps, slugKey, key(c.App)}}, nil
			},
		},
	}
}

func orgBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		orgdomain.TypeUserCreated: none("creation sets it"),
		orgdomain.TypeUserProfileChanged: on("the user", "domain.md Actor",
			func(p orgdomain.UserProfileChanged) bump { return actorBump(p.Login) }),
		orgdomain.TypeUserTwoFactorSet: none("security settings, not the profile (believed)"),
		orgdomain.TypeUserFlagged:      none("GitHub's decision about the account, not its profile (believed)"),
		orgdomain.TypeUserEmailSet:     none("the addresses are the account's settings, not its profile (believed)"),
		orgdomain.TypeOrgCreated:       none("creation sets it"),
		orgdomain.TypeOrgProfileChanged: on("the organisation", "domain.md Organisation: profile changed",
			func(p orgdomain.OrgProfileChanged) bump { return actorBump(p.Org) }),
		orgdomain.TypeOrgSettingChanged: on("the organisation", "domain.md Organisation: setting changed",
			func(p orgdomain.OrgSettingChanged) bump { return actorBump(p.Org) }),
		orgdomain.TypeOrgPlanSet: none("billing, not the profile; the harness sets it"),

		orgdomain.TypeMemberInvited:                        none("open: domain.md question 8"),
		orgdomain.TypeInvitationAccepted:                   none("open: domain.md question 8"),
		orgdomain.TypeMemberRoleChanged:                    none("open: domain.md question 8"),
		orgdomain.TypeMembershipPublicised:                 none("open: domain.md question 8"),
		orgdomain.TypeMembershipConcealed:                  none("open: domain.md question 8"),
		orgdomain.TypeMemberRemoved:                        none("open: domain.md question 8"),
		orgdomain.TypeOrgInvitationCancelled:               none("open: domain.md question 8"),
		orgdomain.TypeMemberConvertedToOutsideCollaborator: none("open: domain.md question 8"),
		orgdomain.TypeOutsideCollaboratorRemoved:           none("open: domain.md question 8; a collaborator's removal bumps nothing"),
		orgdomain.TypeInvitationLimitsSet:                  none("the harness's setting, not GitHub's"),

		orgdomain.TypeRepoCreated:   none("creation sets it; whether it bumps the owner is open (domain.md question 8)"),
		orgdomain.TypeRepoForked:    none("creation sets it"),
		orgdomain.TypeRepoGenerated: none("creation sets it"),
		orgdomain.TypeRepoDeleted:   none("the repository is gone; whether it bumps the owner is open (domain.md question 8)"),
		orgdomain.TypeRepoSettingsChanged: on("the repository", "domain.md Repository: settings changed",
			func(p orgdomain.RepoSettingsChanged) bump { return repoBump(p.Repo) }),
		// A guess: visibility and archiving are settings in GitHub's UI.
		orgdomain.TypeRepoVisibilityChanged: on("the repository", "domain.md Repository (a setting in GitHub's UI)",
			func(p orgdomain.RepoVisibilityChanged) bump { return repoBump(p.Repo) }),
		orgdomain.TypeRepoArchived: on("the repository", "domain.md Repository (a setting in GitHub's UI)",
			func(p orgdomain.RepoArchived) bump { return repoBump(p.Repo) }),
		orgdomain.TypeRepoUnarchived: on("the repository", "domain.md Repository (a setting in GitHub's UI)",
			func(p orgdomain.RepoUnarchived) bump { return repoBump(p.Repo) }),
		// A guess, like the settings: topics are edited beside the
		// description in GitHub's UI.
		orgdomain.TypeRepoTopicsReplaced: on("the repository", "domain.md Repository (topics, beside the description in GitHub's UI)",
			func(p orgdomain.RepoTopicsReplaced) bump { return repoBump(p.Repo) }),
		orgdomain.TypeCollaboratorAdded:             none("open: domain.md question 8"),
		orgdomain.TypeCollaboratorPermissionChanged: none("open: domain.md question 8"),
		orgdomain.TypeCollaboratorRemoved:           none("open: domain.md question 8; the star it takes back bumps nothing either"),
		// Captured (org-reads): neither the repository's nor the organisation's
		// updated_at moved through charlie's invitation and acceptance.
		orgdomain.TypeCollaboratorInvited:            {Bumps: bumpsNothing, Status: projection.Captured, Source: "org-reads"},
		orgdomain.TypeCollaboratorInvitationAccepted: {Bumps: bumpsNothing, Status: projection.Captured, Source: "org-reads"},
		orgdomain.TypeCollaboratorInvitationRemoved:  none("open: domain.md question 8"),
		orgdomain.TypeCollaboratorInvitationChanged:  none("open: domain.md question 8"),
		orgdomain.TypeCollaboratorInvitationDeclined: none("open: domain.md question 8"),

		orgdomain.TypeTokenIssued:   none("a credential, not something GitHub shows"),
		orgdomain.TypeUserBlocked:   none("a block is the blocker's settings, not a profile; what it takes bumps nothing either (card 078)"),
		orgdomain.TypeUserUnblocked: none("a block is the blocker's settings, not a profile (card 078)"),
		orgdomain.TypeTokenRevoked:  none("a credential, not something GitHub shows"),
	}
}

// starBumpRules are card 069's. A star moves the repository's updated_at,
// and so does watching it (captured: org-writes repo-2, cap-writes'
// updated_at a second after alpha starred it, 080 to 083, and a second
// after alpha watched it, 073 to 076). Believed: unstarring and every other
// subscription change do too, as the counts are the repository's own.
func starBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		orgdomain.TypeRepoStarred: on("the repository", "org-writes repo-2 080 to 083",
			func(p orgdomain.RepoStarred) bump { return repoBump(p.Repo) }),
		orgdomain.TypeRepoUnstarred: on("the repository", "domain.md Stars and watching (believed)",
			func(p orgdomain.RepoUnstarred) bump { return repoBump(p.Repo) }),
		orgdomain.TypeRepoSubscriptionSet: on("the repository", "org-writes repo-2 073 to 076",
			func(p orgdomain.RepoSubscriptionSet) bump { return repoBump(p.Repo) }),
	}
}

// installationBump is AppInstallationChanged's row: the installation's own.
func installationBump(ctx context.Context, tx *sql.Tx, p eventlog.Payload) ([]bump, error) {
	c, ok := p.(orgdomain.AppInstallationChanged)
	if !ok {
		return nil, fmt.Errorf("%w: %T", ErrPayload, p)
	}
	id, err := findInstallation(ctx, tx, c.App, c.Org)
	if err != nil {
		return nil, err
	}
	return []bump{{tblInstallations, idColumn, id}}, nil
}

// none is a rule that bumps nothing, believed for the reason given.
func none(why string) rule {
	return rule{Bumps: bumpsNothing, Status: projection.Believed, Source: why}
}

// on is a believed rule that bumps the one row f names.
func on[P eventlog.Payload](bumps, source string, f func(P) bump) rule {
	return rule{
		Bumps: bumps, Status: projection.Believed, Source: source,
		rows: func(_ context.Context, _ *sql.Tx, p eventlog.Payload) ([]bump, error) {
			typed, ok := p.(P)
			if !ok {
				return nil, fmt.Errorf("%w: %T", ErrPayload, p)
			}
			return []bump{f(typed)}, nil
		},
	}
}

// BumpRules returns the module's table, for the tests that observe each rule
// through the APIs.
func BumpRules() map[eventlog.Type]projection.BumpRule {
	rules := bumpRules()
	out := make(map[eventlog.Type]projection.BumpRule, len(rules))
	for t, r := range rules {
		out[t] = r.BumpRule
	}
	return out
}

func actorBump(login string) bump   { return bump{tblActors, loginKey, key(login)} }
func repoBump(fullName string) bump { return bump{tblRepos, fullNameKey, key(fullName)} }

// runBumps returns the updated_at system: it sets updated_at to the event's
// time on every row the event's rule in the table names. The log keeps timestamps from decreasing as the sequence rises, so
// updated_at never goes backwards; nor does a bump move it back from a later
// time a creation set (a repository's updated_at is orgdomain.SetupTime after
// its created_at, and a settings change in that window leaves it).
func runBumps(table map[eventlog.Type]rule) func(context.Context, *sql.Tx, eventlog.Event) error {
	return func(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
		r, ok := table[ev.Type()]
		if !ok || r.rows == nil {
			return nil // another module's event, or one that bumps nothing
		}
		rows, err := r.rows(ctx, tx, ev.Payload)
		if err != nil {
			return err
		}
		return applyBumps(ctx, tx, ev, rows)
	}
}

// applyBumps runs the bumps a rule named.
func applyBumps(ctx context.Context, tx *sql.Tx, ev eventlog.Event, rows []bump) error {
	for _, b := range rows {
		query := "UPDATE " + string(b.table) + " SET updated_at = MAX(updated_at, ?) WHERE " + string(b.column) + " = ?"
		if err := exec(ctx, tx, query, ts(ev), b.value); err != nil {
			return err
		}
	}
	return nil
}

// issueTypeBumpRules: card 090's. An organisation's issue types are rows of
// their own (believed: nothing captured read the organisation after one).
func issueTypeBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		orgdomain.TypeIssueTypeCreated: none("an issue type has its own updated_at, not the organisation's (card 090)"),
		orgdomain.TypeIssueTypeUpdated: none("an issue type has its own updated_at (card 090)"),
		orgdomain.TypeIssueTypeDeleted: none("an issue type is not the organisation's profile (card 090)"),
	}
}
