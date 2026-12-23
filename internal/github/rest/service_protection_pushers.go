package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/go-faster/jx"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Who may push to a protected branch, read and changed on its own (card 175,
// docs/domain-branch-protection.md#reading-and-writing-rules): the part whole,
// and its lists of users, teams and Apps, each write to which answers the
// whole list. Every one needs the part to be on. No recording has any of it:
// all believed.

const msgRestrictionsOff = "Push restrictions not enabled" // W

// restrictionsPart is the part's name in the rule, and in its URL.
const restrictionsPart = "restrictions"

// withPushers answers a rule that doesn't say who may push.
func (x *exchange) withPushers(p protected, err error) (protected, error) {
	if err != nil {
		return protected{}, err
	}
	if p.rule.Rule.Pushers == nil {
		return protected{}, x.fail(http.StatusNotFound, msgRestrictionsOff)
	}
	return p, nil
}

// pushersPart is a branch's rule for a read of who may push, a wildcard's too.
func (s *service) pushersPart(ctx context.Context, x *exchange, v auth.Viewer, owner, repo, branch string) (protected, error) {
	return x.withPushers(s.mustHaveRule(ctx, x, v, owner, repo, branch, false))
}

// ownPushers is pushersPart for a write: past the write gate, and the branch's
// own rule only.
func (s *service) ownPushers(ctx context.Context, x *exchange, v auth.Viewer, owner, repo, branch string) (protected, error) {
	if err := s.writeGate(x, v); err != nil {
		return protected{}, err
	}
	return x.withPushers(s.ownRule(ctx, x, v, owner, repo, branch))
}

// restrictionsObj is who may push, as its own operation answers it and inside
// the whole rule: the lists' URLs, then the lists (the description's order).
func (s *service) restrictionsObj(ctx context.Context, x *exchange, v auth.Viewer, p protected) (*obj, error) {
	who, err := s.actorsObj(ctx, x, v, p.repo, *p.rule.Rule.Pushers)
	if err != nil {
		return nil, err
	}
	url := x.protectionURL(p) + "/" + restrictionsPart
	o := newObj().set("url", url)
	for _, kind := range who.keys {
		o.set(kind+"_url", url+"/"+kind)
	}
	for _, kind := range who.keys {
		o.set(kind, who.vals[kind])
	}
	return o, nil
}

// pushersKind is one of the three lists: its key, which is also its path, and
// the names in it.
type pushersKind struct {
	key, what string
	names     func(*prdomain.ActorList) *[]string
}

func pushingUsers() pushersKind {
	return pushersKind{"users", "a user", func(l *prdomain.ActorList) *[]string { return &l.Users }}
}

func pushingTeams() pushersKind {
	return pushersKind{"teams", "a team", func(l *prdomain.ActorList) *[]string { return &l.Teams }}
}

func pushingApps() pushersKind {
	return pushersKind{"apps", "an App", func(l *prdomain.ActorList) *[]string { return &l.Apps }}
}

// writePushers answers with one of the lists.
func (s *service) writePushers(ctx context.Context, x *exchange, v auth.Viewer, p protected, kind pushersKind) error {
	if err := s.listable(ctx, x, v, p, *p.rule.Rule.Pushers, kind); err != nil {
		return err
	}
	who, err := s.actorsObj(ctx, x, v, p.repo, only(*p.rule.Rule.Pushers, kind))
	if err != nil {
		return err
	}
	raw, err := json.Marshal(who.vals[kind.key])
	if err != nil {
		return fmt.Errorf("%w: %w", ErrRepresentation, err)
	}
	x.text = &textBody{contentType: jsonContentType, body: string(raw)}
	return errTextBody
}

// only is a list with one kind of actor, so that what can't be shown of the
// others doesn't matter.
func only(l prdomain.ActorList, kind pushersKind) prdomain.ActorList {
	var out prdomain.ActorList
	*kind.names(&out) = *kind.names(&l)
	return out
}

// listable refuses by name a list of teams with one that has child teams: "the
// list includes child teams" (the description of its GET), and whether that
// means those of a team on it, which the rule doesn't name, isn't known (B33).
func (s *service) listable(ctx context.Context, x *exchange, v auth.Viewer, p protected, l prdomain.ActorList, kind pushersKind) error {
	if kind.key != pushingTeams().key {
		return nil
	}
	for _, slug := range l.Teams {
		t, err := s.reader.Team(ctx, v, p.repo.Owner.Login, slug)
		if err != nil {
			return hiddenActor(x, "team", slug, err)
		}
		under, err := s.reader.ChildTeams(ctx, v, t, true, projection.PageArgs{Size: 1})
		if err != nil {
			return fmt.Errorf("child teams of %q: %w", slug, err)
		}
		if len(under.Items) > 0 {
			return x.notImplemented(fmt.Sprintf("the teams that may push, with one that has child teams, %q", slug))
		}
	}
	return nil
}

// getPushers is the three lists' GET.
func (s *service) getPushers(ctx context.Context, owner, repo, branch string, kind pushersKind) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.pushersPart(ctx, x, v, owner, repo, branch)
	if err != nil {
		return err
	}
	return s.writePushers(ctx, x, v, p, kind)
}

// changePushers is the nine writes to a list: it made what change says of the
// names sent, the rest of the rule kept, and the list as it is now. What the
// answer couldn't show is refused before anything is written.
func (s *service) changePushers(ctx context.Context, owner, repo, branch string, raw jx.Raw, kind pushersKind, change namesChange) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.ownPushers(ctx, x, v, owner, repo, branch)
	if err != nil {
		return err
	}
	sent, err := x.namesFrom(raw, kind.key)
	if err != nil {
		return err
	}
	who := *p.rule.Rule.Pushers
	names, err := change(x, kind, *kind.names(&who), sent)
	if err != nil {
		return err
	}
	*kind.names(&who) = names
	rule := p.rule.Rule
	rule.Pushers = &who
	if err := s.showable(ctx, x, v, p, rule); err != nil {
		return err
	}
	if err := s.listable(ctx, x, v, p, who, kind); err != nil {
		return err
	}
	if err := s.writeRule(x, v, p, rule); err != nil {
		return err
	}
	if p, err = s.pushersPart(ctx, x, v, owner, repo, branch); err != nil {
		return err
	}
	return s.writePushers(ctx, x, v, p, kind)
}

// namesChange is a list of names with those sent added, in its place or taken
// away.
type namesChange func(x *exchange, kind pushersKind, have, sent []string) ([]string, error)

func hasName(names []string, name string) bool {
	return slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, name) })
}

// addNames puts the names not there yet after those that are, which keep their
// places.
func addNames(_ *exchange, _ pushersKind, have, sent []string) ([]string, error) {
	added := slices.DeleteFunc(slices.Clone(sent), func(n string) bool { return hasName(have, n) })
	return slices.Concat(have, added), nil
}

// setNames makes the names the whole list. An empty one leaves the restriction
// on, letting none of the kind push.
func setNames(_ *exchange, _ pushersKind, _, sent []string) ([]string, error) { return sent, nil }

// removeNames takes the names off the list, which may leave nobody. One that
// isn't on it is refused by name: no document says whether GitHub minds (B32).
func removeNames(x *exchange, kind pushersKind, have, sent []string) ([]string, error) {
	for _, n := range sent {
		if !hasName(have, n) {
			return nil, x.notImplemented(fmt.Sprintf("GitHub's answer to removing %s who isn't let push, %q", kind.what, n))
		}
	}
	return slices.DeleteFunc(slices.Clone(have), func(n string) bool { return hasName(sent, n) }), nil
}

// ReposGetAccessRestrictions is GET …/protection/restrictions: who may push,
// or a 404 that names the part when it is off.
func (s *service) ReposGetAccessRestrictions(ctx context.Context, params oas.ReposGetAccessRestrictionsParams) (oas.ReposGetAccessRestrictionsRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.pushersPart(ctx, x, v, params.Owner, params.Repo, params.Branch)
	if err != nil {
		return nil, err
	}
	return nil, x.writeObj(s.restrictionsObj(ctx, x, v, p))
}

// ReposDeleteAccessRestrictions is DELETE …/protection/restrictions: 204, the
// part off, block_creations with it (prdomain's Kept), and the rest of the rule
// kept.
func (s *service) ReposDeleteAccessRestrictions(ctx context.Context, params oas.ReposDeleteAccessRestrictionsParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.ownPushers(ctx, x, v, params.Owner, params.Repo, params.Branch)
	if err != nil {
		return err
	}
	rule := p.rule.Rule
	rule.Pushers = nil
	return s.writeRule(x, v, p, rule)
}

// ReposGetUsersWithAccessToProtectedBranch is GET …/restrictions/users.
func (s *service) ReposGetUsersWithAccessToProtectedBranch(ctx context.Context, params oas.ReposGetUsersWithAccessToProtectedBranchParams) (oas.ReposGetUsersWithAccessToProtectedBranchRes, error) {
	return nil, s.getPushers(ctx, params.Owner, params.Repo, params.Branch, pushingUsers())
}

// ReposAddUserAccessRestrictions is POST …/restrictions/users.
func (s *service) ReposAddUserAccessRestrictions(ctx context.Context, req jx.Raw, params oas.ReposAddUserAccessRestrictionsParams) (oas.ReposAddUserAccessRestrictionsRes, error) {
	return nil, s.changePushers(ctx, params.Owner, params.Repo, params.Branch, req, pushingUsers(), addNames)
}

// ReposSetUserAccessRestrictions is PUT …/restrictions/users.
func (s *service) ReposSetUserAccessRestrictions(ctx context.Context, req jx.Raw, params oas.ReposSetUserAccessRestrictionsParams) (oas.ReposSetUserAccessRestrictionsRes, error) {
	return nil, s.changePushers(ctx, params.Owner, params.Repo, params.Branch, req, pushingUsers(), setNames)
}

// ReposRemoveUserAccessRestrictions is DELETE …/restrictions/users.
func (s *service) ReposRemoveUserAccessRestrictions(ctx context.Context, req jx.Raw, params oas.ReposRemoveUserAccessRestrictionsParams) (oas.ReposRemoveUserAccessRestrictionsRes, error) {
	return nil, s.changePushers(ctx, params.Owner, params.Repo, params.Branch, req, pushingUsers(), removeNames)
}

// ReposGetTeamsWithAccessToProtectedBranch is GET …/restrictions/teams.
func (s *service) ReposGetTeamsWithAccessToProtectedBranch(ctx context.Context, params oas.ReposGetTeamsWithAccessToProtectedBranchParams) (oas.ReposGetTeamsWithAccessToProtectedBranchRes, error) {
	return nil, s.getPushers(ctx, params.Owner, params.Repo, params.Branch, pushingTeams())
}

// ReposAddTeamAccessRestrictions is POST …/restrictions/teams.
func (s *service) ReposAddTeamAccessRestrictions(ctx context.Context, req jx.Raw, params oas.ReposAddTeamAccessRestrictionsParams) (oas.ReposAddTeamAccessRestrictionsRes, error) {
	return nil, s.changePushers(ctx, params.Owner, params.Repo, params.Branch, req, pushingTeams(), addNames)
}

// ReposSetTeamAccessRestrictions is PUT …/restrictions/teams.
func (s *service) ReposSetTeamAccessRestrictions(ctx context.Context, req jx.Raw, params oas.ReposSetTeamAccessRestrictionsParams) (oas.ReposSetTeamAccessRestrictionsRes, error) {
	return nil, s.changePushers(ctx, params.Owner, params.Repo, params.Branch, req, pushingTeams(), setNames)
}

// ReposRemoveTeamAccessRestrictions is DELETE …/restrictions/teams.
func (s *service) ReposRemoveTeamAccessRestrictions(ctx context.Context, req jx.Raw, params oas.ReposRemoveTeamAccessRestrictionsParams) (oas.ReposRemoveTeamAccessRestrictionsRes, error) {
	return nil, s.changePushers(ctx, params.Owner, params.Repo, params.Branch, req, pushingTeams(), removeNames)
}

// ReposGetAppsWithAccessToProtectedBranch is GET …/restrictions/apps.
func (s *service) ReposGetAppsWithAccessToProtectedBranch(ctx context.Context, params oas.ReposGetAppsWithAccessToProtectedBranchParams) (oas.ReposGetAppsWithAccessToProtectedBranchRes, error) {
	return nil, s.getPushers(ctx, params.Owner, params.Repo, params.Branch, pushingApps())
}

// ReposAddAppAccessRestrictions is POST …/restrictions/apps.
func (s *service) ReposAddAppAccessRestrictions(ctx context.Context, req jx.Raw, params oas.ReposAddAppAccessRestrictionsParams) (oas.ReposAddAppAccessRestrictionsRes, error) {
	return nil, s.changePushers(ctx, params.Owner, params.Repo, params.Branch, req, pushingApps(), addNames)
}

// ReposSetAppAccessRestrictions is PUT …/restrictions/apps.
func (s *service) ReposSetAppAccessRestrictions(ctx context.Context, req jx.Raw, params oas.ReposSetAppAccessRestrictionsParams) (oas.ReposSetAppAccessRestrictionsRes, error) {
	return nil, s.changePushers(ctx, params.Owner, params.Repo, params.Branch, req, pushingApps(), setNames)
}

// ReposRemoveAppAccessRestrictions is DELETE …/restrictions/apps.
func (s *service) ReposRemoveAppAccessRestrictions(ctx context.Context, req jx.Raw, params oas.ReposRemoveAppAccessRestrictionsParams) (oas.ReposRemoveAppAccessRestrictionsRes, error) {
	return nil, s.changePushers(ctx, params.Owner, params.Repo, params.Branch, req, pushingApps(), removeNames)
}

// hiddenActor refuses by name someone a rule names whom the viewer can't see,
// since leaving them out would show another rule.
func hiddenActor(x *exchange, kind, name string, err error) error {
	if errors.Is(err, orgproj.ErrNotFound) {
		return x.notImplemented(fmt.Sprintf("branch protection that names a %s the viewer can't see, %q", kind, name))
	}
	return fmt.Errorf("%s %q of a protection rule: %w", kind, name, err)
}
