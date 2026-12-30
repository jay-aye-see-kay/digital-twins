package prdomain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// Environments (card 371, docs/domain-deployments.md#environments): where
// deployments go, by name, and what holds a workflow's job that deploys
// there. One is made by an administrator, or by the first deployment that
// names it. Every rule here is believed, from GitHub's pinned description and
// its documentation; no capture has an environment.

// The environment event types.
const (
	TypeEnvironmentConfigured         eventlog.Type = "environment_configured"
	TypeEnvironmentDeleted            eventlog.Type = "environment_deleted"
	TypeDeploymentBranchPolicyCreated eventlog.Type = "deployment_branch_policy_created"
	TypeDeploymentBranchPolicyUpdated eventlog.Type = "deployment_branch_policy_updated"
	TypeDeploymentBranchPolicyDeleted eventlog.Type = "deployment_branch_policy_deleted"
)

func environmentPayloads() []eventlog.Payload {
	return []eventlog.Payload{
		EnvironmentConfigured{}, EnvironmentDeleted{},
		DeploymentBranchPolicyCreated{}, DeploymentBranchPolicyUpdated{}, DeploymentBranchPolicyDeleted{},
	}
}

// What an environment may have (documented: the create-or-update body, and
// "Environment names are not case sensitive. An environment name may not
// exceed 255 characters").
const (
	MaxEnvironmentName      = 255
	MaxEnvironmentWaitTimer = 43200
	MaxEnvironmentReviewers = 6
)

// BranchPolicy is which branches and tags may deploy to an environment.
type BranchPolicy string

// The policies: any ref, the branches a protection rule covers, or the refs
// that match the environment's own name patterns.
const (
	BranchPolicyAll       BranchPolicy = ""
	BranchPolicyProtected BranchPolicy = "protected_branches"
	BranchPolicyCustom    BranchPolicy = "custom_branch_policies"
)

// PolicyTarget is what a name pattern of an environment is matched with.
type PolicyTarget string

// The targets (the create body's enum; a branch unless told).
const (
	PolicyBranch PolicyTarget = "branch"
	PolicyTag    PolicyTarget = "tag"
)

// Environment refusals, each beside the eventlog sentinel that classifies it.
var (
	// ErrEnvironmentPlan is a protection that the repository's plan doesn't
	// have for a private repository.
	ErrEnvironmentPlan = errors.New("the plan doesn't have this environment protection for a private repository")
	// ErrNoCustomPolicies is a name pattern for an environment whose policy
	// isn't custom_branch_policies (GitHub's 404).
	ErrNoCustomPolicies = errors.New("the environment doesn't take name patterns")
	// ErrEnvironmentUnmodelled is a case no source settles: the twin's
	// refusal, not GitHub's.
	ErrEnvironmentUnmodelled = errors.New("environment not modelled")
)

func unmodelledEnvironment(format string, args ...any) error {
	return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, ErrEnvironmentUnmodelled, fmt.Sprintf(format, args...))
}

// EnvironmentCase is what an ErrEnvironmentUnmodelled is about: what an API
// names in its own refusal.
func EnvironmentCase(err error) string {
	return "environments: " + caseOf(err, ErrEnvironmentUnmodelled)
}

// EnvironmentReviewer is a user, by login, or a team of the repository's
// organisation, by slug, who may approve a job that deploys to an
// environment.
type EnvironmentReviewer struct {
	User string `json:"user,omitempty"`
	Team string `json:"team,omitempty"`
}

// EnvironmentConfigured is an administrator making an environment, or saying
// anew what protects one: all of it, so what the event leaves out the
// environment no longer has (believed: docs/domain-deployments.md, DP13).
// The name is matched ignoring case, and keeps the case it was made with.
type EnvironmentConfigured struct {
	Repo              string                `json:"repo"`
	Name              string                `json:"name"`
	WaitTimer         int                   `json:"wait_timer,omitempty"`
	PreventSelfReview bool                  `json:"prevent_self_review,omitempty"`
	Reviewers         []EnvironmentReviewer `json:"reviewers,omitempty"`
	BranchPolicy      BranchPolicy          `json:"deployment_branch_policy,omitempty"`
}

// EventType implements eventlog.Payload.
func (EnvironmentConfigured) EventType() eventlog.Type { return TypeEnvironmentConfigured }

// EnvironmentDeleted is an administrator deleting an environment, with its
// protections and name patterns. Its deployments stay (believed).
type EnvironmentDeleted struct {
	Repo string `json:"repo"`
	Name string `json:"name"`
}

// EventType implements eventlog.Payload.
func (EnvironmentDeleted) EventType() eventlog.Type { return TypeEnvironmentDeleted }

// DeploymentBranchPolicyCreated is a name pattern added to an environment
// whose policy is custom_branch_policies.
type DeploymentBranchPolicyCreated struct {
	Repo        string       `json:"repo"`
	Environment string       `json:"environment"`
	Name        string       `json:"name"`
	Target      PolicyTarget `json:"type"`
}

// EventType implements eventlog.Payload.
func (DeploymentBranchPolicyCreated) EventType() eventlog.Type {
	return TypeDeploymentBranchPolicyCreated
}

// DeploymentBranchPolicyUpdated is a name pattern, by its ID, given another
// pattern.
type DeploymentBranchPolicyUpdated struct {
	Repo        string `json:"repo"`
	Environment string `json:"environment"`
	Policy      int64  `json:"policy"`
	Name        string `json:"name"`
}

// EventType implements eventlog.Payload.
func (DeploymentBranchPolicyUpdated) EventType() eventlog.Type {
	return TypeDeploymentBranchPolicyUpdated
}

// DeploymentBranchPolicyDeleted is a name pattern, by its ID, removed.
type DeploymentBranchPolicyDeleted struct {
	Repo        string `json:"repo"`
	Environment string `json:"environment"`
	Policy      int64  `json:"policy"`
}

// EventType implements eventlog.Payload.
func (DeploymentBranchPolicyDeleted) EventType() eventlog.Type {
	return TypeDeploymentBranchPolicyDeleted
}

// environment is what the domain keeps of an environment.
type environment struct {
	name              string
	waitTimer         int
	preventSelfReview bool
	reviewers         []EnvironmentReviewer
	policy            BranchPolicy
	patterns          []*namePattern
}

type namePattern struct {
	id     int64
	name   string
	target PolicyTarget
}

func (rs *repoState) environment(name string) *environment {
	i := slices.IndexFunc(rs.environments, func(e *environment) bool { return strings.EqualFold(e.name, name) })
	if i < 0 {
		return nil
	}
	return rs.environments[i]
}

// deployedTo makes the environment a deployment names, if there is none of
// the name yet (believed: as a workflow's job does, documented: "Running a
// workflow that references an environment that does not exist will create an
// environment with the referenced name").
func (rs *repoState) deployedTo(name string) {
	if rs.environment(name) == nil {
		rs.environments = append(rs.environments, &environment{name: name})
	}
}

// environmentAccess is who may configure a repository's environments: an
// administrator, and an App with administration at write, which is its role
// (documented: "Administration" repository permissions (write)).
func (d *Domain) environmentAccess(ev eventlog.Event, repo, name string, mustExist bool) (access, *environment, error) {
	a, err := d.repoAccess(ev, repo, orgdomain.Admin)
	if err != nil {
		return access{}, nil, err
	}
	env := a.rs.environment(name)
	if env == nil && mustExist {
		return access{}, nil, fmt.Errorf("%w: environment %q in %s", eventlog.ErrReference, name, repo)
	}
	return a, env, nil
}

func (p EnvironmentConfigured) check(d *Domain, ev eventlog.Event) error {
	if p.Name == "" || utf8.RuneCountInString(p.Name) > MaxEnvironmentName {
		return fmt.Errorf("%w: an environment's name has 1 to %d characters", eventlog.ErrInvalid, MaxEnvironmentName)
	}
	if p.WaitTimer < 0 || p.WaitTimer > MaxEnvironmentWaitTimer {
		return fmt.Errorf("%w: a wait timer is 0 to %d minutes", eventlog.ErrInvalid, MaxEnvironmentWaitTimer)
	}
	switch p.BranchPolicy {
	case BranchPolicyAll, BranchPolicyProtected, BranchPolicyCustom:
	default:
		return fmt.Errorf("%w: deployment branch policy %q", eventlog.ErrInvalid, p.BranchPolicy)
	}
	a, _, err := d.environmentAccess(ev, p.Repo, p.Name, false)
	if err != nil {
		return err
	}
	if err := checkEnvironmentPlan(a.info, p); err != nil {
		return err
	}
	if len(p.Reviewers) > MaxEnvironmentReviewers {
		return fmt.Errorf("%w: an environment has at most %d reviewers", eventlog.ErrInvalid, MaxEnvironmentReviewers)
	}
	if p.PreventSelfReview && len(p.Reviewers) == 0 {
		return unmodelledEnvironment("prevent_self_review with no reviewers")
	}
	seen := map[EnvironmentReviewer]bool{}
	for _, r := range p.Reviewers {
		key := EnvironmentReviewer{User: fold(r.User), Team: fold(r.Team)}
		switch {
		case (r.User == "") == (r.Team == ""):
			return fmt.Errorf("%w: a reviewer is a user or a team", eventlog.ErrInvalid)
		case seen[key]:
			return unmodelledEnvironment("a reviewer named twice")
		case r.User != "" && (d.org.IsBot(r.User) || !d.org.CanRead(r.User, p.Repo)):
			// "The reviewers must have at least read access to the repository."
			return fmt.Errorf("%w: reviewer %q can't read %s", eventlog.ErrReference, r.User, p.Repo)
		case r.Team != "":
			if _, err := d.org.ReviewTeam(ev.Actor, p.Repo, r.Team); err != nil {
				return fmt.Errorf("reviewer: %w", err)
			}
		}
		seen[key] = true
	}
	return nil
}

// checkEnvironmentPlan is what GitHub's plans have of an environment's
// protections in a private repository (documented, "Deployments and
// environments"): required reviewers and wait timers on Enterprise alone, and
// deployment branches and tags on Pro, Team and Enterprise. A public
// repository has them all. A user's private repository, and an organisation
// whose plan was never told, are unmodelled.
func checkEnvironmentPlan(info orgdomain.RepoInfo, p EnvironmentConfigured) error {
	if !info.Private {
		return nil
	}
	if !info.OwnerIsOrg {
		return unmodelledEnvironment("%s is private and a user's, whose plan the twin doesn't know", info.FullName)
	}
	if info.Plan == "" {
		return unmodelledEnvironment("%s is private and its organisation's plan isn't told (org_plan_set sets it)", info.FullName)
	}
	if info.Plan == orgdomain.PlanFree {
		// "If you are using GitHub Free, environment secrets are only available in public
		// repositories", and no page says that the environment itself is to be had.
		return unmodelledEnvironment("an environment of %s, a private repository of an organisation on the Free plan", info.FullName)
	}
	if (p.WaitTimer > 0 || len(p.Reviewers) > 0) && !orgdomain.PlanQueuesPrivate(info.Plan) {
		return fmt.Errorf("%w: %w: required reviewers and wait timers, for %s on %q", eventlog.ErrNotAllowed, ErrEnvironmentPlan, info.FullName, info.Plan)
	}
	if p.BranchPolicy != BranchPolicyAll && !orgdomain.PlanProtectsPrivate(info.Plan) {
		return fmt.Errorf("%w: %w: deployment branches, for %s on %q", eventlog.ErrNotAllowed, ErrEnvironmentPlan, info.FullName, info.Plan)
	}
	return nil
}

func (p EnvironmentConfigured) apply(d *Domain, ev eventlog.Event) {
	defer d.environmentChanged(d.state(p.Repo), ev.At)
	rs := d.state(p.Repo)
	env := rs.environment(p.Name)
	if env == nil {
		env = &environment{name: p.Name}
		rs.environments = append(rs.environments, env)
	}
	env.waitTimer, env.preventSelfReview, env.reviewers = p.WaitTimer, p.PreventSelfReview, slices.Clone(p.Reviewers)
	if env.policy != p.BranchPolicy && env.policy == BranchPolicyCustom {
		env.patterns = nil // with the policy that had them (twin, DP14)
	}
	env.policy = p.BranchPolicy
}

func (p EnvironmentDeleted) check(d *Domain, ev eventlog.Event) error {
	_, _, err := d.environmentAccess(ev, p.Repo, p.Name, true)
	return err
}

func (p EnvironmentDeleted) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	rs.environments = slices.DeleteFunc(rs.environments, func(e *environment) bool { return strings.EqualFold(e.name, p.Name) })
	d.environmentChanged(rs, ev.At)
}

func (e *environment) pattern(id int64) *namePattern {
	i := slices.IndexFunc(e.patterns, func(n *namePattern) bool { return n.id == id })
	if i < 0 {
		return nil
	}
	return e.patterns[i]
}

// checkPattern checks a name pattern an environment is to have: one that
// File.fnmatch can match a ref's name with, which it hasn't got for that
// target (GitHub's 303 for one it has).
func (e *environment) checkPattern(name string, target PolicyTarget, but int64) error {
	if err := ValidPattern(name); err != nil {
		return err
	}
	if slices.ContainsFunc(e.patterns, func(n *namePattern) bool { return n.name == name && n.target == target && n.id != but }) {
		return fmt.Errorf("%w: the name pattern %q of environment %s", eventlog.ErrExists, name, e.name)
	}
	return nil
}

func (p DeploymentBranchPolicyCreated) check(d *Domain, ev eventlog.Event) error {
	if p.Target != PolicyBranch && p.Target != PolicyTag {
		return fmt.Errorf("%w: a name pattern is of a branch or a tag, not %q", eventlog.ErrInvalid, p.Target)
	}
	_, env, err := d.environmentAccess(ev, p.Repo, p.Environment, true)
	if err != nil {
		return err
	}
	if env.policy != BranchPolicyCustom {
		return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, ErrNoCustomPolicies, env.name)
	}
	return env.checkPattern(p.Name, p.Target, 0)
}

func (p DeploymentBranchPolicyCreated) apply(d *Domain, ev eventlog.Event) {
	if env := d.state(p.Repo).environment(p.Environment); env != nil {
		env.patterns = append(env.patterns, &namePattern{id: ev.Seq, name: p.Name, target: p.Target})
	}
}

func (d *Domain) patternAccess(ev eventlog.Event, repo, name string, id int64) (*environment, *namePattern, error) {
	_, env, err := d.environmentAccess(ev, repo, name, true)
	if err != nil {
		return nil, nil, err
	}
	n := env.pattern(id)
	if n == nil {
		return nil, nil, fmt.Errorf("%w: name pattern %d of environment %s", eventlog.ErrReference, id, env.name)
	}
	return env, n, nil
}

func (p DeploymentBranchPolicyUpdated) check(d *Domain, ev eventlog.Event) error {
	env, n, err := d.patternAccess(ev, p.Repo, p.Environment, p.Policy)
	if err != nil {
		return err
	}
	return env.checkPattern(p.Name, n.target, n.id)
}

func (p DeploymentBranchPolicyUpdated) apply(d *Domain, _ eventlog.Event) {
	if env := d.state(p.Repo).environment(p.Environment); env != nil {
		if n := env.pattern(p.Policy); n != nil {
			n.name = p.Name
		}
	}
}

func (p DeploymentBranchPolicyDeleted) check(d *Domain, ev eventlog.Event) error {
	_, _, err := d.patternAccess(ev, p.Repo, p.Environment, p.Policy)
	return err
}

func (p DeploymentBranchPolicyDeleted) apply(d *Domain, _ eventlog.Event) {
	if env := d.state(p.Repo).environment(p.Environment); env != nil {
		env.patterns = slices.DeleteFunc(env.patterns, func(n *namePattern) bool { return n.id == p.Policy })
	}
}
