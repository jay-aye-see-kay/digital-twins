package server

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/countdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// What npm's website is for, or takes a one-time code, and how often packages were downloaded
// (docs/npm.md#setting-a-world-up).

type ownControl struct{ twin *twin.Twin }

func (c ownControl) routes() control.Routes {
	s := c.twin.Shell
	return control.Routes{
		"/__control/users/{name}": {http.MethodPut: control.Arranges(s, wantUser, c.putUser)},
		"/__control/orgs/{name}":  {http.MethodPut: control.Arranges(s, wantOrg, putOrg)},
		"/__control/downloads":    {http.MethodPost: control.Arranges(s, wantDownloads, countDownloads)},
		"/__control/consistency": control.Settings(s, c.consistency, `consistency settings, such as {"downloads_delay": 21600}`,
			func(p countdomain.ConsistencySet) (eventlog.Payload, error) { return p, nil }),
	}
}

func (c ownControl) consistency(ctx context.Context) (any, error) {
	delay, err := c.twin.Counts().Delay(ctx)
	return countdomain.ConsistencySet{DownloadsDelay: &delay}, err //nolint:wrapcheck // it says what it is
}

const wantDownloads = `a run of days, such as {"package": "@initech/web", "from": "2026-01-01", "days": [120, 95], "versions": "1.0.0"}`

func countDownloads(_ *http.Request, _ projection.DB, do engine.Doer, body countdomain.DownloadsCounted) (any, error) {
	_, err := do(eventlog.Draft{Actor: eventlog.HarnessActor, Payload: body})
	return nil, err
}

const wantUser = `a user, such as {"email": "ada@initech.test", "tokens": {"ada-session": {}}}`

// userJSON is what a PUT of a user changes. All but the tokens is said once, as they sign up.
type userJSON struct {
	Email     *string               `json:"email"`
	TwoFactor *orgdomain.TwoFactor  `json:"two_factor"`
	Paid      *bool                 `json:"paid"`
	Tokens    map[string]*tokenJSON `json:"tokens"`
}

// tokenJSON is a token to be, in the words of POST /-/npm/v1/tokens. One that says no more than
// when it ends is a session, as npm login makes. A null one is to be no longer.
type tokenJSON struct {
	Name        string               `json:"name"`
	Description string               `json:"description"`
	Packages    []string             `json:"packages"`
	Scopes      []string             `json:"scopes"`
	Access      orgdomain.Permission `json:"packages_and_scopes_permission"`
	Orgs        []string             `json:"orgs"`
	OrgAccess   orgdomain.Permission `json:"orgs_permission"`
	Bypass2FA   bool                 `json:"bypass_2fa"`
	CIDR        []string             `json:"cidr"`
	ExpiresAt   *time.Time           `json:"expires_at"`
}

func (t tokenJSON) issued(token, user string) orgdomain.TokenIssued {
	p := orgdomain.TokenIssued{
		Token: token, User: user, Kind: orgdomain.Session, Name: t.Name, Description: t.Description, Packages: t.Packages, Scopes: t.Scopes, Access: t.Access,
		Orgs: t.Orgs, OrgAccess: t.OrgAccess, Bypass2FA: t.Bypass2FA, CIDR: t.CIDR, ExpiresAt: t.ExpiresAt,
	}
	if p.Limited() {
		p.Kind = orgdomain.Granular
	}
	return p
}

func (c ownControl) putUser(r *http.Request, db projection.DB, do engine.Doer, body userJSON) (any, error) {
	name := r.PathValue("name")
	var writes []eventlog.Draft
	if is, there := orgdomain.User(db, name); there {
		if err := errors.Join(control.Same("email of "+name, body.Email, is.Email), control.Same("two_factor of "+name, body.TwoFactor, is.TwoFactor), control.Same("paid of "+name, body.Paid, is.Paid)); err != nil {
			return nil, err
		}
	} else {
		writes = append(writes, eventlog.Draft{Actor: name, Payload: orgdomain.UserCreated{Name: name, Email: valueOf(body.Email), TwoFactor: valueOf(body.TwoFactor), Paid: valueOf(body.Paid)}})
	}
	tokens, err := control.Tokens(name, body.Tokens, func(token string, t *tokenJSON) (string, bool, error) {
		is, err := c.twin.Who().Token(r.Context(), token)
		if errors.Is(err, orgproj.ErrNotFound) {
			return "", false, nil
		}
		return is.User, err == nil && t != nil && t.issued(token, name).There(db), err //nolint:wrapcheck // as above
	}, func(token string, t *tokenJSON) eventlog.Payload {
		if t == nil {
			return orgdomain.TokenRevoked{Token: token}
		}
		return t.issued(token, name)
	})
	if err == nil {
		_, err = do(append(writes, tokens...)...)
	}
	return nil, err
}

func valueOf[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return v
}

const wantOrg = `an organization, such as {"owner": "ada", "paid": true, "members": {"ben": "developer"}, "teams": {"readers": {"members": ["ben"], "packages": {"@initech/web": "read-only"}}}}`

// orgJSON is what a PUT of an organisation changes. Whether it pays is said once, as it is made.
type orgJSON struct {
	// Owner makes it, and is its first owner. Of one that is there they have to be one.
	Owner string `json:"owner"`
	Paid  *bool  `json:"paid"`
	// Members are who has which role, null for who leaves.
	Members map[string]orgdomain.Role `json:"members"`
	Teams   map[string]*teamJSON      `json:"teams"` // null for one that goes
}

type teamJSON struct {
	Members  []string                        `json:"members"`  // all of them
	Packages map[string]orgdomain.Permission `json:"packages"` // null for one that it has no longer
}

func putOrg(r *http.Request, db projection.DB, do engine.Doer, body orgJSON) (any, error) {
	name := r.PathValue("name")
	var pays bool
	switch there := db.Get(`SELECT paid FROM orgs WHERE name = ?`, []any{name}, &pays); {
	case !there && body.Owner == "":
		return nil, fmt.Errorf("%w: there is no organization %q, and a new one has an owner", eventlog.ErrInvalid, name)
	case !there:
		if _, err := do(eventlog.Draft{Actor: body.Owner, Payload: orgdomain.OrgCreated{Name: name, Paid: valueOf(body.Paid)}}); err != nil {
			return nil, err
		}
	case body.Owner != "" && orgdomain.RoleOf(db, name, body.Owner) != orgdomain.Owner:
		return nil, fmt.Errorf("%w: %s is there and %s doesn't own it", eventlog.ErrInvalid, name, body.Owner)
	default:
		if err := control.Same("paid of "+name, body.Paid, pays); err != nil {
			return nil, err
		}
	}
	var writes []eventlog.Draft
	harness := func(p eventlog.Payload) {
		writes = append(writes, eventlog.Draft{Actor: eventlog.HarnessActor, Payload: p})
	}
	for _, user := range slices.Sorted(maps.Keys(body.Members)) {
		switch role := body.Members[user]; role { //nolint:exhaustive // the others are a change
		case orgdomain.RoleOf(db, name, user):
		case "":
			harness(orgdomain.OrgMemberRemoved{Org: name, User: user})
		default:
			harness(orgdomain.OrgMemberSet{Org: name, User: user, Role: role})
		}
	}
	if _, err := do(writes...); err != nil { // who is in which team by then is asked next
		return nil, err
	}
	writes = nil
	for _, team := range slices.Sorted(maps.Keys(body.Teams)) {
		for _, p := range body.Teams[team].changes(db, name, team) {
			harness(p)
		}
	}
	_, err := do(writes...)
	return nil, err
}

// changes are the writes that have a team be so. A nil one is to be no more.
func (t *teamJSON) changes(db projection.DB, org, team string) (all []eventlog.Payload) {
	there := orgdomain.IsTeam(db, org, team)
	switch {
	case t == nil && there:
		return []eventlog.Payload{orgdomain.TeamDeleted{Org: org, Team: team}}
	case t == nil:
		return nil
	case !there:
		all = append(all, orgdomain.TeamCreated{Org: org, Team: team})
	}
	is := orgdomain.TeamMembers(db, org, team)
	for _, user := range t.Members {
		if !slices.Contains(is, user) {
			all = append(all, orgdomain.TeamMemberAdded{Org: org, Team: team, User: user})
		}
	}
	for _, user := range is {
		if t.Members != nil && !slices.Contains(t.Members, user) {
			all = append(all, orgdomain.TeamMemberRemoved{Org: org, Team: team, User: user})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(t.Packages)) {
		switch may := t.Packages[name]; may { //nolint:exhaustive // as above
		case orgdomain.TeamAccess(db, org, team, name):
		case "":
			all = append(all, orgdomain.TeamAccessRemoved{Org: org, Team: team, Package: name})
		default:
			all = append(all, orgdomain.TeamAccessSet{Org: org, Team: team, Package: name, Permission: may})
		}
	}
	return all
}
