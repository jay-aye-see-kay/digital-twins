package rest

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rulewrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// The payload of a repository's ruleset (card 235, docs/rulesets.md#webhooks):
// the ruleset as REST shows it to someone who may write it, and what an edit
// changed.

var errRulesetLost = errors.New("no such ruleset")

// keyUpdated is what an edit changed and kept, in changes.
const keyUpdated = "updated"

const rulesetUnseenEdit = "whether a ruleset's edit that `changes` has no place for, as one of its bypass actors alone, is announced isn't documented (open question R19 in docs/rulesets.md)"

// repositoryRulesetPayload is a ruleset as it is, or as it was for a deleted
// one, and what an edit changed.
func repositoryRulesetPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, ok := p.About.(webhook.AboutRuleset)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	repo, err := s.reader.RepoByID(ctx, x.viewer, p.Repo)
	if err != nil {
		return nil, fmt.Errorf("payload ruleset %d: %w", about.ID, err)
	}
	rs, ok, err := s.pulls.RulesetByID(ctx, x.viewer, p.Repo, about.ID)
	if err == nil && !ok {
		err = errRulesetLost
	}
	if err != nil {
		return nil, fmt.Errorf("payload ruleset %d: %w", about.ID, err)
	}
	is, err := s.rulesetObj(ctx, x, x.viewer, repo, rs, rulesetShown{bypassActors: true})
	if err != nil {
		return nil, err
	}
	o := newObj().set("repository_ruleset", is)
	if about.Was == nil {
		return o, nil
	}
	changes, err := s.rulesetChanges(ctx, x, repo, about.Was.Says, rs.Says, is.vals[keyConditions])
	if err != nil {
		return nil, err
	}
	if len(changes.keys) == 0 {
		return nil, x.notImplemented(rulesetUnseenEdit)
	}
	return o.set("changes", changes), nil
}

// rulesetChanges is an edit's changes, empty when it changed nothing they have a
// place for. A list with nothing in it is left out (R70). conditions are is's,
// as the ruleset shows them.
func (s *service) rulesetChanges(ctx context.Context, x *exchange, repo orgproj.Repo, was, is prdomain.Ruleset, conditions any) (*obj, error) {
	from := func(v any) *obj { return newObj().set("from", v) }
	rules, err := s.ruleChangesOf(ctx, x, repo, rulewrite.RuleList(was.Rules), rulewrite.RuleList(is.Rules))
	if err != nil {
		return nil, err
	}
	// The one condition a repository's ruleset has is on the ref's name, so it
	// is only ever updated.
	names := newObj().
		setIf(!slices.Equal(was.Include, is.Include), "include", from(append([]string{}, was.Include...))).
		setIf(!slices.Equal(was.Exclude, is.Exclude), "exclude", from(append([]string{}, was.Exclude...)))
	condition := newObj().set("condition", conditions).set("changes", names)
	return newObj().
		setIf(was.Name != is.Name, fieldName, from(was.Name)).
		setIf(was.Enforcement != is.Enforcement, keyEnforcement, from(was.Enforcement)).
		setIf(len(names.keys) > 0, keyConditions, newObj().set(keyUpdated, []*obj{condition})).
		setIf(len(rules.keys) > 0, keyRules, rules), nil
}

// ruleChangesOf is what an edit did to the rules, matched by type, as a ruleset
// has at most one of each (R12): the new ones and the changed as they are now,
// and those gone as they were. What a changed one was isn't there: the schema
// has a string for it that nothing describes (R71).
func (s *service) ruleChangesOf(ctx context.Context, x *exchange, repo orgproj.Repo, was, is []rulewrite.Rule) (*obj, error) {
	in := func(list []rulewrite.Rule, r rulewrite.Rule) int {
		return slices.IndexFunc(list, func(o rulewrite.Rule) bool { return o.Type == r.Type })
	}
	var added, deleted, updated []rulewrite.Rule
	for _, r := range is {
		switch i := in(was, r); {
		case i < 0:
			added = append(added, r)
		case !reflect.DeepEqual(was[i], r):
			updated = append(updated, r)
		}
	}
	for _, r := range was {
		if in(is, r) < 0 {
			deleted = append(deleted, r)
		}
	}
	out := newObj()
	for _, c := range []struct {
		key   string
		rules []rulewrite.Rule
		show  func(rule *obj) *obj
	}{
		{"added", added, func(rule *obj) *obj { return rule }},
		{"deleted", deleted, func(rule *obj) *obj { return rule }},
		{keyUpdated, updated, func(rule *obj) *obj { return newObj().set("rule", rule) }},
	} {
		if len(c.rules) == 0 {
			continue
		}
		rules, err := rulewrite.Rules(c.rules)
		if err != nil {
			return nil, fmt.Errorf("payload rules %s: %w", c.key, err)
		}
		objs, err := s.ruleObjs(ctx, x, x.viewer, repo, rules)
		if err != nil {
			return nil, err
		}
		for i, o := range objs {
			objs[i] = c.show(o)
		}
		out.set(c.key, objs)
	}
	return out, nil
}
