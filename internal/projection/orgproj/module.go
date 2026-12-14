// Package orgproj is the organisation domain's part of the SQLite projection
// (card 007): the tables for organisations, repositories, actors, membership
// and repository permissions, the code that applies each of orgdomain's event
// types to them, the systems that compute derived state, and the reads the
// APIs build on.
//
// The effective-permission rule is not written here: it is
// orgdomain.Access.Permission, which orgdomain's own index also uses, and a
// test checks the two agree after every event of a story.
package orgproj

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// ErrPayload means an event's payload isn't the type registered for its event
// type, which the log prevents; it guards the handler table.
var ErrPayload = errors.New("unexpected payload type")

// Module is the organisation domain's projection module. Create one with New.
type Module struct {
	handlers map[eventlog.Type]handler
	bumps    map[eventlog.Type]rule // bump.go's table
}

var _ projection.Module = (*Module)(nil)

// New returns the organisation domain's module.
func New() *Module {
	h := handlers()
	maps.Copy(h, teamHandlers())
	maps.Copy(h, profileHandlers())
	return &Module{handlers: h, bumps: bumpRules()}
}

// Name implements projection.Module.
func (*Module) Name() string { return "org" }

// Types implements projection.Module: every event type of orgdomain.
func (m *Module) Types() []eventlog.Type { return slices.Sorted(maps.Keys(m.handlers)) }

// Schema implements projection.Module.
func (*Module) Schema() []string { return schema() }

// Apply implements projection.Module.
func (m *Module) Apply(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
	h, ok := m.handlers[ev.Type()]
	if !ok {
		return fmt.Errorf("%w: %s", projection.ErrNoModule, ev.Type())
	}
	return h(ctx, tx, ev)
}

// Systems implements projection.Module. They run after the event is applied,
// in this order: each reads what the ones above it wrote.
//
//  1. org_counts: repository and seat counts, from the rows just written.
//  2. permissions: every actor's effective permission on every repository.
//  3. updated_at: bumps, by the table in bump.go (one rule per event type).
//  4. star_index: the search index's star counts (apply_star.go).
//
// The pull request module has its own bump table and systems. See
// docs/projection.md.
func (m *Module) Systems() []projection.System {
	own := func(ev eventlog.Event) bool { _, ok := m.handlers[ev.Type()]; return ok }
	return []projection.System{
		{Name: "org_counts", Run: ifOwn(own, runOrgCounts)},
		{Name: "permissions", Run: ifOwn(own, runPermissions)},
		{Name: "updated_at", Run: runBumps(m.bumps)},
		{Name: "star_index", Run: ifOwn(own, runStarIndex)},
	}
}

// handler applies one event type.
type handler func(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error

// handle adapts a typed apply function to a handler.
func handle[P eventlog.Payload](f func(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p P) error) handler {
	return func(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
		p, ok := ev.Payload.(P)
		if !ok {
			return fmt.Errorf("%w: %T for %s", ErrPayload, ev.Payload, ev.Type())
		}
		return f(ctx, tx, ev, p)
	}
}

// handlers, with teamHandlers, have one entry for every event type orgdomain
// owns; a test checks them against orgdomain's Payloads.
func handlers() map[eventlog.Type]handler {
	return map[eventlog.Type]handler{
		orgdomain.TypeUserCreated:                          handle(applyUserCreated),
		orgdomain.TypeUserProfileChanged:                   handle(applyUserProfileChanged),
		orgdomain.TypeUserTwoFactorSet:                     handle(applyUserTwoFactorSet),
		orgdomain.TypeUserFlagged:                          handle(applyUserFlagged),
		orgdomain.TypeUserEmailSet:                         handle(applyUserEmailSet),
		orgdomain.TypeOrgCreated:                           handle(applyOrgCreated),
		orgdomain.TypeOrgProfileChanged:                    handle(applyOrgProfileChanged),
		orgdomain.TypeOrgSettingChanged:                    handle(applyOrgSettingChanged),
		orgdomain.TypeOrgPlanSet:                           handle(applyOrgPlanSet),
		orgdomain.TypeMemberInvited:                        handle(applyMemberInvited),
		orgdomain.TypeInvitationAccepted:                   handle(applyInvitationAccepted),
		orgdomain.TypeMemberRoleChanged:                    handle(applyMemberRoleChanged),
		orgdomain.TypeMembershipPublicised:                 handle(applyMembershipPublicised),
		orgdomain.TypeMembershipConcealed:                  handle(applyMembershipConcealed),
		orgdomain.TypeMemberRemoved:                        handle(applyMemberRemoved),
		orgdomain.TypeOrgInvitationCancelled:               handle(applyOrgInvitationCancelled),
		orgdomain.TypeMemberConvertedToOutsideCollaborator: handle(applyMemberConvertedToOutsideCollaborator),
		orgdomain.TypeOutsideCollaboratorRemoved:           handle(applyOutsideCollaboratorRemoved),
		orgdomain.TypeInvitationLimitsSet:                  handle(applyInvitationLimitsSet),
		orgdomain.TypeRepoCreated:                          handle(applyRepoCreated),
		orgdomain.TypeRepoSettingsChanged:                  handle(applyRepoSettingsChanged),
		orgdomain.TypeRepoVisibilityChanged:                handle(applyRepoVisibilityChanged),
		orgdomain.TypeRepoArchived:                         handle(applyRepoArchived),
		orgdomain.TypeRepoUnarchived:                       handle(applyRepoUnarchived),
		orgdomain.TypeRepoForked:                           handle(applyRepoForked),
		orgdomain.TypeRepoGenerated:                        handle(applyRepoGenerated),
		orgdomain.TypeRepoDeleted:                          handle(applyRepoDeleted),
		orgdomain.TypeRepoTopicsReplaced:                   handle(applyRepoTopicsReplaced),
		orgdomain.TypeCollaboratorAdded:                    handle(applyCollaboratorAdded),
		orgdomain.TypeCollaboratorPermissionChanged:        handle(applyCollaboratorPermissionChanged),
		orgdomain.TypeCollaboratorRemoved:                  handle(applyCollaboratorRemoved),
		orgdomain.TypeCollaboratorInvited:                  handle(applyCollaboratorInvited),
		orgdomain.TypeCollaboratorInvitationAccepted:       handle(applyCollaboratorInvitationAccepted),
		orgdomain.TypeCollaboratorInvitationRemoved:        handle(applyCollaboratorInvitationRemoved),
		orgdomain.TypeCollaboratorInvitationChanged:        handle(applyCollaboratorInvitationChanged),
		orgdomain.TypeCollaboratorInvitationDeclined:       handle(applyCollaboratorInvitationDeclined),
		orgdomain.TypeAppRegistered:                        handle(applyAppRegistered),
		orgdomain.TypeAppInstalled:                         handle(applyAppInstalled),
		orgdomain.TypeAppInstallationChanged:               handle(applyAppInstallationChanged),
		orgdomain.TypeAppPermissionsChanged:                handle(applyAppPermissionsChanged),
		orgdomain.TypeAppUninstalled:                       handle(applyAppUninstalled),
		orgdomain.TypeTokenIssued:                          handle(applyTokenIssued),
		orgdomain.TypeUserBlocked:                          handle(applyUserBlocked),
		orgdomain.TypeUserUnblocked:                        handle(applyUserUnblocked),
		orgdomain.TypeIssueTypeCreated:                     handle(applyIssueTypeCreated),
		orgdomain.TypeIssueTypeUpdated:                     handle(applyIssueTypeUpdated),
		orgdomain.TypeIssueTypeDeleted:                     handle(applyIssueTypeDeleted),
		orgdomain.TypeUserFollowed:                         handle(applyUserFollowed),
		orgdomain.TypeUserUnfollowed:                       handle(applyUserUnfollowed),
		orgdomain.TypeSSHKeyAdded:                          handle(applySSHKeyAdded),
		orgdomain.TypeSSHKeyRemoved:                        handle(applySSHKeyRemoved),
		orgdomain.TypeSocialAccountAdded:                   handle(applySocialAccountAdded),
		orgdomain.TypeSocialAccountRemoved:                 handle(applySocialAccountRemoved),
		orgdomain.TypeRepoStarred:                          handle(applyRepoStarred),
		orgdomain.TypeRepoUnstarred:                        handle(applyRepoUnstarred),
		orgdomain.TypeRepoSubscriptionSet:                  handle(applyRepoSubscriptionSet),
		orgdomain.TypeTokenRevoked:                         handle(applyTokenRevoked),
	}
}

// exec runs a statement that must succeed.
func exec(ctx context.Context, tx *sql.Tx, query string, args ...any) error {
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	return nil
}

// execOne runs an apply statement that must change exactly one row: an update
// or delete whose target the log's validation guarantees exists. Finding none
// means the projection and the log disagree, which is a bug in the twin, so
// it fails the tick (and, through the log, breaks it) instead of carrying on
// with a silent no-op.
func execOne(ctx context.Context, tx *sql.Tx, query string, args ...any) error {
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("%w: rows affected: %w", projection.ErrDatabase, err)
	}
	if n != 1 {
		return fmt.Errorf("%w: expected to change 1 row, changed %d rows", projection.ErrApply, n)
	}
	return nil
}

// key is the lookup form of a login, repository name or slug: GitHub matches
// them case-insensitively.
func key(s string) string { return orgdomain.Fold(s) }

// null stores an empty string as NULL ("not set").
func null(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func ts(ev eventlog.Event) string { return projection.FormatTime(ev.At) }

// opt is optStr for a column that stores the value as it is.
func opt[T any](p *T) (set bool, v any) {
	if p == nil {
		return false, nil
	}
	return true, *p
}

// optBool turns an optional payload flag into the pair a partial update
// takes: whether to set the column, and the value.
func optBool(p *bool) (set bool, v int) {
	if p == nil {
		return false, 0
	}
	return true, b2i(*p)
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// optStr is opt for a string column that stores empty as NULL.
func optStr(p *string) (set bool, v any) {
	if p == nil {
		return false, nil
	}
	return true, null(*p)
}

// notFoundErr is queryErr for a lookup an apply needs to find a row: no row
// is the projection and the log disagreeing, like execOne's zero rows.
func notFoundErr(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: lookup found no row", projection.ErrApply)
	}
	return queryErr(err)
}

// queryErr wraps a failed query or scan.
func queryErr(err error) error { return fmt.Errorf("%w: %w", projection.ErrDatabase, err) }

// ifOwn runs a system only for this module's own event types: the systems
// recompute this domain's tables, which other domains' events can't change.
func ifOwn(own func(eventlog.Event) bool, run func(context.Context, *sql.Tx, eventlog.Event) error) func(context.Context, *sql.Tx, eventlog.Event) error {
	return func(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
		if !own(ev) {
			return nil
		}
		return run(ctx, tx, ev)
	}
}

// queryAll is projection.QueryAll, with the error given this package's context.
func queryAll[T any](ctx context.Context, q projection.Querier, scan func(*sql.Rows) (T, error), query string, args ...any) ([]T, error) {
	out, err := projection.QueryAll(ctx, q, scan, query, args...)
	if err != nil {
		return nil, fmt.Errorf("org projection: %w", err)
	}
	return out, nil
}

// scanErr wraps a failed row scan (and passes nil through, so a scan callback
// can return it directly).
func scanErr(err error) error {
	if err != nil {
		return fmt.Errorf("%w: scan: %w", projection.ErrDatabase, err)
	}
	return nil
}
