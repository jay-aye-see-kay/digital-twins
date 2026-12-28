package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// Webhook payloads (docs/webhooks.md#payloads): the objects REST serves, made
// by the same code, as the App's installation reads them, or for a repository's
// or an organisation's own webhook its owner (open question W90), in 2022-11-28 (open
// question W2), in the envelope of a webhook.

// payloadBuilder makes one webhook event's own members, in GitHub's order: a
// check_run event's is check_run. The frame around it (service.payload) adds
// action and sender, to an event about a repository or an organisation the
// repository, organization and, for an App, installation members.
//
// x is a request nobody made: its viewer and credential are p.Credential's,
// so s's representations answer as a GET with that installation's token would.
// What the twin can't render is x.notImplemented, which withholds the
// delivery with the reason; any other error breaks the twin.
type payloadBuilder func(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error)

// actionEdited is the action whose payload has changes.
const actionEdited = "edited"

// payloadBuilders are the events whose payloads are built, each in its own
// payload_<event>.go. The comments keep the lines apart, so that two cards
// adding theirs don't conflict.
func payloadBuilders() map[string]payloadBuilder {
	return map[string]payloadBuilder{
		// installation: about the App, so without a repository.
		"installation": installationPayload,
		// installation_repositories: likewise.
		"installation_repositories": installationRepositoriesPayload,
		// ping: about the hook itself.
		"ping": pingPayload,
		// pull_request: the pull request as its own GET has it.
		"pull_request": pullRequestPayload,
		// merge_group: a merge queue's group, by its commit and its branch.
		"merge_group": mergeGroupPayload,
		// pull_request_review: the review, and the pull request as a list has it.
		"pull_request_review": pullRequestReviewPayload,
		// pull_request_review_comment: likewise.
		"pull_request_review_comment": pullRequestReviewCommentPayload,
		// pull_request_review_thread: likewise, with the thread's comments.
		"pull_request_review_thread": pullRequestReviewThreadPayload,
		// issue_comment: the comment, and its issue as the issue's GET has it.
		"issue_comment": issueCommentPayload,
		// commit_comment: the comment as its own GET has it.
		"commit_comment": commitCommentPayload,
		// check_run: the run as its own GET has it, with its suite.
		"check_run": checkRunPayload,
		// check_suite: the suite, without the repository it is beside.
		"check_suite": checkSuitePayload,
		// workflow_job: the job as its own GET has it.
		"workflow_job": workflowJobPayload,
		// workflow_run: likewise the run, with its workflow beside it.
		workflowRunEvent: workflowRunPayload,
		// workflow_dispatch: what was asked for.
		"workflow_dispatch": workflowDispatchPayload,
		// repository_dispatch: likewise, as its sender has it.
		"repository_dispatch": repositoryDispatchPayload,
		// push: a ref, and the commits it moved over, in a shape of its own.
		"push": pushPayload,
		// status: the status, with its commit and the branches that have it.
		"status": commitStatusPayload,
		// deployment: the deployment as its own GET has it.
		eventDeployment: deploymentPayload,
		// deployment_status: likewise, with the status.
		"deployment_status": deploymentPayload,
		// branch_protection_rule: the rule in a shape of its own, and what an edit changed.
		"branch_protection_rule": branchProtectionRulePayload,
		// registry_package: a published version in its package, in a shape of the webhook's own.
		"registry_package": registryPackagePayload,
		// package: likewise, by its other name.
		"package": registryPackagePayload,
		// repository_ruleset: the ruleset as its own GET has it, and what an edit changed.
		"repository_ruleset": repositoryRulesetPayload,
		// issues: the issue as its own GET has it, and what the action adds.
		"issues": issuesPayload,
		// sub_issues: the sub-issue and its parent, each as its own GET has it.
		"sub_issues": subIssuesPayload,
		// issue_dependencies: likewise the blocked issue and the one that blocks it.
		"issue_dependencies": issueDependenciesPayload,
		// label: the label as its own GET has it, and what an edit changed.
		"label": labelPayload,
		// milestone: likewise the milestone.
		"milestone": milestonePayload,
		// repository: the repository is the envelope's; an edit has what it changed.
		subjectRepository: repositoryPayload,
		// public: nothing beside the envelope.
		"public": repositoryPayload,
		// fork: the fork, beside the repository it is of.
		"fork": forkPayload,
		// create: a branch or tag by its short name.
		"create": refPayload,
		// delete: likewise.
		"delete": refPayload,
		// release: the release as its own GET has it, and what an edit changed.
		"release": releasePayload,
		// star: when it was made.
		"star": starPayload,
		// watch: nothing beside the envelope.
		"watch": repositoryPayload,
		// organization: an invitation, or a membership as its own GET has it.
		"organization": organizationPayload,
		// team: the team, and what an edit changed.
		"team": teamPayload,
		// membership: who, and the team.
		"membership": membershipPayload,
		// team_add: the team, beside the repository it is given to.
		"team_add": teamPayload,
		// member: the collaborator, and what they may do.
		"member": memberPayload,
		// org_block: who.
		"org_block": orgBlockPayload,
	}
}

// Payloads renders webhook payloads: the webhook.Renderer a twin is given.
type Payloads struct{ api string }

var _ webhook.Renderer = (*Payloads)(nil)

// NewPayloads returns the renderer. origin is where the payloads' API URLs
// are rooted, such as http://127.0.0.1:8080: where the consumer reaches the
// twin, since a payload has no request to take it from.
func NewPayloads(origin string) *Payloads {
	return &Payloads{api: strings.TrimSuffix(origin, "/")}
}

// Render implements webhook.Renderer.
func (r *Payloads) Render(ctx context.Context, w webhook.World, p webhook.Payload) (json.RawMessage, string, error) {
	build, ok := payloadBuilders()[p.Event]
	if !ok {
		return nil, "", fmt.Errorf("%w: no payload builder for %s", ErrRepresentation, p.Event)
	}
	x := &exchange{
		op: operation{id: "webhook " + p.Event}, version: Version20221128, api: r.api,
		viewer: p.Credential.Viewer, cred: p.Credential,
	}
	ctx = context.WithValue(auth.WithCredential(ctx, p.Credential), exchangeKey{}, x)
	// No writer and no random source: a payload that reached for one would be
	// a bug, and fails as one.
	s := &service{reader: w.Orgs, pulls: w.Pulls, packages: w.Packages, clock: momentClock{p.At}}
	o, err := s.payload(ctx, x, p, build)
	if errors.Is(err, ErrProblem) && x.problem.status == http.StatusNotImplemented {
		return nil, strings.TrimPrefix(x.problem.message, "not implemented: "), nil
	}
	if errors.Is(err, ErrProblem) {
		return nil, "", fmt.Errorf("%w: answered %d %s", ErrRepresentation, x.problem.status, x.problem.message)
	}
	if err != nil {
		return nil, "", err
	}
	body, err := json.Marshal(o)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrRepresentation, err)
	}
	return body, "", nil
}

// payload puts an event's members in the envelope, in the order of GitHub's
// published payloads (believed; nothing should depend on it).
func (s *service) payload(ctx context.Context, x *exchange, p webhook.Payload, build payloadBuilder) (*obj, error) {
	sender, err := s.payloadSender(ctx, x, p.Sender)
	if err != nil {
		return nil, err
	}
	own, err := build(ctx, s, x, p)
	if err != nil {
		return nil, err
	}
	o := newObj().setIf(p.Action != "", "action", p.Action)
	for _, k := range own.keys {
		o.set(k, own.vals[k])
	}
	switch {
	case p.Repo != 0:
		err = s.payloadRepo(ctx, x, p, o)
	case p.Org != "":
		err = s.payloadOrg(ctx, x, p.Org, o)
	default: // about the App itself
		return o.set("sender", sender), nil
	}
	if err != nil {
		return nil, err
	}
	o.set("sender", sender)
	if p.Installation == nil {
		return o, nil
	}
	return o.set("installation", newObj().set("id", p.Installation.ID).set("node_id", ids.InstallationNode(p.Installation.ID))), nil
}

// payloadRepo sets a payload's repository, and its organisation if it is one's.
// The repository is REST's as a list shows it, without the viewer's
// permissions, as a payload has no viewer; a push has its own variant.
func (s *service) payloadRepo(ctx context.Context, x *exchange, p webhook.Payload, o *obj) error {
	r, err := s.reader.RepoByID(ctx, x.viewer, p.Repo)
	if err != nil {
		return fmt.Errorf("payload repository: %w", err)
	}
	repo, err := s.repoObj(ctx, x, x.viewer, r)
	if err != nil {
		return err
	}
	repo.without("permissions")
	if _, push := p.About.(webhook.AboutPush); push {
		x.pushRepository(repo, r)
	}
	o.set("repository", repo)
	if r.Owner.Kind != orgproj.KindOrganization {
		return nil
	}
	repo.set("custom_properties", customProperties(r))
	return s.payloadOrg(ctx, x, r.Owner.Login, o)
}

// payloadOrg sets a payload's organisation.
func (s *service) payloadOrg(ctx context.Context, x *exchange, login string, o *obj) error {
	org, err := s.reader.Owner(ctx, login)
	if err != nil {
		return fmt.Errorf("payload organization: %w", err)
	}
	if org.Kind == orgproj.KindOrganization {
		o.set("organization", x.orgSimple(org))
	}
	return nil
}

// payloadSender is who caused the event. The harness causes some, and is
// nobody on GitHub.
func (s *service) payloadSender(ctx context.Context, x *exchange, login string) (*obj, error) {
	read := s.reader.User
	if strings.HasSuffix(login, orgdomain.BotSuffix) {
		read = s.reader.Bot
	}
	a, err := read(ctx, login)
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, x.notImplemented("a webhook whose sender is " + login + ", who has no account")
	}
	if err != nil {
		return nil, fmt.Errorf("payload sender: %w", err)
	}
	return x.simpleUser(a.Actor), nil
}

// momentClock is stopped at the moment of a payload's cause.
type momentClock struct{ at time.Time }

func (c momentClock) Now() time.Time          { return c.at }
func (c momentClock) Before(t time.Time) bool { return c.at.Before(t) }
