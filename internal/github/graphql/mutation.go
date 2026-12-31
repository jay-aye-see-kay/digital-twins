package graphql

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"

	gqlgen "github.com/99designs/gqlgen/graphql"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pullwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// A mutation is a command handler, as a REST write is
// (docs/writes.md#writes, internal/github/rest/write.go). The field gate asks who may
// write at all (writeGate); then come the viewer's permission against the state
// (NOT_FOUND for what it can't see), the input, one write through the one write function
// (Writer) with the check's refusals mapped to GitHub's error types, and the payload
// read back from the state. A mutation's error is an execution error at the
// mutation's path, beside "data": {"createRepository": null} (gqlgen nulls
// the nullable payload). Scopes are checked before the operation runs, as
// for any field (fieldScopes).
//
// gqlgen runs a mutation's root fields one after the other, in document
// order, as the spec says, so two writes in one operation write in order.
//
// This file is what every mutation shares. Each domain's mutations are in a file of
// their own, mutation_<domain>.go (mutation_repo.go's createRepository is the
// example to copy).

// Writer is the one write function as a mutation reaches it (twin.Writer).
type Writer interface {
	// WriteAll writes several, all or nothing, at the same second, and
	// says which payload a refusal was of (card 091; updateRefs, card 107).
	WriteAll(c orgdb.Credential, ps ...write.Payload) ([]write.Write, int, error)
}

// typeUnprocessable is GitHub's error type for a mutation whose input the
// state refuses (believed: GitHub's createRepository with a taken name).
const typeUnprocessable = "UNPROCESSABLE"

// errUnprocessable is wrapped by UNPROCESSABLE errors.
var errUnprocessable = errors.New("unprocessable")

func unprocessable(format string, args ...any) error {
	return newError(errUnprocessable, typeUnprocessable, format, args...)
}

// errUnmapped means the check refused a mutation in a way the resolver has
// no GitHub answer for: a twin bug, never a guess.
var errUnmapped = errors.New("the domain refused a mutation its resolver doesn't map")

// errNoWriter means the resolver was built without a writer, so it serves
// reads only: a mutation is a twin wiring bug, not a domain refusal.
var errNoWriter = errors.New("the resolver has no writer")

// errUnreached means a mutation by an App's installation token would write
// to a repository nobody checked the token reaches (checkRepoReach): a twin
// bug, as a write doesn't record its token's narrowing, so the domain can't
// refuse it.
var errUnreached = errors.New("a mutation by an App's installation token didn't check that the token reaches the repository")

type reachedKey struct{}

// withReached returns ctx with an empty record of the repositories (by full
// name) the request's token is found to reach. A request's mutations run one
// after the other, so it needs no lock.
func withReached(ctx context.Context) context.Context {
	return context.WithValue(ctx, reachedKey{}, map[string]bool{})
}

// reachedOf is ctx's record, nil without one.
func reachedOf(ctx context.Context) map[string]bool {
	m, _ := ctx.Value(reachedKey{}).(map[string]bool)
	return m
}

// reachUnchecked says a mutation open to Apps doesn't check their reach: a
// known gap, for these alone (tasks/backlog/app-administration-reach.md).
func reachUnchecked(field string) bool {
	switch field {
	case "updateRepository", "archiveRepository", "unarchiveRepository", "updateRepositoryWebCommitSignoffSetting", "updateTopics":
		return true
	}
	return false
}

// requireReach refuses to write for an installation token whose reach on
// each payload's repository this request hasn't checked, as REST's command
// refuses a write that skipped its gate. A payload that names no repository
// is refused too.
func requireReach(ctx context.Context, ps ...write.Payload) error {
	if auth.CredentialFrom(ctx).Installation == nil || reachUnchecked(gqlgen.GetFieldContext(ctx).Field.Name) {
		return nil
	}
	reached := reachedOf(ctx)
	for _, p := range ps {
		repo := ""
		if v := reflect.ValueOf(p); v.Kind() == reflect.Struct {
			if f := v.FieldByName("Repo"); f.IsValid() && f.Kind() == reflect.String {
				repo = f.String()
			}
		}
		if !reached[repo] {
			return fmt.Errorf("%w: %s on %q", errUnreached, p.WriteType(), repo)
		}
	}
	return nil
}

// refusals map the check's refusal of a mutation (orgdomain.RefusalOf's
// kinds) to GitHub's error. A nil one leaves that refusal unmapped.
type refusals struct {
	notAllowed func() error // write.ErrNotAllowed
	exists     func() error // write.ErrExists
	invalid    func() error // write.ErrInvalid
	reference  func() error // write.ErrReference
	// blocked is orgdomain.ErrBlocked; nil leaves it to invalid, which it
	// is wrapped beside.
	blocked func() error
	// cases answer particular refusals (matched with errors.Is) ahead of
	// the kinds: a domain sentinel wrapped beside a kind's.
	cases []refusalCase
}

// refusalCase is a mutation's answer to one sentinel the check refuses with:
// answer, or detail with the refusal itself (a check write's unmodelled
// case names what it is).
type refusalCase struct {
	err    error
	answer func() error
	detail func(error) error
}

// answerTo is the answer to err, of kind k: a case first, then the kind's.
func (rf refusals) answerTo(err error, k orgdomain.Refusal) func() error {
	for _, c := range rf.cases {
		if errors.Is(err, c.err) {
			if c.detail != nil {
				return func() error { return c.detail(err) }
			}
			return c.answer
		}
	}
	return rf.answer(k)
}

// answer is the mutation's answer to a refusal of kind k, or nil if it maps
// none.
func (rf refusals) answer(k orgdomain.Refusal) func() error {
	switch k {
	case orgdomain.RefusedBlocked:
		if rf.blocked != nil {
			return rf.blocked
		}
		return rf.invalid
	case orgdomain.RefusedFlagged: // no mutation answers a flag its own way
		return rf.notAllowed
	case orgdomain.RefusedNotAllowed:
		return rf.notAllowed
	case orgdomain.RefusedExists:
		return rf.exists
	case orgdomain.RefusedInvalid:
		return rf.invalid
	case orgdomain.RefusedReference:
		return rf.reference
	case orgdomain.NotRefused:
	}
	return nil
}

// writeGate is asked of every mutation before its resolver (gate.around), and by
// a viewerCan* field of the mutation it speaks for: auth.MayWrite, the one rule for
// who may write (card 081), with how the mutation treats an App (mutationWrites). An installation token without the permission, or on a
// mutation the twin refuses Apps, gets FORBIDDEN "Resource not accessible by
// integration" (believed); one GitHub would let write where the twin
// doesn't model a bot's write is NOT_IMPLEMENTED. An anonymous caller never
// gets here: GraphQL refuses it before the operation runs.
func (r *Resolver) writeGate(ctx context.Context, field string) error {
	w := r.writes[field]
	switch err := auth.MayWrite(auth.CredentialFrom(ctx), w.bot, w.needs); {
	case errors.Is(err, auth.ErrIntegration):
		return integrationForbidden()
	case errors.Is(err, auth.ErrBotUnmodelled):
		return notImplementedArg("Mutation." + field + " by an App's installation token")
	case err != nil:
		return fmt.Errorf("write gate: %w", err)
	}
	return nil
}

// mutationWrite is how a mutation treats an App, and the installation
// permission it needs.
type mutationWrite struct {
	bot   auth.BotWrite
	needs auth.Permissions
}

// mutationWrites is how each mutation treats an App, and the installation
// permission it needs (believed, as REST's rows in optable have the same
// writes): a repository's settings are the bot's with administration=write;
// creating a repository and an organisation's settings aren't modelled for a
// bot. A mutation not listed refuses Apps.
var mutationWrites = map[string]mutationWrite{ //nolint:gochecknoglobals // a constant table
	"updateRepository":                                       {auth.BotAllowed, adminWrite},
	"archiveRepository":                                      {auth.BotAllowed, adminWrite},
	"unarchiveRepository":                                    {auth.BotAllowed, adminWrite},
	"updateRepositoryWebCommitSignoffSetting":                {auth.BotAllowed, adminWrite},
	"updateTopics":                                           {auth.BotAllowed, adminWrite},
	"createRepository":                                       {auth.BotUnmodelled, adminWrite},
	"updateOrganizationWebCommitSignoffSetting":              {auth.BotUnmodelled, orgAdminWrite},
	"updateOrganizationAllowPrivateRepositoryForkingSetting": {auth.BotUnmodelled, orgAdminWrite},
	"removeOutsideCollaborator":                              {auth.BotUnmodelled, membersWrite},
	"updateTeamsRepository":                                  {auth.BotUnmodelled, membersWrite},
	"updateTeamReviewAssignment":                             {auth.BotUnmodelled, membersWrite},
	// Card 079: the viewer's own stars, subscriptions and follows, which an
	// App's installation token may not make (as REST's /user/... writes).
	"addStar":              {auth.BotRefused, nil},
	"removeStar":           {auth.BotRefused, nil},
	"updateSubscription":   {auth.BotRefused, nil},
	"followUser":           {auth.BotRefused, nil},
	"unfollowUser":         {auth.BotRefused, nil},
	"followOrganization":   {auth.BotRefused, nil},
	"unfollowOrganization": {auth.BotRefused, nil},
	// Card 080: a user's own status; a bot has none.
	"changeUserStatus": {auth.BotRefused, nil},
	// Card 090: an organisation's issue types, as REST's (optable).
	"createIssueType": {auth.BotUnmodelled, issueTypesWrite},
	"updateIssueType": {auth.BotUnmodelled, issueTypesWrite},
	"deleteIssueType": {auth.BotUnmodelled, issueTypesWrite},
	// Card 092: the issue mutations, an App's with issues=write (and a
	// pull request's lock with pull_requests=write) believed from GitHub's
	// docs; no capture has an installation write an issue, so a bot's
	// isn't modelled (the author and actor would be its bot).
	"createIssue":            {auth.BotUnmodelled, issuesWrite},
	"updateIssue":            {auth.BotUnmodelled, issuesWrite},
	"closeIssue":             {auth.BotUnmodelled, issuesWrite},
	"reopenIssue":            {auth.BotUnmodelled, issuesWrite},
	"unmarkIssueAsDuplicate": {auth.BotUnmodelled, issuesWrite},
	"updateIssueIssueType":   {auth.BotUnmodelled, issuesWrite},
	"deleteIssue":            {auth.BotUnmodelled, issuesWrite},
	"transferIssue":          {auth.BotUnmodelled, issuesWrite},
	"lockLockable":           {auth.BotUnmodelled, issuesOrPullsWrite},
	"unlockLockable":         {auth.BotUnmodelled, issuesOrPullsWrite},
	// Card 094: the comment mutations, as REST's rows for the comment
	// writes (a pin needs issues). An App writes its own comments on a pull
	// request (card 154); appMayComment refuses the rest.
	"addComment":         {auth.BotAllowed, issuesOrPullsWrite},
	"updateIssueComment": {auth.BotAllowed, issuesOrPullsWrite},
	"deleteIssueComment": {auth.BotAllowed, issuesOrPullsWrite},
	"minimizeComment":    {auth.BotUnmodelled, issuesOrPullsWrite},
	"unminimizeComment":  {auth.BotUnmodelled, issuesOrPullsWrite},
	"pinIssueComment":    {auth.BotUnmodelled, issuesWrite},
	"unpinIssueComment":  {auth.BotUnmodelled, issuesWrite},
	// Card 095: the label mutations, as REST's rows for the label
	// writes (a pull request's labels need pull_requests=write too).
	"createLabel": {auth.BotUnmodelled, issuesOrPullsWrite},
	// Card 107: refs, contents=write as REST's (believed); a bot's ref
	// write isn't modelled.
	"createRef":  {auth.BotUnmodelled, contentsWrite},
	"updateRef":  {auth.BotUnmodelled, contentsWrite},
	"updateRefs": {auth.BotUnmodelled, contentsWrite},
	"deleteRef":  {auth.BotUnmodelled, contentsWrite},
	// Card 110: a merge, contents=write as REST's POST /merges.
	"mergeBranch":               {auth.BotUnmodelled, contentsWrite},
	"createCommitOnBranch":      {auth.BotUnmodelled, contentsWrite},
	"updateLabel":               {auth.BotUnmodelled, issuesOrPullsWrite},
	"deleteLabel":               {auth.BotUnmodelled, issuesOrPullsWrite},
	"addLabelsToLabelable":      {auth.BotUnmodelled, issuesOrPullsWrite},
	"removeLabelsFromLabelable": {auth.BotUnmodelled, issuesOrPullsWrite},
	"clearLabelsFromLabelable":  {auth.BotUnmodelled, issuesOrPullsWrite},
	// Card 096: the assignee and reaction mutations, as REST's rows for
	// the same writes (a pull request's need pull_requests=write too).
	"addAssigneesToAssignable":      {auth.BotUnmodelled, issuesOrPullsWrite},
	"removeAssigneesFromAssignable": {auth.BotUnmodelled, issuesOrPullsWrite},
	"replaceActorsForAssignable":    {auth.BotUnmodelled, issuesOrPullsWrite},
	// An App reacts on a pull request (card 353): issues for the pull request
	// and its conversation comments, pull_requests for a review and a review
	// comment, which appMayReact tells apart.
	addReaction:      {auth.BotAllowed, issuesOrPullsWrite},
	"removeReaction": {auth.BotAllowed, issuesOrPullsWrite},
	// Card 097: sub-issues, dependencies and pins, as REST's rows for
	// the same writes (a plain issue's: issues=write).
	"addSubIssue":          {auth.BotUnmodelled, issuesWrite},
	"removeSubIssue":       {auth.BotUnmodelled, issuesWrite},
	"reprioritizeSubIssue": {auth.BotUnmodelled, issuesWrite},
	"addBlockedBy":         {auth.BotUnmodelled, issuesWrite},
	"removeBlockedBy":      {auth.BotUnmodelled, issuesWrite},
	"pinIssue":             {auth.BotUnmodelled, issuesWrite},
	"unpinIssue":           {auth.BotUnmodelled, issuesWrite},
	// Milestone 4: the draft pair, pull_requests=write as GitHub's docs
	// list for an App (believed); a bot's toggle isn't modelled.
	"convertPullRequestToDraft":     {auth.BotUnmodelled, pullsWrite},
	"markPullRequestReadyForReview": {auth.BotUnmodelled, pullsWrite},
	// Card 122: the review mutations, pull_requests=write as REST's review
	// writes (believed). A bot writes its own reviews (card 155) and their
	// threads, and replies in anyone's (card 157), within reviewwrite's App
	// cases.
	"addPullRequestReview":            {auth.BotAllowed, pullsWrite},
	"submitPullRequestReview":         {auth.BotAllowed, pullsWrite},
	"deletePullRequestReview":         {auth.BotAllowed, pullsWrite},
	"dismissPullRequestReview":        {auth.BotAllowed, pullsWrite},
	"updatePullRequestReview":         {auth.BotAllowed, pullsWrite},
	"addPullRequestReviewThread":      {auth.BotAllowed, pullsWrite},
	"addPullRequestReviewThreadReply": {auth.BotAllowed, pullsWrite},
	"addPullRequestReviewComment":     {auth.BotAllowed, pullsWrite},
	// Card 124: the merge mutations, as REST's pulls/merge and
	// pulls/update-branch (a revert opens a pull request too), which an App may
	// make (card 171). An update needs contents=write on the head's repository
	// besides (pullwrite.AppPushesHead).
	"mergePullRequest":        {auth.BotAllowed, contentsWrite},
	"updatePullRequestBranch": {auth.BotAllowed, pullsWrite},
	"revertPullRequest":       {auth.BotUnmodelled, pullsWrite},
	// Card 257: the merge queue, whose refusal of an App without contents names
	// that permission (docs/merge-queue.md#getting-in-and-out).
	"enqueuePullRequest":         {auth.BotAllowed, contentsWrite},
	"dequeuePullRequest":         {auth.BotAllowed, contentsWrite},
	"enablePullRequestAutoMerge": {auth.BotUnmodelled, pullsWrite},
	// Card 123: the lifecycle and review request mutations, pull_requests=
	// write as REST's pulls/create, pulls/update and reviewer writes
	// (believed); a bot's isn't modelled.
	"createPullRequest":     {auth.BotUnmodelled, pullsWrite},
	"updatePullRequest":     {auth.BotUnmodelled, pullsWrite},
	"closePullRequest":      {auth.BotUnmodelled, pullsWrite},
	"reopenPullRequest":     {auth.BotUnmodelled, pullsWrite},
	"requestReviews":        {auth.BotUnmodelled, pullsWrite},
	"requestReviewsByLogin": {auth.BotUnmodelled, pullsWrite},
	"rerequestReviews":      {auth.BotUnmodelled, pullsWrite},
	// Card 125: threads, review comments, viewed files and the refusing
	// archive pair, and disablePullRequestAutoMerge, pull_requests=write as
	// REST's review comment writes (believed). A bot edits and deletes its own
	// comments and resolves the threads it started (card 157); its viewed files
	// and the rest aren't modelled.
	// Resolving needs contents too (card 152; docs/app-writers.md, inferred).
	"resolveReviewThread":            {auth.BotAllowed, pullsAndContentsWrite},
	"unresolveReviewThread":          {auth.BotAllowed, pullsAndContentsWrite},
	"updatePullRequestReviewComment": {auth.BotAllowed, pullsWrite},
	"deletePullRequestReviewComment": {auth.BotAllowed, pullsWrite},
	"markFileAsViewed":               {auth.BotUnmodelled, pullsWrite},
	"unmarkFileAsViewed":             {auth.BotUnmodelled, pullsWrite},
	"archivePullRequest":             {auth.BotUnmodelled, pullsWrite},
	"unarchivePullRequest":           {auth.BotUnmodelled, pullsWrite},
	"disablePullRequestAutoMerge":    {auth.BotUnmodelled, pullsWrite},
	// Card 143: the check mutations, an App's with checks=write as REST's
	// (optable); a user may rerequest a suite, and only an App create or
	// update a run or a suite (checkWriteRepo). Preferences are an admin's,
	// the bot's with administration=write.
	"createCheckRun":              {auth.BotAllowed, checksWrite},
	"updateCheckRun":              {auth.BotAllowed, checksWrite},
	"createCheckSuite":            {auth.BotAllowed, checksWrite},
	"rerequestCheckSuite":         {auth.BotAllowed, checksWrite},
	"updateCheckSuitePreferences": {auth.BotAllowed, adminWrite},
	// Card 370: the deployment mutations, an App's with deployments=write as
	// REST's rows.
	"createDeployment":       {auth.BotAllowed, deploymentsWrite},
	"createDeploymentStatus": {auth.BotAllowed, deploymentsWrite},
	"deleteDeployment":       {auth.BotAllowed, deploymentsWrite},
	// Card 375: the environment mutations, as REST's rows.
	"createEnvironment": {auth.BotAllowed, adminWrite},
	"updateEnvironment": {auth.BotAllowed, adminWrite},
	"deleteEnvironment": {auth.BotAllowed, adminWrite},
	// Card 177: a repository's branch protection rules, as REST's rows.
	"createBranchProtectionRule": {auth.BotAllowed, adminWrite},
	"updateBranchProtectionRule": {auth.BotAllowed, adminWrite},
	"deleteBranchProtectionRule": {auth.BotAllowed, adminWrite},
	// Card 233: a repository's rulesets, as REST's rows.
	"createRepositoryRuleset": {auth.BotAllowed, adminWrite},
	"updateRepositoryRuleset": {auth.BotAllowed, adminWrite},
	"deleteRepositoryRuleset": {auth.BotAllowed, adminWrite},
}

var (
	contentsWrite = auth.Permissions{{permContents: levelWrite}} //nolint:gochecknoglobals // a constant set
	// deploymentsWrite is what a deployment mutation needs (card 370).
	deploymentsWrite = auth.Permissions{{permDeployments: levelWrite}}               //nolint:gochecknoglobals // a constant set
	adminWrite       = auth.Permissions{{"administration": levelWrite}}              //nolint:gochecknoglobals // a constant set
	orgAdminWrite    = auth.Permissions{{"organization_administration": levelWrite}} //nolint:gochecknoglobals // a constant set
	membersWrite     = auth.Permissions{{permMembers: levelWrite}}                   //nolint:gochecknoglobals // a constant set
	// issueTypesWrite is an organisation's issue type writes' (card 090).
	issueTypesWrite = auth.Permissions{{"issue_types": levelWrite}} //nolint:gochecknoglobals // a constant set
	// issuesWrite is an issue's writes' (card 092), issuesOrPullsWrite a
	// lock's, on an issue or a pull request.
	issuesWrite        = auth.Permissions{{permIssues: levelWrite}}                          //nolint:gochecknoglobals // a constant set
	issuesOrPullsWrite = auth.Permissions{{permIssues: levelWrite}, {permPulls: levelWrite}} //nolint:gochecknoglobals // a constant set
	// pullsWrite is a pull request's own writes' (the draft pair).
	pullsWrite = auth.Permissions{{permPulls: levelWrite}} //nolint:gochecknoglobals // a constant set
	// pullsAndContentsWrite is resolving a review thread's: both.
	pullsAndContentsWrite = auth.Permissions{{permPulls: levelWrite, "contents": levelWrite}} //nolint:gochecknoglobals // a constant set
)

// fieldName is the mutation that ctx runs, as a query names it, and mutationName as GitHub's
// messages do ("UpdateIssue"). So a helper that a viewerCan* field uses too, for the mutation it
// speaks for, is told the name.
func fieldName(ctx context.Context) string { return gqlgen.GetFieldContext(ctx).Field.Name }

func mutationName(ctx context.Context) string { return capitalise(fieldName(ctx)) }

// command writes a mutation's one write, caused by the viewer and stamped
// with the clock's now. The state has applied it when command returns.
func (r *Resolver) command(ctx context.Context, p write.Payload, rf refusals) error {
	_, err := r.commandWrite(ctx, p, rf)
	return err
}

// commandWrite is command, returning the write made (a create reads
// what it made by the write's sequence): the zero one where the answer to a refusal is no
// error, as to a star given twice.
func (r *Resolver) commandWrite(ctx context.Context, p write.Payload, rf refusals) (write.Write, error) {
	writes, err := r.commandAll(ctx, []write.Payload{p}, []refusals{rf})
	if err != nil || len(writes) == 0 {
		return write.Write{}, err
	}
	return writes[0], nil
}

// commandAll is command for several causes, written all or none
// (Writer.WriteAll) and returned in order; a refusal is answered by the refused cause's
// refusals.
func (r *Resolver) commandAll(ctx context.Context, ps []write.Payload, rfs []refusals) ([]write.Write, error) {
	if len(ps) == 0 {
		return nil, nil
	}
	writes, failed, err := r.writeAll(ctx)(ps...)
	if err == nil || failed < 0 {
		return writes, err
	}
	return nil, rfs[failed].refused(ctx, err)
}

// refused is the mutation's answer to err, the check's refusal of a write of a
// batch (commandAll's, or a shared command's).
func (rf refusals) refused(ctx context.Context, err error) error {
	if answer := rf.answerTo(err, orgdomain.RefusalOf(err)); answer != nil {
		return answer()
	}
	return fmt.Errorf("%w: %s: %w", errUnmapped, fieldName(ctx), err)
}

// writeAll is the one write function for the mutation, all or none
// (Writer.WriteAll): commandAll's, and a shared command's
// (pullwrite.WriteAll says what failed and err are).
func (r *Resolver) writeAll(ctx context.Context) pullwrite.WriteAll {
	return func(ps ...write.Payload) ([]write.Write, int, error) {
		field := "Mutation." + fieldName(ctx)
		if r.writer == nil {
			return nil, -1, fmt.Errorf("%w: %s", errNoWriter, field)
		}
		if err := requireReach(ctx, ps...); err != nil {
			return nil, -1, err
		}
		writes, failed, err := r.writer.WriteAll(auth.CredentialFrom(ctx), ps...)
		switch {
		case err == nil:
			return writes, -1, nil
		case errors.Is(err, orgdomain.ErrAppPermission):
			return nil, -1, integrationForbidden() // whatever the mutation says of a person
		case errors.Is(err, prdomain.ErrOwnersUnmodelled):
			return nil, -1, notImplementedArg(field + ": " + prdomain.OwnersCase(err)) // whatever the mutation
		case errors.Is(err, prdomain.ErrQueueUnmodelled):
			return nil, -1, notImplementedArg(field + ": " + prdomain.QueueCase(err))
		case orgdomain.RefusalOf(err) == orgdomain.NotRefused || failed < 0 || failed >= len(ps):
			return nil, -1, fmt.Errorf("twin: %w", err)
		}
		return nil, failed, err
	}
}

// noPermission is GitHub's FORBIDDEN for a user who may not run a mutation
// (believed: GitHub's wording for other mutations' refusals; org-writes.sh's
// GraphQL block records createRepository's).
func noPermission(ctx context.Context) error {
	return forbidden("%s does not have the correct permissions to execute `%s`", viewerOf(ctx), mutationName(ctx))
}

// integrationForbidden is GitHub's FORBIDDEN for an App's installation
// token on what its permissions don't reach (believed; the twin's Apps have
// no permissions yet, card 081).
func integrationForbidden() error { return forbidden("Resource not accessible by integration") }

// Mutation implements exec.ResolverRoot.
func (r *Resolver) Mutation() exec.MutationResolver { return mutationResolver{r: r} }

type mutationResolver struct {
	UnimplementedMutation
	r *Resolver
}

// ownerOf is the login of the user or organisation a node ID names, or
// node(id:)'s NOT_FOUND.
func (r *Resolver) ownerOf(ctx context.Context, id string) (string, error) {
	kind, n, err := ids.ParseNode(id)
	if err == nil && (kind == ids.User || kind == ids.Organization) {
		var a orgdb.Account
		if a, err = r.reader.AccountByID(ctx, n, orgdb.KindUser, orgdb.KindOrganization); err == nil {
			return a.Login, nil
		}
		if !errors.Is(err, orgdb.ErrNotFound) {
			return "", fmt.Errorf("twin: %w", err)
		}
	}
	return "", notFound("Could not resolve to a node with the global id of '%s'.", id)
}

// capitalise is s with its first letter upper case, as GraphQL's messages
// start where REST's errors[] messages don't (s is ASCII).
func capitalise(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// unlessDefault is p, or nil when it is def (or nil).
func unlessDefault(p *bool, def bool) *bool {
	if p == nil || *p == def {
		return nil
	}
	return p
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
