package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/go-faster/jx"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rulewrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The writes of a repository's rulesets (card 227,
// docs/rulesets.md#reading-and-writing). A body is read into a
// rulewrite.RulesetChange (rulesetChange), whole and faithfully, whether or not
// the twin has built what it asks for: what it hasn't is the domain's refusal,
// a 501 naming it.

// writesRuleset finds the repository for a write, or answers why it can't, in
// branch protection's order.
func (s *service) writesRuleset(ctx context.Context, x *exchange, v auth.Viewer, owner, name string) (orgproj.Repo, error) {
	if err := s.writeGate(x, v); err != nil {
		return orgproj.Repo{}, err
	}
	r, err := s.repo(ctx, x, v, owner, name)
	if err != nil {
		return orgproj.Repo{}, err
	}
	if err := s.administers(ctx, x, r, true); err != nil {
		return orgproj.Repo{}, err
	}
	if r.Archived {
		return orgproj.Repo{}, x.fail(http.StatusForbidden, msgArchived)
	}
	return r, s.planHasRulesets(ctx, x, r)
}

// ReposCreateRepoRuleset is POST /repos/{owner}/{repo}/rulesets: 201 with the
// ruleset.
func (s *service) ReposCreateRepoRuleset(ctx context.Context, req jx.Raw, params oas.ReposCreateRepoRulesetParams) (oas.ReposCreateRepoRulesetRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.writesRuleset(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	change, err := s.rulesetChange(ctx, x, v, r, req, prproj.Ruleset{})
	if err != nil {
		return nil, err
	}
	switch {
	case change.Name == nil:
		return nil, x.validationFailed(invalidRequest + `"name" wasn't supplied.`)
	case change.Enforcement == nil:
		return nil, x.validationFailed(invalidRequest + `"enforcement" wasn't supplied.`)
	}
	create := rulewrite.CreateRuleset(r.FullName(), change)
	if _, err := s.ruleObjs(ctx, x, v, r, create.Ruleset.Rules); err != nil {
		return nil, err // what the answer couldn't show, before anything is written
	}
	ev, err := s.commandEvent(x, v, create, s.rulesetRefusals(ctx, x, create.Ruleset))
	if err != nil {
		return nil, err
	}
	err = s.writtenRuleset(ctx, x, v, r, int(ev.Seq))
	if x.text != nil {
		x.text.status = http.StatusCreated
	}
	return nil, err
}

// ReposUpdateRepoRuleset is PUT /repos/{owner}/{repo}/rulesets/{ruleset_id}: 200
// with the ruleset. What the body leaves out stays (R15), and one that leaves
// the ruleset as it is records nothing (inferred).
func (s *service) ReposUpdateRepoRuleset(ctx context.Context, req jx.Raw, params oas.ReposUpdateRepoRulesetParams) (oas.ReposUpdateRepoRulesetRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.writesRuleset(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	was, err := s.rulesetByID(ctx, x, v, r, params.RulesetID)
	if err != nil {
		return nil, err
	}
	change, err := s.rulesetChange(ctx, x, v, r, req, was)
	if err != nil {
		return nil, err
	}
	edit, err := rulewrite.EditRuleset(r.FullName(), was, change)
	if err != nil {
		return nil, fmt.Errorf("ruleset: %w", err)
	}
	if edited, ok := edit.(prdomain.RepositoryRulesetEdited); ok {
		if _, err := s.ruleObjs(ctx, x, v, r, edited.Ruleset.Rules); err != nil {
			return nil, err
		}
		if err := s.command(x, v, edited, s.rulesetRefusals(ctx, x, edited.Ruleset)); err != nil {
			return nil, err
		}
	}
	return nil, s.writtenRuleset(ctx, x, v, r, params.RulesetID)
}

// ReposDeleteRepoRuleset is DELETE
// /repos/{owner}/{repo}/rulesets/{ruleset_id}: 204.
func (s *service) ReposDeleteRepoRuleset(ctx context.Context, params oas.ReposDeleteRepoRulesetParams) (oas.ReposDeleteRepoRulesetRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.writesRuleset(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	was, err := s.rulesetByID(ctx, x, v, r, params.RulesetID)
	if err != nil {
		return nil, err
	}
	if err := s.command(x, v, prdomain.RepositoryRulesetDeleted{Repo: r.FullName(), ID: was.ID}, refusals{}); err != nil {
		return nil, err
	}
	return &oas.ReposDeleteRepoRulesetNoContent{}, nil
}

// writtenRuleset answers a write with the ruleset as whoever wrote it sees it.
// It has no current_user_can_bypass, which is the read's alone.
func (s *service) writtenRuleset(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, id int) error {
	rs, err := s.rulesetByID(ctx, x, v, r, id)
	if err != nil {
		return err
	}
	o, err := s.rulesetObj(ctx, x, v, r, rs, rulesetShown{bypassActors: true})
	return x.writeObj(o, err)
}

// rulesetRefusals answer the domain refusing a ruleset. s.writesRuleset has
// answered who, which repository and the plan.
func (s *service) rulesetRefusals(ctx context.Context, x *exchange, set prdomain.Ruleset) refusals {
	named := func(err error) error {
		return x.notImplemented("GitHub's answer to a ruleset with this: " + err.Error())
	}
	invalid := func(msg string) error {
		x.problem = &problem{status: http.StatusUnprocessableEntity, message: msgValidationFailed, docs: x.op.docs, errorTexts: []string{msg}}
		return ErrProblem
	}
	return refusals{cases: []refusalCase{
		{err: prdomain.ErrRulesetUnmodelled, detail: x.unmodelledRuleset},
		{err: eventlog.ErrExists, answer: func() error { return invalid(rulewrite.MsgRulesetName) }},
		{err: prdomain.ErrTooManyRulesets, answer: func() error { return invalid(rulewrite.MsgTooManyRulesets) }},
		{err: prdomain.ErrQueueWildcard, answer: func() error { return invalid(rulewrite.MsgQueueWildcard) }},
		{err: prdomain.ErrQueueUnavailable, answer: func() error { return invalid(rulewrite.MsgQueueUnavailable) }},
		{err: prdomain.ErrBypassAppNotInstalled, detail: func(err error) error {
			slug, ok := rulewrite.BypassAppOf(err, set)
			if !ok {
				return named(err)
			}
			a, err := s.reader.AppBySlug(ctx, slug)
			if err != nil {
				return fmt.Errorf("bypass actor: %w", err)
			}
			return invalid(rulewrite.MsgBypassApp(a.Name))
		}},
		{err: eventlog.ErrReference, detail: named}, // an App that isn't there, of a required check
		{err: eventlog.ErrInvalid, detail: named},   // a value the documents rule out
	}}
}

// rulesetBody is a ruleset's body, for the schema check of its types
// (typeMismatch). Its rules' parameters are read one type at a time (ruleFrom).
type rulesetBody struct {
	Name        string            `json:"name"`
	Target      string            `json:"target"`
	Enforcement string            `json:"enforcement"`
	Bypass      []bypassActorBody `json:"bypass_actors"`
	Conditions  conditionsBody    `json:"conditions"`
	Rules       []struct {
		Type string `json:"type"`
	} `json:"rules"`
}

type bypassActorBody struct {
	ID   *int64  `json:"actor_id"`
	Type string  `json:"actor_type"`
	Mode *string `json:"bypass_mode"`
}

type conditionsBody struct {
	RefName struct {
		Include []string `json:"include"`
		Exclude []string `json:"exclude"`
	} `json:"ref_name"`
}

// rulesetChange reads the body of a POST or a PUT. was is the ruleset a PUT
// changes. A type that is wrong is GitHub's schema check's 422 (W, as branch
// protection's); a null, a key beneath the top level that GitHub's description
// doesn't have, and anything wrong inside a rule are refused by name. A key at
// the top that isn't a write's is ignored, as on every operation: clients send
// back what they read.
func (s *service) rulesetChange(ctx context.Context, x *exchange, v auth.Viewer, repo orgproj.Repo, raw jx.Raw, was prproj.Ruleset) (rulewrite.RulesetChange, error) {
	var out rulewrite.RulesetChange
	if len(raw) == 0 { // a PUT's body is optional
		return out, nil
	}
	if msg := typeMismatch(json.RawMessage(raw), reflect.TypeFor[rulesetBody](), ""); msg != "" {
		return out, x.validationFailed(invalidRequest + msg)
	}
	var given map[string]json.RawMessage
	if err := json.Unmarshal(raw, &given); err != nil {
		return out, fmt.Errorf("ruleset: %w", err)
	}
	if given == nil {
		return out, x.nullIn("the body")
	}
	for _, key := range []string{fieldName, keyTarget, keyEnforcement, keyBypassActors, keyConditions, keyRules} {
		value, ok := given[key]
		if !ok {
			continue
		}
		if at := nullAt(value, key); at != "" {
			return out, x.nullIn(at)
		}
		var err error
		switch key {
		case fieldName:
			out.Name, err = strictly[string](x, value, key)
		case keyTarget:
			out.Target, err = strictly[prdomain.RulesetTarget](x, value, key)
		case keyEnforcement:
			out.Enforcement, err = strictly[prdomain.Enforcement](x, value, key)
		case keyConditions:
			var c *conditionsBody
			if c, err = strictly[conditionsBody](x, value, key); err == nil {
				out.Conditions = &rulewrite.RefConditions{Include: c.RefName.Include, Exclude: c.RefName.Exclude}
			}
		case keyBypassActors:
			out.Bypass, err = s.bypassFrom(ctx, x, v, repo, value, was)
		case keyRules:
			out.Rules, err = s.rulesFrom(ctx, x, v, repo, value)
		}
		if err != nil {
			return rulewrite.RulesetChange{}, err
		}
	}
	return out, nil
}

func (x *exchange) nullIn(at string) error {
	return x.notImplemented("GitHub's answer to a ruleset with a null, " + at)
}

// nullAt is where the first null in a value is, "" for none. An actor_id may be
// one: the description says so.
func nullAt(raw json.RawMessage, at string) string {
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return ""
	}
	return nullUnder(value, at)
}

func nullUnder(value any, at string) string {
	switch value := value.(type) {
	case nil:
		return at
	case []any:
		for i, item := range value {
			if found := nullUnder(item, fmt.Sprintf("%s[%d]", at, i)); found != "" {
				return found
			}
		}
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(value)) {
			if key == "actor_id" {
				continue
			}
			if found := nullUnder(value[key], at+"."+key); found != "" {
				return found
			}
		}
	}
	return ""
}

// strictly decodes part of a ruleset, refusing by name a key it doesn't know: to
// ignore one would leave out something it was asked to hold.
func strictly[T any](x *exchange, raw json.RawMessage, what string) (*T, error) {
	var out T
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		return nil, x.notImplemented("GitHub's answer to a ruleset with these " + what + ": " + err.Error())
	}
	return &out, nil
}

// bypassFrom reads bypass_actors. One that is on the ruleset already is taken as
// it stands, whoever can see it.
func (s *service) bypassFrom(ctx context.Context, x *exchange, v auth.Viewer, repo orgproj.Repo, raw json.RawMessage, was prproj.Ruleset) (*[]prdomain.BypassActor, error) {
	sent, err := strictly[[]bypassActorBody](x, raw, keyBypassActors)
	if err != nil {
		return nil, err
	}
	out := make([]prdomain.BypassActor, len(*sent))
	for i, b := range *sent {
		if out[i], err = s.bypassActor(ctx, x, v, repo, b, was); err != nil {
			return nil, err
		}
		out[i].Mode = prdomain.BypassMode(orDefault(b.Mode, string(prdomain.BypassAlways))) // the description's default
	}
	return &out, nil
}

// bypassActor is who a bypass actor is. One there is no such actor for is
// refused by name (R5).
func (s *service) bypassActor(ctx context.Context, x *exchange, v auth.Viewer, repo orgproj.Repo, b bypassActorBody, was prproj.Ruleset) (prdomain.BypassActor, error) {
	var out prdomain.BypassActor
	switch b.Type {
	case actorOrgAdmin: // whose actor_id is ignored
		out.OrgAdmins = true
		return out, nil
	case actorDeployKey: // whose actor_id should be null
		out.DeployKeys = true
		return out, nil
	}
	if b.ID == nil {
		return out, x.notImplemented(fmt.Sprintf("GitHub's answer to a bypass actor of the type %q without an actor_id", b.Type))
	}
	for i, had := range was.Says.Bypass {
		if was.BypassIDs[i] == *b.ID && *b.ID != 0 && bypassActorType(had) == b.Type {
			return had, nil
		}
	}
	switch b.Type {
	case actorRole:
		for _, r := range prdomain.RulesetRoles() {
			if r.ID == *b.ID {
				out.Role = r.Role
				return out, nil
			}
		}
		return out, x.noActor(b.Type, *b.ID)
	case actorUser, actorTeam:
		who, err := s.personOrTeam(ctx, x, v, repo, b.Type, *b.ID)
		if b.Type == actorTeam {
			out.Team = who
		} else {
			out.User = who
		}
		return out, err
	case actorApp:
		a, err := s.reader.AppByID(ctx, *b.ID)
		if errors.Is(err, orgproj.ErrNotFound) {
			return out, x.noActor(b.Type, *b.ID)
		}
		if err != nil {
			return out, fmt.Errorf("bypass actor: %w", err)
		}
		out.App = a.Slug
		return out, nil
	}
	return out, x.notImplemented(fmt.Sprintf("GitHub's answer to a bypass actor of the type %q", b.Type))
}

func (x *exchange) noActor(kind string, id int64) error {
	return x.notImplemented(fmt.Sprintf("GitHub's answer to a ruleset that names the %s %d, which the twin doesn't have or the caller can't see (R5)", kind, id))
}

// personOrTeam is a user's login or a team's slug by ID. A team is one of the
// repository's organisation that the viewer can see.
func (s *service) personOrTeam(ctx context.Context, x *exchange, v auth.Viewer, repo orgproj.Repo, kind string, id int64) (string, error) {
	var name string
	var err error
	if kind == actorTeam {
		var t orgproj.Team
		if t, err = s.reader.TeamByID(ctx, v, id); err == nil && t.Org.ID != repo.Owner.ID {
			return "", x.noActor(kind, id)
		}
		name = t.Slug
	} else {
		var u orgproj.Account
		u, err = s.reader.AccountByID(ctx, id, orgproj.KindUser)
		name = u.Login
	}
	if errors.Is(err, orgproj.ErrNotFound) {
		return "", x.noActor(kind, id)
	}
	if err != nil {
		return "", fmt.Errorf("a ruleset's %s: %w", kind, err)
	}
	return name, nil
}

// ruleBody is a rule as the APIs send one.
type ruleBody struct {
	Type       string          `json:"type"`
	Parameters json.RawMessage `json:"parameters"`
}

// The parameters of the three types that have them. nil is left out.
type (
	pullRequestBody struct {
		Methods       []gitmodel.MergeMethod `json:"allowed_merge_methods"`
		DismissStale  *bool                  `json:"dismiss_stale_reviews_on_push"`
		Dismissal     *dismissalBody         `json:"dismissal_restriction"`
		CodeOwners    *bool                  `json:"require_code_owner_review"`
		ExtraApproval *bool                  `json:"require_extra_approval_for_unattributed_changes"`
		LastPush      *bool                  `json:"require_last_push_approval"`
		Approvals     *int                   `json:"required_approving_review_count"`
		Conversations *bool                  `json:"required_review_thread_resolution"`
		Reviewers     []json.RawMessage      `json:"required_reviewers"`
	}
	dismissalBody struct {
		Enabled *bool `json:"enabled"`
		Allowed []struct {
			ID   *int64 `json:"id"`
			Type string `json:"type"`
		} `json:"allowed_actors"`
	}
	ruleChecksBody struct {
		NotOnCreate *bool `json:"do_not_enforce_on_create"`
		Required    []struct {
			Context *string `json:"context"`
			AppID   *int64  `json:"integration_id"`
		} `json:"required_status_checks"`
		Strict *bool `json:"strict_required_status_checks_policy"`
	}
	updateBody struct {
		FetchAndMerge *bool `json:"update_allows_fetch_and_merge"`
	}
)

// missingParameter refuses by name a rule without a parameter GitHub's
// description requires of it (R43).
func (x *exchange) missingParameter(rule, parameter string) error {
	return x.notImplemented(fmt.Sprintf("GitHub's answer to the rule %s without %s (R43)", rule, parameter))
}

func (s *service) rulesFrom(ctx context.Context, x *exchange, v auth.Viewer, repo orgproj.Repo, raw json.RawMessage) (*prdomain.RulesetRules, error) {
	var sent []json.RawMessage
	if err := json.Unmarshal(raw, &sent); err != nil {
		return nil, fmt.Errorf("rules: %w", err)
	}
	list := make([]rulewrite.Rule, len(sent))
	for i, one := range sent {
		b, err := strictly[ruleBody](x, one, keyRules)
		if err != nil {
			return nil, err
		}
		if list[i], err = s.ruleParameters(ctx, x, v, repo, *b); err != nil {
			return nil, err
		}
	}
	rules, err := rulewrite.Rules(list)
	if errors.Is(err, rulewrite.ErrRuleTwice) {
		return nil, x.notImplemented(err.Error() + " (R12)")
	}
	if err != nil {
		return nil, fmt.Errorf("rules: %w", err)
	}
	return &rules, nil
}

// ruleParameters is a rule with its parameters. One of a type the twin has no
// model of keeps its type alone, by which the domain refuses it.
func (s *service) ruleParameters(ctx context.Context, x *exchange, v auth.Viewer, repo orgproj.Repo, b ruleBody) (rulewrite.Rule, error) {
	out := rulewrite.Rule{Type: b.Type}
	what := "parameters of the rule " + b.Type
	var err error
	switch b.Type {
	case "":
		return out, x.notImplemented("GitHub's answer to a rule without a type")
	case rulewrite.RulePullRequest:
		if b.Parameters == nil {
			return out, x.missingParameter(b.Type, "parameters")
		}
		var p *pullRequestBody
		if p, err = strictly[pullRequestBody](x, b.Parameters, what); err == nil {
			out.PullRequest, err = s.pullRequestRule(ctx, x, v, repo, *p)
		}
	case rulewrite.RuleChecks:
		if b.Parameters == nil {
			return out, x.missingParameter(b.Type, "parameters")
		}
		var c *ruleChecksBody
		if c, err = strictly[ruleChecksBody](x, b.Parameters, what); err == nil {
			out.Checks, err = x.ruleChecks(*c)
		}
	case rulewrite.RuleUpdate:
		out.Update = &prdomain.UpdateRule{}
		if b.Parameters == nil { // which the description lets it leave out
			return out, nil
		}
		var u *updateBody
		if u, err = strictly[updateBody](x, b.Parameters, what); err == nil {
			out.Update.FetchAndMerge = u.FetchAndMerge
			if u.FetchAndMerge == nil {
				err = x.missingParameter(b.Type, "update_allows_fetch_and_merge")
			}
		}
	case rulewrite.RuleMergeQueue:
		if b.Parameters == nil {
			return out, x.missingParameter(b.Type, "parameters")
		}
		var q *mergeQueueBody
		if q, err = strictly[mergeQueueBody](x, b.Parameters, what); err == nil {
			out.MergeQueue, err = x.mergeQueueRule(*q)
		}
	case rulewrite.RuleDeletion, rulewrite.RuleNonFastForward, rulewrite.RuleLinearHistory, rulewrite.RuleSignatures, rulewrite.RuleCreation:
		if b.Parameters != nil {
			_, err = strictly[struct{}](x, b.Parameters, what)
		}
	}
	return out, err
}

func (s *service) pullRequestRule(ctx context.Context, x *exchange, v auth.Viewer, repo orgproj.Repo, b pullRequestBody) (*prdomain.PullRequestRule, error) {
	for _, p := range []struct {
		name string
		sent bool
	}{
		{"dismiss_stale_reviews_on_push", b.DismissStale != nil},
		{"require_code_owner_review", b.CodeOwners != nil},
		{"require_last_push_approval", b.LastPush != nil},
		{fieldApprovals, b.Approvals != nil},
		{"required_review_thread_resolution", b.Conversations != nil},
	} {
		if !p.sent {
			return nil, x.missingParameter(rulewrite.RulePullRequest, p.name)
		}
	}
	out := &prdomain.PullRequestRule{
		Reviews:       prdomain.ReviewRule{Approvals: *b.Approvals, DismissStale: *b.DismissStale, CodeOwners: *b.CodeOwners, LastPush: *b.LastPush},
		Conversations: *b.Conversations, Methods: b.Methods, ExtraApproval: b.ExtraApproval,
	}
	if len(b.Reviewers) > 0 { // an empty list asks for nobody, as one left out (R44)
		out.RequiredReviewers = b.Reviewers
	}
	if b.Dismissal == nil {
		return out, nil
	}
	var err error
	out.Reviews.Dismissers, err = s.dismissersFrom(ctx, x, v, repo, *b.Dismissal)
	return out, err
}

// mergeQueueBody is merge_queue's parameters, all of them required.
type mergeQueueBody struct {
	CheckTimeout *int                      `json:"check_response_timeout_minutes"`
	Grouping     prdomain.GroupingStrategy `json:"grouping_strategy"`
	MaxBuild     *int                      `json:"max_entries_to_build"`
	MaxMerge     *int                      `json:"max_entries_to_merge"`
	Method       string                    `json:"merge_method"`
	MinMerge     *int                      `json:"min_entries_to_merge"`
	MinMergeWait *int                      `json:"min_entries_to_merge_wait_minutes"`
}

func (x *exchange) mergeQueueRule(b mergeQueueBody) (*prdomain.MergeQueueRule, error) {
	for _, p := range []struct {
		name string
		sent bool
	}{
		{"check_response_timeout_minutes", b.CheckTimeout != nil},
		{"grouping_strategy", b.Grouping != ""},
		{"max_entries_to_build", b.MaxBuild != nil},
		{"max_entries_to_merge", b.MaxMerge != nil},
		{fieldMergeMethod, b.Method != ""},
		{"min_entries_to_merge", b.MinMerge != nil},
		{"min_entries_to_merge_wait_minutes", b.MinMergeWait != nil},
	} {
		if !p.sent {
			return nil, x.missingParameter(rulewrite.RuleMergeQueue, p.name)
		}
	}
	method := gitmodel.MergeMethod(strings.ToLower(b.Method))
	if strings.ToUpper(b.Method) != b.Method { // the domain refuses any other word
		return nil, x.notImplemented(fmt.Sprintf("GitHub's answer to the merge_method %q of the rule merge_queue", b.Method))
	}
	return &prdomain.MergeQueueRule{
		Method: method, Grouping: b.Grouping, MaxBuild: *b.MaxBuild, MinMerge: *b.MinMerge,
		MinMergeWait: *b.MinMergeWait, MaxMerge: *b.MaxMerge, CheckTimeout: *b.CheckTimeout,
	}, nil
}

// dismissersFrom reads dismissal_restriction: nil when it is off, which is the
// same as leaving it out.
func (s *service) dismissersFrom(ctx context.Context, x *exchange, v auth.Viewer, repo orgproj.Repo, b dismissalBody) (*prdomain.ActorList, error) {
	switch {
	case b.Enabled == nil:
		return nil, x.missingParameter(rulewrite.RulePullRequest, "dismissal_restriction.enabled")
	case !*b.Enabled && len(b.Allowed) > 0:
		return nil, x.notImplemented("what GitHub keeps of a dismissal_restriction's allowed_actors when it isn't enabled (R45)")
	case !*b.Enabled:
		return nil, nil //nolint:nilnil // no list and no error: no restriction
	}
	out := &prdomain.ActorList{}
	for _, a := range b.Allowed {
		switch {
		case a.ID == nil:
			return nil, x.missingParameter(rulewrite.RulePullRequest, "an id for each of allowed_actors")
		case a.Type == actorInstallation:
			return nil, x.dismisserApp()
		case a.Type != actorUser && a.Type != actorTeam:
			return nil, x.notImplemented(fmt.Sprintf("someone of the type %q among a ruleset's allowed_actors (R42)", a.Type))
		}
		name, err := s.personOrTeam(ctx, x, v, repo, a.Type, *a.ID)
		if err != nil {
			return nil, err
		}
		if a.Type == actorTeam {
			out.Teams = append(out.Teams, name)
		} else {
			out.Users = append(out.Users, name)
		}
	}
	return out, nil
}

// ruleChecks reads required_status_checks. A check without an integration_id is
// any source's: unlike branch protection's, GitHub documents no App it picks.
func (x *exchange) ruleChecks(b ruleChecksBody) (*prdomain.RulesetChecks, error) {
	switch {
	case b.Required == nil:
		return nil, x.missingParameter(rulewrite.RuleChecks, "required_status_checks")
	case b.Strict == nil:
		return nil, x.missingParameter(rulewrite.RuleChecks, "strict_required_status_checks_policy")
	}
	out := &prdomain.RulesetChecks{Strict: *b.Strict, NotOnCreate: b.NotOnCreate, Required: make([]prdomain.RequiredCheck, len(b.Required))}
	for i, c := range b.Required {
		if c.Context == nil {
			return nil, x.missingParameter(rulewrite.RuleChecks, "a context for each check")
		}
		out.Required[i] = prdomain.RequiredCheck{Context: *c.Context, AppID: c.AppID}
	}
	return out, nil
}
