package server

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/countdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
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

func countDownloads(_ *http.Request, _ projection.DB, do control.Doer, body countdomain.DownloadsCounted) (any, error) {
	_, err := do(control.By(eventlog.HarnessActor, "", body))
	return nil, err
}

const wantUser = `a user, such as {"email": "ada@initech.test", "tokens": {"ada-session": {}}}`

// userJSON is what a PUT of a user changes. All but the tokens is said once, as they sign up.
type userJSON struct {
	Email     *string                    `json:"email"`
	TwoFactor *orgdomain.TwoFactor       `json:"two_factor"`
	Paid      *bool                      `json:"paid"`
	Tokens    map[string]json.RawMessage `json:"tokens"`
}

// tokenJSON is a token to be, in the words of POST /-/npm/v1/tokens. One that says no more than
// when it ends is a session, as npm login makes.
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
	scopes := make([]string, len(t.Scopes))
	for i, s := range t.Scopes {
		scopes[i] = orgdomain.ScopeName(s)
	}
	p := orgdomain.TokenIssued{
		Token: token, User: user, Kind: orgdomain.Session, Name: t.Name, Description: t.Description, Packages: t.Packages, Scopes: scopes, Access: t.Access,
		Orgs: t.Orgs, OrgAccess: t.OrgAccess, Bypass2FA: t.Bypass2FA, CIDR: t.CIDR, ExpiresAt: t.ExpiresAt,
	}
	if p.Limited() {
		p.Kind = orgdomain.Granular
	}
	return p
}

func (c ownControl) putUser(r *http.Request, db projection.DB, do control.Doer, body userJSON) (any, error) {
	name := r.PathValue("name")
	var writes []control.Write
	if is, there := orgdomain.User(db, name); there {
		if err := cmp.Or(control.Same("email", body.Email, is.Email), control.Same("two_factor", body.TwoFactor, is.TwoFactor), control.Same("paid", body.Paid, is.Paid)); err != nil {
			return nil, err //nolint:wrapcheck // it is control's
		}
	} else {
		writes = append(writes, control.By(name, "", orgdomain.UserCreated{Name: name, Email: valueOf(body.Email), TwoFactor: valueOf(body.TwoFactor), Paid: valueOf(body.Paid)}))
	}
	tokens, err := control.Tokens(name, body.Tokens, func(token string) (holder string, t tokenJSON, err error) {
		is := orgdomain.TokenNow(db, token)
		return is.User, tokenJSON{is.Name, is.Description, is.Packages, is.Scopes, is.Access, is.Orgs, is.OrgAccess, is.Bypass2FA, is.CIDR, is.ExpiresAt}, nil
	}, func(token string, t tokenJSON) eventlog.Payload { return t.issued(token, name) },
		func(token string) eventlog.Payload { return orgdomain.TokenRevoked{Token: token} })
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
	Members map[string]*orgdomain.Role `json:"members"`
	Teams   map[string]*teamJSON       `json:"teams"` // null for one that goes
}

type teamJSON struct {
	Members  []string                         `json:"members"`  // all of them
	Packages map[string]*orgdomain.Permission `json:"packages"` // null for one that it has no longer
}

func putOrg(r *http.Request, db projection.DB, do control.Doer, body orgJSON) (any, error) {
	name := r.PathValue("name")
	var pays bool
	switch there := db.Get(`SELECT paid FROM orgs WHERE name = ?`, []any{name}, &pays); {
	case !there && body.Owner == "":
		return nil, control.Of("owner", fmt.Errorf("%w: there is no organization %q, and a new one has an owner", eventlog.ErrInvalid, name))
	case !there:
		if _, err := do(control.By(body.Owner, "", orgdomain.OrgCreated{Name: name, Paid: valueOf(body.Paid)})); err != nil {
			return nil, control.OfReference("owner", err)
		}
	case body.Owner != "" && orgdomain.RoleOf(db, name, body.Owner) != orgdomain.Owner:
		return nil, control.Of("owner", fmt.Errorf("%w: %s is there and %s doesn't own it", eventlog.ErrInvalid, name, body.Owner))
	default:
		if err := control.Same("paid", body.Paid, pays); err != nil {
			return nil, err
		}
	}
	var writes []control.Write
	for _, user := range slices.Sorted(maps.Keys(body.Members)) {
		is, member := orgdomain.RoleOf(db, name, user), "members."+user
		switch role := body.Members[user]; {
		case role != nil && *role != is:
			writes = append(writes, control.By(eventlog.HarnessActor, member, orgdomain.OrgMemberSet{Org: name, User: user, Role: *role}))
		case role == nil && is != "":
			writes = append(writes, control.By(eventlog.HarnessActor, member, orgdomain.OrgMemberRemoved{Org: name, User: user}))
		}
	}
	if _, err := do(writes...); err != nil { // who is in which team by then is asked next
		return nil, err
	}
	writes = nil
	for _, team := range slices.Sorted(maps.Keys(body.Teams)) {
		for _, p := range body.Teams[team].changes(db, name, team) {
			writes = append(writes, control.By(eventlog.HarnessActor, "teams."+team, p))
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
		is := orgdomain.TeamAccess(db, org, team, name)
		switch may := t.Packages[name]; {
		case may != nil && *may != is:
			all = append(all, orgdomain.TeamAccessSet{Org: org, Team: team, Package: name, Permission: *may})
		case may == nil && is != "":
			all = append(all, orgdomain.TeamAccessRemoved{Org: org, Team: team, Package: name})
		}
	}
	return all
}
