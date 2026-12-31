package orgdb

import (
	"context"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// Reads of user statuses (card 080). A status is visible while the read
// clock hasn't passed its expiry; one limited to an organisation only to the
// user and to those who see the organisation's concealed members (its
// members, and an installation token of it with the members permission:
// seesConcealedMembers, which binds AccessKey). Believed, from the schema's
// descriptions: no capture has a status.

// UserStatus is a user's status as a viewer may see it.
type UserStatus struct {
	ID                  int64
	User                Account
	Emoji, Message      *string
	LimitedAvailability bool
	ExpiresAt           *time.Time
	// Org is the organisation whose members alone see it, nil for everyone.
	Org                  *Actor
	CreatedAt, UpdatedAt time.Time
}

const (
	statusColumns = accountColumns + `, s.id, s.emoji, s.message, s.limited, s.expires_at, COALESCE(o.id, 0), COALESCE(o.login, ''), s.created_at, s.updated_at`
	fromStatuses  = `FROM user_statuses s JOIN actors a ON a.id = s.user_id LEFT JOIN actors o ON o.id = s.org_id`
	// statusLive keeps a status whose expiry the read clock hasn't reached.
	statusLive = `(s.expires_at IS NULL OR s.expires_at > ` + statedb.ReadNow + `)`
)

func scanStatus(scan scanFunc) (UserStatus, error) {
	var s UserStatus
	of := Actor{Kind: KindOrganization}
	user, err := scanAccountAnd(scan, &s.ID, &s.Emoji, &s.Message, &s.LimitedAvailability, statedb.ScanMaybeTime(&s.ExpiresAt), &of.ID, &of.Login,
		statedb.ScanTime(&s.CreatedAt), statedb.ScanTime(&s.UpdatedAt))
	s.User = user
	if of.ID != 0 {
		s.Org = &of
	}
	return s, err
}

// Status is the user's status as v sees it now, and whether there is one to
// see. Keyed off the user alone, and for a status limited to an
// organisation, v's sight of its concealed members (which binds AccessKey).
// An unknown user is ErrNotFound.
func (r *Reader) Status(ctx context.Context, v Viewer, login string) (UserStatus, bool, error) {
	if _, err := r.User(ctx, login); err != nil {
		return UserStatus{}, false, err
	}
	rows, err := queryAll(ctx, r.db, byRow(scanStatus),
		`SELECT `+statusColumns+` `+fromStatuses+` WHERE a.login_key = ? AND a.kind = 'User' AND `+statusLive, key(login))
	if err != nil {
		return UserStatus{}, false, fmt.Errorf("read status: %w", err)
	}
	if len(rows) == 0 {
		return UserStatus{}, false, nil
	}
	s := rows[0]
	if s.Org == nil || key(string(v)) == key(s.User.Login) {
		return s, true, nil
	}
	sees, err := r.seesConcealedMembers(ctx, v, s.Org.Login)
	if err != nil {
		return UserStatus{}, false, err
	}
	return s, sees, nil
}

// StatusQuery is how MemberStatuses orders and pages: by updated_at, then
// ID, newest first unless Ascending.
type StatusQuery struct {
	Ascending bool
	// Team, if not zero, keeps the statuses of that team's members, its
	// child teams' included (card 085's Team.memberStatuses, as
	// Team.members lists them). The caller has read the team as the viewer
	// sees it.
	Team int64
	Page statedb.PageArgs
}

// MemberStatuses lists the statuses of the organisation's members that v may
// see: of the members v sees (all, to those who see concealed members, else
// the public ones, as Members), the public statuses and those limited to
// this organisation (to those who see its concealed members), never those
// limited to another. Keyed off the organisation and seesConcealedMembers
// (which binds AccessKey). An unknown organisation is ErrNotFound.
func (r *Reader) MemberStatuses(ctx context.Context, v Viewer, org string, q StatusQuery) (statedb.Paged[UserStatus], error) {
	if err := r.requireOrg(ctx, org); err != nil {
		return statedb.Paged[UserStatus]{}, err
	}
	seeAll, err := r.seesConcealedMembers(ctx, v, org)
	if err != nil {
		return statedb.Paged[UserStatus]{}, err
	}
	conds := []string{statusLive, `m.org_id = ` + orgByLogin, activeMembership}
	args := []any{key(org)}
	if seeAll {
		conds, args = append(conds, `(s.org_id IS NULL OR s.org_id = `+orgByLogin+`)`), append(args, key(org))
	} else {
		conds = append(conds, `m.public = 1`, `s.org_id IS NULL`)
	}
	if q.Team != 0 {
		conds = append(conds, `s.user_id IN (SELECT tm.user_id FROM team_members tm WHERE tm.team_id IN `+descendants+`)`)
		args = append(args, q.Team)
	}
	spec := statedb.Spec[UserStatus]{
		Select: statusColumns, From: fromStatuses + ` JOIN memberships m ON m.user_id = s.user_id`,
		Where: conds, Args: args, Key: "s.updated_at", ID: "s.id", Descending: !q.Ascending, Page: q.Page,
		CheckKey: timeKey(false),
		Scan:     scanStatus,
	}
	return paginate(ctx, r, spec)
}

// StatusByID is the status with the ID as v sees it now (Status), or
// ErrNotFound if there is none, or not one v may see.
func (r *Reader) StatusByID(ctx context.Context, v Viewer, id int64) (UserStatus, error) {
	login, err := lookup(ctx, r.db, fmt.Sprintf("status %d", id), scanValue[string], `SELECT a.login FROM user_statuses s JOIN actors a ON a.id = s.user_id WHERE s.id = ?`, id)
	if err != nil {
		return UserStatus{}, err
	}
	s, ok, err := r.Status(ctx, v, login)
	switch {
	case err != nil:
		return UserStatus{}, err
	case !ok || s.ID != id:
		return UserStatus{}, fmt.Errorf("%w: status %d", ErrNotFound, id)
	}
	return s, nil
}
