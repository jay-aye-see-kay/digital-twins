package rest

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"

	"github.com/go-faster/jx"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
)

// Branch protection's required status checks, read and changed on their own
// (card 168, docs/domain-branch-protection.md#reading-and-writing-rules): the
// part whole, and its contexts, which are the checks by name alone. Every one
// needs the part to be on. What a write sends is worked out into the whole
// rule by checksFrom and pinChecks (service_protection_write.go), as a PUT's
// is. No recording has any of it: all believed.

const msgChecksOff = "Required status checks not enabled" // W

// withChecks answers a rule whose status checks part is off.
func (x *exchange) withChecks(p protected, err error) (protected, error) {
	if err != nil {
		return protected{}, err
	}
	if p.rule.Rule.Checks == nil {
		return protected{}, x.fail(http.StatusNotFound, msgChecksOff)
	}
	return p, nil
}

// checksPart is a branch's rule for a read of its checks part, a wildcard's
// too.
func (s *service) checksPart(ctx context.Context, x *exchange, v auth.Viewer, owner, repo, branch string) (protected, error) {
	return x.withChecks(s.mustHaveRule(ctx, x, v, owner, repo, branch, false))
}

// ownChecks is checksPart for a write: past the write gate, and the branch's
// own rule only.
func (s *service) ownChecks(ctx context.Context, x *exchange, v auth.Viewer, owner, repo, branch string) (protected, error) {
	if err := s.writeGate(x, v); err != nil {
		return protected{}, err
	}
	return x.withChecks(s.ownRule(ctx, x, v, owner, repo, branch))
}

// writeChecks makes checks the rule's status checks part, nil for off, and
// keeps the rest of the rule.
func (s *service) writeChecks(x *exchange, v auth.Viewer, p protected, checks *prdomain.ChecksRule) error {
	rule := p.rule.Rule
	rule.Checks = checks
	return s.writeRule(x, v, p, rule)
}

// ReposGetStatusChecksProtection is GET …/protection/required_status_checks:
// the rule's checks part, each check with the App it is pinned to.
func (s *service) ReposGetStatusChecksProtection(ctx context.Context, params oas.ReposGetStatusChecksProtectionParams) (oas.ReposGetStatusChecksProtectionRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.checksPart(ctx, x, v, params.Owner, params.Repo, params.Branch)
	if err != nil {
		return nil, err
	}
	return nil, x.writeObj(requiredChecksObj(x.protectionURL(p), *p.rule.Rule.Checks), nil)
}

// ReposUpdateStatusCheckProtection is PATCH
// …/protection/required_status_checks: strict and the list of checks, each
// changed if it is sent, and the part answered.
func (s *service) ReposUpdateStatusCheckProtection(ctx context.Context, req oas.OptReposUpdateStatusCheckProtectionReq, params oas.ReposUpdateStatusCheckProtectionParams) (oas.ReposUpdateStatusCheckProtectionRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.ownChecks(ctx, x, v, params.Owner, params.Repo, params.Branch)
	if err != nil {
		return nil, err
	}
	body, err := bodyAs[checksBody](&req.Value)
	if err != nil {
		return nil, err
	}
	checks, err := s.checksFrom(ctx, x, v, p, *p.rule.Rule.Checks, body)
	if err != nil {
		return nil, err
	}
	if err := s.writeChecks(x, v, p, &checks); err != nil {
		return nil, err
	}
	if p, err = s.checksPart(ctx, x, v, params.Owner, params.Repo, params.Branch); err != nil {
		return nil, err
	}
	return nil, x.writeObj(requiredChecksObj(x.protectionURL(p), *p.rule.Rule.Checks), nil)
}

// ReposRemoveStatusCheckProtection is DELETE
// …/protection/required_status_checks: 204, the checks part off and the rest
// of the rule kept, so the branch is still protected.
func (s *service) ReposRemoveStatusCheckProtection(ctx context.Context, params oas.ReposRemoveStatusCheckProtectionParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.ownChecks(ctx, x, v, params.Owner, params.Repo, params.Branch)
	if err != nil {
		return err
	}
	return s.writeChecks(x, v, p, nil)
}

// contextsOf are the names of a checks part, in the rule's order.
func contextsOf(c prdomain.ChecksRule) []string {
	out := make([]string, len(c.Required))
	for i, r := range c.Required {
		out[i] = r.Context
	}
	return out
}

// namesFrom reads the names in a body of the operations on one of a rule's lists
// (contexts, users, teams or apps, which key says), which is {"contexts": [...]}
// or the list itself. The description has the second for contexts and teams
// alone, but GitHub's clients send it for all four (T: go-github's requests). Anything else is GitHub's schema
// check's 422 (W: the outcome is documented; its words for a choice of shapes
// are only captured for labels, issues-rest 148). A null, and no body, which
// the description allows and says nothing of, are refused by name.
func (x *exchange) namesFrom(raw jx.Raw, key string) ([]string, error) {
	if len(raw) == 0 {
		return nil, x.notImplemented("GitHub's answer to no " + key + " at all")
	}
	list, path := json.RawMessage(raw), ""
	var object map[string]json.RawMessage
	if json.Unmarshal(raw, &object) == nil && object != nil {
		var ok bool
		if list, ok = object[key]; !ok {
			return nil, x.validationFailed(invalidRequest + `"` + key + `" wasn't supplied.`)
		}
		path = "properties/" + key
	}
	if msg := typeMismatch(list, reflect.TypeFor[[]string](), path); msg != "" {
		return nil, x.validationFailed(invalidRequest + msg)
	}
	var sent []*string
	if err := json.Unmarshal(list, &sent); err != nil {
		return nil, fmt.Errorf("%s: %w", key, err)
	}
	if sent == nil || slices.Contains(sent, nil) {
		return nil, x.notImplemented("GitHub's answer to a null among the " + key)
	}
	names := make([]string, len(sent))
	for i, n := range sent {
		names[i] = *n
	}
	return names, nil
}

// writeContexts is the three contexts writes: the rule's list made what change
// says of the names sent, strict kept, and the names there are now.
func (s *service) writeContexts(ctx context.Context, owner, repo, branch string, raw jx.Raw, change func(p protected, names []string) ([]prdomain.RequiredCheck, error)) ([]string, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.ownChecks(ctx, x, v, owner, repo, branch)
	if err != nil {
		return nil, err
	}
	names, err := x.namesFrom(raw, "contexts")
	if err != nil {
		return nil, err
	}
	checks := *p.rule.Rule.Checks
	if checks.Required, err = change(p, names); err != nil {
		return nil, err
	}
	if err := s.writeChecks(x, v, p, &checks); err != nil {
		return nil, err
	}
	if p, err = s.checksPart(ctx, x, v, owner, repo, branch); err != nil {
		return nil, err
	}
	return contextsOf(*p.rule.Rule.Checks), nil
}

// ReposGetAllStatusCheckContexts is GET
// …/protection/required_status_checks/contexts: the names alone.
func (s *service) ReposGetAllStatusCheckContexts(ctx context.Context, params oas.ReposGetAllStatusCheckContextsParams) (oas.ReposGetAllStatusCheckContextsRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.checksPart(ctx, x, v, params.Owner, params.Repo, params.Branch)
	if err != nil {
		return nil, err
	}
	res := oas.ReposGetAllStatusCheckContextsOKApplicationJSON(contextsOf(*p.rule.Rule.Checks))
	return &res, nil
}

// ReposAddStatusCheckContexts is POST
// …/protection/required_status_checks/contexts: the names not required yet go
// after those that are, each pinned. One that is there already keeps its
// place and its App.
func (s *service) ReposAddStatusCheckContexts(ctx context.Context, req jx.Raw, params oas.ReposAddStatusCheckContextsParams) (oas.ReposAddStatusCheckContextsRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	names, err := s.writeContexts(ctx, params.Owner, params.Repo, params.Branch, req, func(p protected, names []string) ([]prdomain.RequiredCheck, error) {
		have := contextsOf(*p.rule.Rule.Checks)
		names = slices.DeleteFunc(names, func(n string) bool { return slices.Contains(have, n) })
		added, err := s.pinChecks(ctx, x, v, p, names)
		return slices.Concat(p.rule.Rule.Checks.Required, added), err
	})
	if err != nil {
		return nil, err
	}
	res := oas.ReposAddStatusCheckContextsOKApplicationJSON(names)
	return &res, nil
}

// ReposSetStatusCheckContexts is PUT
// …/protection/required_status_checks/contexts: the names are the whole list,
// each pinned afresh, as a PUT of the rule with contexts does. An empty list
// leaves the part on, requiring none.
func (s *service) ReposSetStatusCheckContexts(ctx context.Context, req jx.Raw, params oas.ReposSetStatusCheckContextsParams) (oas.ReposSetStatusCheckContextsRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	names, err := s.writeContexts(ctx, params.Owner, params.Repo, params.Branch, req, func(p protected, names []string) ([]prdomain.RequiredCheck, error) {
		return s.pinChecks(ctx, x, v, p, names)
	})
	if err != nil {
		return nil, err
	}
	res := oas.ReposSetStatusCheckContextsOKApplicationJSON(names)
	return &res, nil
}

// ReposRemoveStatusCheckContexts is DELETE
// …/protection/required_status_checks/contexts: the names off the list, and
// 200 with what is left; the part stays on with none left. One that isn't
// required is refused by name: no document says whether GitHub minds.
func (s *service) ReposRemoveStatusCheckContexts(ctx context.Context, req jx.Raw, params oas.ReposRemoveStatusCheckContextsParams) (oas.ReposRemoveStatusCheckContextsRes, error) {
	x := exchangeFrom(ctx)
	names, err := s.writeContexts(ctx, params.Owner, params.Repo, params.Branch, req, func(p protected, names []string) ([]prdomain.RequiredCheck, error) {
		have := contextsOf(*p.rule.Rule.Checks)
		for _, n := range names {
			if !slices.Contains(have, n) {
				return nil, x.notImplemented(fmt.Sprintf("GitHub's answer to removing a required status check that isn't one, %q", n))
			}
		}
		return slices.DeleteFunc(slices.Clone(p.rule.Rule.Checks.Required), func(c prdomain.RequiredCheck) bool { return slices.Contains(names, c.Context) }), nil
	})
	if err != nil {
		return nil, err
	}
	res := oas.ReposRemoveStatusCheckContextsOKApplicationJSON(names)
	return &res, nil
}
