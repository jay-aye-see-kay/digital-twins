package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rulewrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Branch protection's writes (card 167,
// docs/domain-branch-protection.md#reading-and-writing-rules). Each works out
// the whole rule as it is to stand, from the rule there is and the body
// (ruleFrom, reviewsFrom), and records it as one event (writeRule). A setting
// the domain doesn't build is its refusal, a 501 naming it.

// protectionBody is a PUT's body. The generated decoder has checked it, so a
// required key is there: nil is null, and for a switch null or left out,
// which both mean off.
type protectionBody struct {
	Checks         *checksBody  `json:"required_status_checks"`
	EnforceAdmins  *bool        `json:"enforce_admins"`
	Reviews        *reviewsBody `json:"required_pull_request_reviews"`
	Restrictions   *actorsBody  `json:"restrictions"`
	LinearHistory  *bool        `json:"required_linear_history"`
	ForcePushes    *bool        `json:"allow_force_pushes"`
	Deletions      *bool        `json:"allow_deletions"`
	BlockCreations *bool        `json:"block_creations"`
	Conversations  *bool        `json:"required_conversation_resolution"`
	Lock           *bool        `json:"lock_branch"`
	ForkSyncing    *bool        `json:"allow_fork_syncing"`
}

// checksBody is required_status_checks, inside a PUT's body and as a PATCH's
// whole. nil is left out.
type checksBody struct {
	Strict   *bool       `json:"strict"`
	Contexts []string    `json:"contexts"`
	Checks   []checkBody `json:"checks"`
}

// checkBody is one of checks. AppID is nil when left out, for GitHub to pick
// (pinChecks), and anyApp for any source.
type checkBody struct {
	Context string `json:"context"`
	AppID   *int64 `json:"app_id"`
}

// reviewsBody is required_pull_request_reviews, inside a PUT's body and as a
// PATCH's whole. nil is left out.
type reviewsBody struct {
	Approvals    *int        `json:"required_approving_review_count"`
	DismissStale *bool       `json:"dismiss_stale_reviews"`
	CodeOwners   *bool       `json:"require_code_owner_reviews"`
	LastPush     *bool       `json:"require_last_push_approval"`
	Dismissers   *actorsBody `json:"dismissal_restrictions"`
	Bypassers    *actorsBody `json:"bypass_pull_request_allowances"`
}

// actorsBody is an actor list.
type actorsBody struct {
	Users []string `json:"users"`
	Teams []string `json:"teams"`
	Apps  []string `json:"apps"`
}

// list is who the body names, or nil for an empty object, which turns the
// setting off.
func (a actorsBody) list() *prdomain.ActorList {
	if a.Users == nil && a.Teams == nil && a.Apps == nil {
		return nil
	}
	return &prdomain.ActorList{Users: a.Users, Teams: a.Teams, Apps: a.Apps}
}

// bodyAs reads a body the generated decoder took as T, so the two shapes a
// review part comes in are one.
func bodyAs[T any](req json.Marshaler) (T, error) {
	var out T
	raw, err := req.MarshalJSON()
	if err != nil {
		return out, fmt.Errorf("body: %w", err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("body: %w", err)
	}
	return out, nil
}

// orDefault is what a body sent, or def when it left it out.
func orDefault[T any](sent *T, def T) T {
	if sent == nil {
		return def
	}
	return *sent
}

// ruleFrom is the rule a PUT asks for on a branch: all of it but the checks'
// Apps comes from the body, a switch left out off. What the body can't say,
// required signatures and who may force push, stays as the branch's own rule
// has it (B21).
func (s *service) ruleFrom(ctx context.Context, x *exchange, v auth.Viewer, p protected, b protectionBody) (prdomain.ProtectionRule, error) {
	r := prdomain.ProtectionRule{
		EnforceAdmins:  orDefault(b.EnforceAdmins, false),
		LinearHistory:  orDefault(b.LinearHistory, false),
		ForcePushes:    orDefault(b.ForcePushes, false),
		Deletions:      orDefault(b.Deletions, false),
		BlockCreations: orDefault(b.BlockCreations, false),
		Conversations:  orDefault(b.Conversations, false),
		Lock:           orDefault(b.Lock, false),
		ForkSyncing:    orDefault(b.ForkSyncing, false),
	}
	var had prdomain.ReviewRule
	hadApps := false
	if p.own() {
		hadApps = p.rule.Rule.Pushers != nil && len(p.rule.Rule.Pushers.Apps) > 0
		r.Signatures, r.ForcePushers = p.rule.Rule.Signatures, p.rule.Rule.ForcePushers
		if p.rule.Rule.Reviews != nil {
			had = *p.rule.Rule.Reviews
		}
	}
	if b.Restrictions != nil {
		if hadApps && b.Restrictions.Apps == nil { // B21
			return prdomain.ProtectionRule{}, x.notImplemented("a PUT that leaves out an actor list the rule has, the apps of " + prdomain.ListPushers)
		}
		// Its users and teams are required, so it always restricts.
		r.Pushers = b.Restrictions.list()
	}
	if b.Checks != nil {
		if b.Checks.Contexts == nil && b.Checks.Checks == nil {
			return prdomain.ProtectionRule{}, x.validationFailed(invalidRequest + `"contexts" wasn't supplied.`)
		}
		checks, err := s.checksFrom(ctx, x, v, p, prdomain.ChecksRule{}, *b.Checks)
		if err != nil {
			return prdomain.ProtectionRule{}, err
		}
		r.Checks = &checks
	}
	if b.Reviews != nil {
		left := ""
		switch {
		case had.Dismissers != nil && b.Reviews.Dismissers == nil:
			left = prdomain.ListDismissers
		case had.Bypassers != nil && b.Reviews.Bypassers == nil:
			left = prdomain.ListBypassers
		}
		if left != "" { // B21
			return prdomain.ProtectionRule{}, x.notImplemented("a PUT that leaves out an actor list the rule has, " + left)
		}
		// 1 is the description's default ("require at least one").
		reviews, err := x.reviewsFrom(prdomain.ReviewRule{Approvals: 1}, *b.Reviews)
		if err != nil {
			return prdomain.ProtectionRule{}, err
		}
		r.Reviews = &reviews
	}
	return r, nil
}

// reviewsFrom is a review part with what the body sent changed, whichever
// operation sent it: a PUT changes the defaults, a PATCH the part there is.
func (x *exchange) reviewsFrom(r prdomain.ReviewRule, b reviewsBody) (prdomain.ReviewRule, error) {
	if n := b.Approvals; n != nil && (*n < 0 || *n > prdomain.MaxRequiredApprovals) {
		return r, x.approvalsOutOfRange(*n)
	}
	r.Approvals = orDefault(b.Approvals, r.Approvals)
	r.DismissStale = orDefault(b.DismissStale, r.DismissStale)
	r.CodeOwners = orDefault(b.CodeOwners, r.CodeOwners)
	r.LastPush = orDefault(b.LastPush, r.LastPush)
	if b.Dismissers != nil {
		r.Dismissers = b.Dismissers.list()
	}
	if b.Bypassers != nil {
		r.Bypassers = b.Bypassers.list().Granted() // one that names nobody is off
	}
	return r, nil
}

// approvalsOutOfRange is the 422 for a count outside the description's 0 to
// 6, in the words of GitHub's schema check for a bound (W: only its other
// checks are captured).
func (x *exchange) approvalsOutOfRange(n int) error {
	msg := fmt.Sprintf("%d must be less than or equal to %d.", n, prdomain.MaxRequiredApprovals)
	if n < 0 {
		msg = fmt.Sprintf("%d must be greater than or equal to 0.", n)
	}
	return x.validationFailed(invalidRequest + msg)
}

// checksFrom is a status checks part with what the body sent changed,
// whichever operation sent it, as reviewsFrom is for reviews. A list sent is
// the whole list: its checks, or its contexts, which are checks with no App
// given. An App given is the one that must report the check, and -1 any
// source; the rest are pinned (pinChecks). rulewrite.Required has the rule.
func (s *service) checksFrom(ctx context.Context, x *exchange, v auth.Viewer, p protected, r prdomain.ChecksRule, b checksBody) (prdomain.ChecksRule, error) {
	r.Strict = orDefault(b.Strict, r.Strict)
	if b.Checks == nil && b.Contexts == nil {
		return r, nil
	}
	var checks []rulewrite.Check // nil for none sent, as rulewrite has it
	if b.Checks != nil {
		checks = make([]rulewrite.Check, len(b.Checks))
	}
	for i, c := range b.Checks {
		checks[i] = rulewrite.Check{Context: c.Context, Unsaid: c.AppID == nil}
		if c.AppID != nil && *c.AppID != anyApp {
			checks[i].AppID = c.AppID
		}
	}
	required, err := rulewrite.Required(b.Contexts, checks, func(names []string) ([]prdomain.RequiredCheck, error) {
		return s.pinChecks(ctx, x, v, p, names)
	})
	if errors.Is(err, rulewrite.ErrListsDiffer) {
		return r, x.notImplemented("required status checks whose contexts and checks name different ones")
	}
	r.Required = required
	return r, err //nolint:wrapcheck // pinChecks' answer
}

// anyApp is the app_id that lets any source satisfy a required check.
const anyApp = -1

// pinChecks are required checks given without an App, each with the one
// GitHub picks, by the projection's one rule for it (prproj's PinChecks). The
// event records what it settled. What it can't settle is refused by name.
func (s *service) pinChecks(ctx context.Context, x *exchange, v auth.Viewer, p protected, names []string) ([]prdomain.RequiredCheck, error) {
	checks, err := s.pulls.PinChecks(ctx, v, p.repo.ID, names)
	switch {
	case errors.Is(err, prproj.ErrPinUnsettled):
		return nil, x.notImplemented(err.Error() + " (give its app_id in checks, or -1 for any)")
	case err != nil:
		return nil, fmt.Errorf("required checks: %w", err)
	}
	return checks, nil
}

// writeRule makes rule the branch's own: created where the branch has none
// (a wildcard's stays, and the new one wins), else edited. One that changes
// nothing appends nothing, as for the other writes that restate a resource.
func (s *service) writeRule(x *exchange, v auth.Viewer, p protected, rule prdomain.ProtectionRule) error {
	repo := p.repo.FullName()
	if !p.own() {
		return s.command(x, v, prdomain.BranchProtectionRuleCreated{Repo: repo, Pattern: p.branch, Rule: rule}, x.ruleRefusals())
	}
	edit, err := rulewrite.Edit(repo, p.rule, p.rule.Pattern, rule)
	if errors.Is(err, prdomain.ErrProtectionUnmodelled) {
		return x.unmodelledProtection(err)
	}
	if err != nil || edit == nil {
		return err //nolint:wrapcheck // a twin fault, or nil
	}
	return s.command(x, v, edit, x.ruleRefusals())
}

// showable refuses a rule with a list the answer couldn't show (actorsObj),
// before anything is written.
func (s *service) showable(ctx context.Context, x *exchange, v auth.Viewer, p protected, rule prdomain.ProtectionRule) error {
	lists := []*prdomain.ActorList{rule.Pushers}
	if rule.Reviews != nil {
		lists = append(lists, rule.Reviews.Dismissers, rule.Reviews.Bypassers)
	}
	for _, l := range lists {
		if l == nil {
			continue
		}
		if _, err := s.actorsObj(ctx, x, v, p.repo, *l); err != nil {
			return err
		}
	}
	return nil
}

// ruleRefusals answer the domain refusing a rule: what it doesn't model, and
// a value GitHub's answer to isn't documented. s.protected has answered who,
// which repository and the plan.
func (x *exchange) ruleRefusals() refusals {
	named := func(err error) error {
		return x.notImplemented("GitHub's answer to a protection rule with this: " + err.Error())
	}
	return refusals{cases: []refusalCase{
		{err: prdomain.ErrProtectionUnmodelled, detail: x.unmodelledProtection},
		{err: eventlog.ErrReference, detail: named}, // a user, team or App that isn't there
		{err: eventlog.ErrInvalid, detail: named},   // a context that is blank or too long
	}}
}

// ownRule is mustHaveRule for a write that changes or removes part of the
// rule: refused by name when the rule is a wildcard, which GitHub might
// change for every branch, or not at all (B23).
func (s *service) ownRule(ctx context.Context, x *exchange, v auth.Viewer, owner, repo, branch string) (protected, error) {
	p, err := s.mustHaveRule(ctx, x, v, owner, repo, branch, true)
	if err != nil {
		return protected{}, err
	}
	if !p.own() {
		return protected{}, x.notImplemented(fmt.Sprintf("changing the protection of a branch whose rule is a wildcard, %q", p.rule.Pattern))
	}
	return p, nil
}

// ReposUpdateBranchProtection is PUT
// /repos/{owner}/{repo}/branches/{branch}/protection: the branch's own rule,
// made or replaced, and answered whole.
func (s *service) ReposUpdateBranchProtection(ctx context.Context, req *oas.ReposUpdateBranchProtectionReq, params oas.ReposUpdateBranchProtectionParams) (oas.ReposUpdateBranchProtectionRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	p, err := s.protected(ctx, x, v, params.Owner, params.Repo, params.Branch, true)
	if err != nil {
		return nil, err
	}
	body, err := bodyAs[protectionBody](req)
	if err != nil {
		return nil, err
	}
	rule, err := s.ruleFrom(ctx, x, v, p, body)
	if err != nil {
		return nil, err
	}
	if err := s.showable(ctx, x, v, p, rule); err != nil {
		return nil, err
	}
	if err := s.writeRule(x, v, p, rule); err != nil {
		return nil, err
	}
	if p, err = s.protected(ctx, x, v, params.Owner, params.Repo, params.Branch, true); err != nil {
		return nil, err
	}
	return nil, x.writeObj(s.protectionObj(ctx, x, v, p))
}

// ReposDeleteBranchProtection is DELETE
// /repos/{owner}/{repo}/branches/{branch}/protection: 204, the branch's own
// rule gone. A wildcard that matches the branch protects it from then on.
func (s *service) ReposDeleteBranchProtection(ctx context.Context, params oas.ReposDeleteBranchProtectionParams) (oas.ReposDeleteBranchProtectionRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	p, err := s.ownRule(ctx, x, v, params.Owner, params.Repo, params.Branch)
	if err != nil {
		return nil, err
	}
	if err := s.command(x, v, prdomain.BranchProtectionRuleDeleted{Repo: p.repo.FullName(), Pattern: p.branch}, x.ruleRefusals()); err != nil {
		return nil, err
	}
	return &oas.ReposDeleteBranchProtectionNoContent{}, nil
}

// reviewPart is ownRule for a write to its review part, which has to be on.
func (s *service) reviewPart(ctx context.Context, x *exchange, v auth.Viewer, owner, repo, branch string) (protected, error) {
	p, err := s.ownRule(ctx, x, v, owner, repo, branch)
	if err != nil {
		return protected{}, err
	}
	if p.rule.Rule.Reviews == nil {
		return protected{}, x.fail(http.StatusNotFound, msgReviewsOff)
	}
	return p, nil
}

// ReposUpdatePullRequestReviewProtection is PATCH
// …/protection/required_pull_request_reviews: what it sends changed, the rest
// of the rule kept, and the part answered (captured: review-decision 072 and
// 096).
func (s *service) ReposUpdatePullRequestReviewProtection(ctx context.Context, req oas.OptReposUpdatePullRequestReviewProtectionReq, params oas.ReposUpdatePullRequestReviewProtectionParams) (oas.ReposUpdatePullRequestReviewProtectionRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	p, err := s.reviewPart(ctx, x, v, params.Owner, params.Repo, params.Branch)
	if err != nil {
		return nil, err
	}
	body, err := bodyAs[reviewsBody](&req.Value)
	if err != nil {
		return nil, err
	}
	rule := p.rule.Rule
	reviews, err := x.reviewsFrom(*rule.Reviews, body)
	if err != nil {
		return nil, err
	}
	rule.Reviews = &reviews
	if err := s.showable(ctx, x, v, p, rule); err != nil {
		return nil, err
	}
	if err := s.writeRule(x, v, p, rule); err != nil {
		return nil, err
	}
	if p, err = s.reviewPart(ctx, x, v, params.Owner, params.Repo, params.Branch); err != nil {
		return nil, err
	}
	return nil, x.writeObj(s.reviewsObj(ctx, x, v, p))
}

// ReposDeletePullRequestReviewProtection is DELETE
// …/protection/required_pull_request_reviews: 204, the rule's review part off
// and the rest kept, so the branch is still protected.
func (s *service) ReposDeletePullRequestReviewProtection(ctx context.Context, params oas.ReposDeletePullRequestReviewProtectionParams) (oas.ReposDeletePullRequestReviewProtectionRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	p, err := s.reviewPart(ctx, x, v, params.Owner, params.Repo, params.Branch)
	if err != nil {
		return nil, err
	}
	rule := p.rule.Rule
	rule.Reviews = nil
	if err := s.writeRule(x, v, p, rule); err != nil {
		return nil, err
	}
	return &oas.ReposDeletePullRequestReviewProtectionNoContent{}, nil
}

// setSwitch changes one switch of the branch's own rule and keeps the rest of
// it.
func (s *service) setSwitch(ctx context.Context, owner, repo, branch string, set func(*prdomain.ProtectionRule)) (protected, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return protected{}, err
	}
	p, err := s.ownRule(ctx, x, v, owner, repo, branch)
	if err != nil {
		return protected{}, err
	}
	rule := p.rule.Rule
	set(&rule)
	return p, s.writeRule(x, v, p, rule)
}

// ReposSetAdminBranchProtection is POST …/protection/enforce_admins: 200 with
// the switch, on. It has no body.
func (s *service) ReposSetAdminBranchProtection(ctx context.Context, params oas.ReposSetAdminBranchProtectionParams) (*oas.ProtectedBranchAdminEnforced, error) {
	p, err := s.setSwitch(ctx, params.Owner, params.Repo, params.Branch, func(r *prdomain.ProtectionRule) { r.EnforceAdmins = true })
	if err != nil {
		return nil, err
	}
	x := exchangeFrom(ctx)
	return nil, x.writeObj(linkedSwitch(x.protectionURL(p), adminsPart, true), nil)
}

// ReposDeleteAdminBranchProtection is DELETE …/protection/enforce_admins: 204,
// the switch off, as it is for one that was off already.
func (s *service) ReposDeleteAdminBranchProtection(ctx context.Context, params oas.ReposDeleteAdminBranchProtectionParams) (oas.ReposDeleteAdminBranchProtectionRes, error) {
	if _, err := s.setSwitch(ctx, params.Owner, params.Repo, params.Branch, func(r *prdomain.ProtectionRule) { r.EnforceAdmins = false }); err != nil {
		return nil, err
	}
	return &oas.ReposDeleteAdminBranchProtectionNoContent{}, nil
}

// ReposCreateCommitSignatureProtection is POST …/protection/required_signatures:
// 200 with the switch, on. It has no body.
func (s *service) ReposCreateCommitSignatureProtection(ctx context.Context, params oas.ReposCreateCommitSignatureProtectionParams) (oas.ReposCreateCommitSignatureProtectionRes, error) {
	p, err := s.setSwitch(ctx, params.Owner, params.Repo, params.Branch, func(r *prdomain.ProtectionRule) { r.Signatures = true })
	if err != nil {
		return nil, err
	}
	x := exchangeFrom(ctx)
	return nil, x.writeObj(linkedSwitch(x.protectionURL(p), signaturesPart, true), nil)
}

// ReposDeleteCommitSignatureProtection is DELETE
// …/protection/required_signatures: 204, as for enforce_admins.
func (s *service) ReposDeleteCommitSignatureProtection(ctx context.Context, params oas.ReposDeleteCommitSignatureProtectionParams) (oas.ReposDeleteCommitSignatureProtectionRes, error) {
	if _, err := s.setSwitch(ctx, params.Owner, params.Repo, params.Branch, func(r *prdomain.ProtectionRule) { r.Signatures = false }); err != nil {
		return nil, err
	}
	return &oas.ReposDeleteCommitSignatureProtectionNoContent{}, nil
}

// wrongType answers a body that isn't the shape an operation of branch
// protection takes, in the words of GitHub's schema check for a type (W: they
// are captured for another operation's body, issues-rest's labels). It reports
// false for another operation, and for what it doesn't find: a null where the
// description allows none, whose answer isn't known.
func (x *exchange) wrongType(body []byte) bool {
	var shape reflect.Type
	switch x.op.id {
	case opUpdateProtection:
		shape = reflect.TypeFor[protectionBody]()
	case opUpdateReviewProtection:
		shape = reflect.TypeFor[reviewsBody]()
	case opUpdateChecksProtection:
		shape = reflect.TypeFor[checksBody]()
	default:
		return false
	}
	msg := typeMismatch(body, shape, "")
	if msg == "" {
		return false
	}
	x.problem = &problem{status: http.StatusUnprocessableEntity, message: invalidRequest + msg, docs: x.op.docs}
	return true
}

const (
	opUpdateProtection       = "repos/update-branch-protection"
	opUpdateReviewProtection = "repos/update-pull-request-review-protection"
	opUpdateChecksProtection = "repos/update-status-check-protection"
)

// typeMismatch is what is wrong with the first value of raw that isn't of
// want's type, "" for none. Nulls pass: want can't say which it allows.
func typeMismatch(raw json.RawMessage, want reflect.Type, path string) string {
	if string(bytes.TrimSpace(raw)) == "null" {
		return ""
	}
	for want.Kind() == reflect.Pointer {
		want = want.Elem()
	}
	is := func(kind string) string {
		msg := string(bytes.TrimSpace(raw)) + " is not " + kind + "."
		if path != "" {
			msg = "For '" + path + "', " + msg
		}
		return msg
	}
	under := func(part string) string { return strings.TrimPrefix(path+"/"+part, "/") }
	switch want.Kind() { //nolint:exhaustive // the kinds a body has
	case reflect.Struct:
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil {
			return is("an object")
		}
		for f := range want.Fields() {
			name := f.Tag.Get("json")
			if v, ok := fields[name]; ok {
				if msg := typeMismatch(v, f.Type, under("properties/"+name)); msg != "" {
					return msg
				}
			}
		}
	case reflect.Slice:
		var items []json.RawMessage
		if json.Unmarshal(raw, &items) != nil {
			return is("an array")
		}
		for _, v := range items {
			if msg := typeMismatch(v, want.Elem(), under("items")); msg != "" {
				return msg
			}
		}
	default:
		if json.Unmarshal(raw, reflect.New(want).Interface()) != nil {
			switch want.Kind() { //nolint:exhaustive // the rest are integers
			case reflect.Bool:
				return is("a boolean")
			case reflect.String:
				return is("a string")
			}
			return is("an integer")
		}
	}
	return ""
}
