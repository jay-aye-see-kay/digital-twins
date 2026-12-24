package prdomain

import (
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// Repository rulesets (card 224, docs/rulesets.md#causes): an admin making,
// changing and removing one. The three events are the three actions of GitHub's
// repository_ruleset webhook, and each that leaves a ruleset carries all of it.

// The ruleset event types.
const (
	TypeRepositoryRulesetCreated eventlog.Type = "repository_ruleset_created"
	TypeRepositoryRulesetEdited  eventlog.Type = "repository_ruleset_edited"
	TypeRepositoryRulesetDeleted eventlog.Type = "repository_ruleset_deleted"
)

func rulesetPayloads() []eventlog.Payload {
	return []eventlog.Payload{RepositoryRulesetCreated{}, RepositoryRulesetEdited{}, RepositoryRulesetDeleted{}}
}

// RepositoryRulesetCreated is an admin making a ruleset. Its database ID is this
// event's sequence.
type RepositoryRulesetCreated struct {
	Repo    string  `json:"repo"`
	Ruleset Ruleset `json:"ruleset"`
}

// RepositoryRulesetEdited is an admin changing a ruleset, which keeps its ID.
type RepositoryRulesetEdited struct {
	Repo string `json:"repo"`
	ID   int64  `json:"id"`
	// Ruleset is all of it as it stands after, not what changes.
	Ruleset Ruleset `json:"ruleset"`
}

// RepositoryRulesetDeleted is an admin removing a ruleset.
type RepositoryRulesetDeleted struct {
	Repo string `json:"repo"`
	ID   int64  `json:"id"`
}

// EventType implements eventlog.Payload.
func (RepositoryRulesetCreated) EventType() eventlog.Type { return TypeRepositoryRulesetCreated }

// EventType implements eventlog.Payload.
func (RepositoryRulesetEdited) EventType() eventlog.Type { return TypeRepositoryRulesetEdited }

// EventType implements eventlog.Payload.
func (RepositoryRulesetDeleted) EventType() eventlog.Type { return TypeRepositoryRulesetDeleted }

func (p RepositoryRulesetCreated) check(d *Domain, ev eventlog.Event) error {
	a, err := d.rulesetAccess(ev, p.Repo)
	if err != nil {
		return err
	}
	if err := d.checkRuleset(a, p.Ruleset, nil); err != nil {
		return err
	}
	if len(a.rs.rulesets) >= MaxRulesets {
		return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, ErrTooManyRulesets, a.info.FullName)
	}
	return nil
}

func (p RepositoryRulesetCreated) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	r := &ruleset{id: ev.Seq}
	d.setRuleset(rs, r, p.Ruleset)
	rs.rulesets = append(rs.rulesets, r)
}

func (p RepositoryRulesetEdited) check(d *Domain, ev eventlog.Event) error {
	a, err := d.rulesetAccess(ev, p.Repo)
	if err != nil {
		return err
	}
	was, err := a.rs.rulesetByID(p.ID)
	if err != nil {
		return err
	}
	return d.checkRuleset(a, p.Ruleset, was)
}

func (p RepositoryRulesetEdited) apply(d *Domain, _ eventlog.Event) {
	rs := d.state(p.Repo)
	if r, err := rs.rulesetByID(p.ID); err == nil {
		d.setRuleset(rs, r, p.Ruleset)
	}
}

func (p RepositoryRulesetDeleted) check(d *Domain, ev eventlog.Event) error {
	a, err := d.rulesetAccess(ev, p.Repo)
	if err != nil {
		return err
	}
	_, err = a.rs.rulesetByID(p.ID)
	return err
}

func (p RepositoryRulesetDeleted) apply(d *Domain, _ eventlog.Event) {
	rs := d.state(p.Repo)
	rs.rulesets = slices.DeleteFunc(rs.rulesets, func(r *ruleset) bool { return r.id == p.ID })
}

// rulesetAccess is ruleAccess for a ruleset: the same role and the same plans
// (docs/rulesets.md#causes).
func (d *Domain) rulesetAccess(ev eventlog.Event, repo string) (access, error) {
	a, err := d.ruleAccess(ev, repo)
	return a, asRuleset(err)
}

// checkRuleset checks a ruleset as it is to stand: its model, a name no other
// has, and nothing the twin refuses. was is the one it changes, nil for a new
// one.
func (d *Domain) checkRuleset(a access, r Ruleset, was *ruleset) error {
	if err := d.checkRulesetModel(a.info, r, was); err != nil {
		return err
	}
	for _, other := range a.rs.rulesets {
		switch {
		case other == was || fold(other.set.Name) != fold(r.Name):
		case other.set.Name == r.Name:
			return fmt.Errorf("%w: a ruleset called %q in %s", eventlog.ErrExists, r.Name, a.info.FullName)
		default:
			return unmodelledRuleset("the names %q and %q, which differ only in case (R21)", other.set.Name, r.Name)
		}
	}
	if err := r.Kept().refused(); err != nil {
		return err
	}
	return d.checkQueues(a.rs, a.info, r.Kept(), was)
}

// ruleset is one of a repository's rulesets.
type ruleset struct {
	id int64 // its database ID: its created event's sequence
	// set is what it says. Who it names is in dismissers and bypass, by ID, so
	// one renamed stays and one deleted leaves.
	set        Ruleset
	dismissers actorIDs
	bypass     []listedBypass
}

// listedBypass is a bypass actor as the index keeps them.
type listedBypass struct {
	key  bypassKey
	mode BypassMode
}

func (d *Domain) setRuleset(rs *repoState, r *ruleset, set Ruleset) {
	info, _ := d.org.Repo(rs.fullName)
	r.set, r.dismissers, r.bypass = set.Kept().clone(), actorIDs{}, nil
	if who := set.dismissers(); who != nil {
		r.dismissers, _ = d.resolve(info, *who) // Check passed, so everyone is there
	}
	for _, b := range set.Bypass {
		k, _ := d.bypassKey(info, b)
		r.bypass = append(r.bypass, listedBypass{key: k, mode: b.Mode})
	}
}

func (rs *repoState) rulesetByID(id int64) (*ruleset, error) {
	for _, r := range rs.rulesets {
		if r.id == id {
			return r, nil
		}
	}
	return nil, fmt.Errorf("%w: ruleset %d in %s", eventlog.ErrReference, id, rs.fullName)
}

// RulesetInfo is a ruleset as the index has it, its actors as they are called
// now.
type RulesetInfo struct {
	ID      int64
	Ruleset Ruleset
}

func (d *Domain) rulesetInfo(r *ruleset) RulesetInfo {
	out := RulesetInfo{ID: r.id, Ruleset: r.set.clone()}
	if out.Ruleset.dismissers() != nil {
		out.Ruleset.Rules.PullRequest.Reviews.Dismissers = d.named(r.dismissers)
	}
	out.Ruleset.Bypass = nil
	for _, l := range r.bypass {
		b := BypassActor{Role: l.key.role, OrgAdmins: l.key.orgAdmins, DeployKeys: l.key.deployKeys, Mode: l.mode}
		there := true
		switch {
		case l.key.team != 0:
			b.Team, there = d.org.TeamSlug(l.key.team)
		case l.key.app != 0:
			b.App, there = d.org.AppSlug(l.key.app)
		case l.key.user != 0:
			b.User, there = d.org.UserLogin(l.key.user)
		}
		if there {
			out.Ruleset.Bypass = append(out.Ruleset.Bypass, b)
		}
	}
	return out
}

// Rulesets are a repository's rulesets, by ID: the order they were made in.
func (d *Domain) Rulesets(repo string) []RulesetInfo {
	return d.rulesetsWhere(repo, func(orgdomain.RepoInfo, Ruleset) bool { return true })
}

// MatchingRulesets are the active rulesets of a repository that match a branch
// or a tag, named in full, existing or not, by ID.
func (d *Domain) MatchingRulesets(repo, ref string) []RulesetInfo {
	return d.rulesetsWhere(repo, func(info orgdomain.RepoInfo, r Ruleset) bool { return r.AppliesTo(info.DefaultBranch, ref) })
}

func (d *Domain) rulesetsWhere(repo string, in func(orgdomain.RepoInfo, Ruleset) bool) []RulesetInfo {
	rs := d.current(repo)
	if rs == nil {
		return nil
	}
	info, _ := d.org.Repo(repo)
	var out []RulesetInfo
	for _, r := range rs.rulesets {
		if in(info, r.set) {
			out = append(out, d.rulesetInfo(r))
		}
	}
	return out
}

// anyRuleset says one of a repository's rulesets, disabled ones included, is
// as asked.
func (d *Domain) anyRuleset(repo string, is func(Ruleset) bool) bool {
	rs := d.current(repo)
	return rs != nil && slices.ContainsFunc(rs.rulesets, func(r *ruleset) bool { return is(r.set) })
}
