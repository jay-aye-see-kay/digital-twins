package graphql

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/scalar"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Conversions from what the pull request reader returns to the models gqlgen
// serves, as convert.go does for the organisation domain: a converter sets
// exactly the fields in fields.txt, and the gate answers "not implemented"
// for the rest before the struct is looked at.

// actorModel is an author, merger or committer: a user, or an App's bot.
func actorModel(a orgproj.Account) model.Actor {
	if a.Kind == orgproj.KindBot {
		return botModel(a)
	}
	return userModel(a)
}

// userOnly is an account where GraphQL's type says User, null for a bot: a
// bot's reaction has no User to show (believed). A thread's resolver has one
// (resolverModel).
func userOnly(a orgproj.Account) *model.User {
	if a.Kind == orgproj.KindBot {
		return nil
	}
	return userModel(a)
}

// resolverModel is who resolved a thread, whose type is User even for a bot:
// GitHub shows a User with the bot's own BOT_ ID, its login with [bot] (where
// a Bot's has none), and the page of that login, escaped (observed on public
// repositories, docs/app-writers.md#inline-comments-and-threads). Of its other
// fields, those a Bot has too read as the bot's, and botAsUser refuses the rest.
func resolverModel(a orgproj.Account) *model.User {
	m := userModel(a)
	if a.Kind == orgproj.KindBot {
		login := url.PathEscape(a.Login)
		m.URL, m.ResourcePath = webURL+login, "/"+login
	}
	return m
}

func association(a prproj.Association) model.CommentAuthorAssociation {
	return model.CommentAuthorAssociation(a) // the same strings, a type of their own
}

func optionalTimestamp(t *time.Time) *string {
	if t == nil {
		return nil
	}
	return new(timestamp(*t))
}

// pullState maps a pull request's state to GraphQL's enum.
func pullState(s prdomain.State) (model.PullRequestState, error) {
	switch s {
	case prdomain.Open:
		return model.PullRequestStateOpen, nil
	case prdomain.Closed:
		return model.PullRequestStateClosed, nil
	case prdomain.Merged:
		return model.PullRequestStateMerged, nil
	}
	return "", fmt.Errorf("%w: pull request state %q", ErrUnexpected, s)
}

// lockReason maps the model's lower-case lock reason to GraphQL's enum.
func lockReason(r *string) (*model.LockReason, error) {
	if r == nil {
		return nil, nil //nolint:nilnil // not locked, or locked with no reason
	}
	m := map[string]model.LockReason{
		"off-topic": model.LockReasonOffTopic, "too heated": model.LockReasonTooHeated,
		"resolved": model.LockReasonResolved, "spam": model.LockReasonSpam,
	}
	reason, ok := m[*r]
	if !ok {
		return nil, fmt.Errorf("%w: lock reason %q", ErrUnexpected, *r)
	}
	return &reason, nil
}

// mergeable is GraphQL's mergeable. UNKNOWN is a state GitHub really has
// (docs/domain-pull-requests.md "Mergeability"), not a default for a missing
// value: the reader says whether it knows.
func mergeable(p prproj.Pull) model.MergeableState {
	known, ok := p.Mergeable()
	switch {
	case !known:
		return model.MergeableStateUnknown
	case ok:
		return model.MergeableStateMergeable
	}
	return model.MergeableStateConflicting
}

// canBeRebased is REST's rebaseable (prproj.Pull.Rebaseable) as GraphQL's
// non-null Boolean: false while REST's reads null, while mergeable is
// UNKNOWN and once merged (believed: no capture asks for it, and the
// schema leaves no null).
func canBeRebased(p prproj.Pull) bool {
	known, ok := p.Rebaseable()
	return known && ok
}

// mergeStateStatus is what the twin models of GitHub's merge state
// (prproj.Pull.MergeState, whose values are the enum's).
func mergeStateStatus(p prproj.Pull) model.MergeStateStatus {
	return model.MergeStateStatus(p.MergeState())
}

// threadSubjectType is whether a thread is on a line or a whole file (card
// 034).
func threadSubjectType(t prproj.Thread) model.PullRequestReviewThreadSubjectType {
	if t.SubjectType == prdomain.OnFile {
		return model.PullRequestReviewThreadSubjectTypeFile
	}
	return model.PullRequestReviewThreadSubjectTypeLine
}

// isCollapsed is whether a thread shows collapsed: it equals isResolved, even
// for an outdated thread that isn't resolved (observed in 51 threads).
func isCollapsed(t prproj.Thread) bool { return t.IsResolved }

// autoMergeRequest is m's auto-merge as it was asked for, null while it isn't
// enabled. The headline and body are null unless they were given (observed on
// public pull requests); authorEmail is null too, as the twin takes none.
func autoMergeRequest(p prproj.Pull, m *model.PullRequest) (*model.AutoMergeRequest, error) {
	am := p.AutoMerge
	if am == nil {
		return nil, nil //nolint:nilnil // null
	}
	for method, is := range mergeMethods {
		if is == am.Method {
			return &model.AutoMergeRequest{
				EnabledAt: new(timestamp(am.EnabledAt)), EnabledBy: actorModel(am.EnabledBy), MergeMethod: method,
				CommitHeadline: am.Title, CommitBody: am.Message, PullRequest: m,
			}, nil
		}
	}
	return nil, fmt.Errorf("%w: merge method %q", ErrUnexpected, am.Method)
}

func pullModel(p prproj.Pull, viewer orgproj.Viewer) (*model.PullRequest, error) {
	state, err := pullState(p.State)
	if err != nil {
		return nil, err
	}
	reason, err := lockReason(p.LockReason)
	if err != nil {
		return nil, err
	}
	repo, err := repoModel(p.Repository, viewer)
	if err != nil {
		return nil, err
	}
	head := repo
	switch {
	case p.HeadRepository == nil:
		head = nil // the fork was deleted, or the viewer can't see it
	case p.IsCrossRepository:
		if head, err = repoModel(*p.HeadRepository, viewer); err != nil {
			return nil, err
		}
	}
	m := &model.PullRequest{
		ID: p.NodeID(), DatabaseID: intp(p.ID), FullDatabaseID: new(strconv.FormatInt(p.ID, 10)), Number: p.Number,
		Title: p.Title, State: state, Closed: p.State != prdomain.Open, Merged: p.State == prdomain.Merged,
		IsDraft: p.IsDraft, Locked: p.Locked, ActiveLockReason: reason,
		Author: actorModel(p.Author), AuthorAssociation: association(p.AuthorAssociation),
		CreatedAt: timestamp(p.CreatedAt), UpdatedAt: timestamp(p.UpdatedAt),
		ClosedAt: optionalTimestamp(p.ClosedAt), MergedAt: optionalTimestamp(p.MergedAt),
		HeadRefName: p.HeadBranch, HeadRefOid: p.HeadSHA, BaseRefName: p.BaseBranch, BaseRefOid: p.BaseSHA,
		Repository: repo, BaseRepository: repo, HeadRepository: head, IsCrossRepository: p.IsCrossRepository,
		MaintainerCanModify: p.MaintainerCanModify, Mergeable: mergeable(p), CanBeRebased: canBeRebased(p), MergeStateStatus: mergeStateStatus(p),
		LastEditedAt: optionalTimestamp(p.LastEditedAt), IncludesCreatedEdit: p.LastEditedAt != nil,
		PublishedAt: new(timestamp(p.CreatedAt)), TotalCommentsCount: intp(int64(p.TotalComments)),
		Additions: p.Additions, Deletions: p.Deletions, ChangedFiles: p.ChangedFiles,
		URL: webURL + strings.TrimPrefix(p.WebPath(), "/"), ResourcePath: p.WebPath(), Permalink: webURL + strings.TrimPrefix(p.WebPath(), "/"),
		// Card 130: the web pages of its checks and of reverting it (the
		// pull request's page and /checks or /revert, believed: GitHub's web
		// routes, which no capture read through GraphQL), and no merge queue,
		// which the twin doesn't model (no cause enables one).
		ChecksURL: webURL + strings.TrimPrefix(p.WebPath(), "/") + "/checks", ChecksResourcePath: p.WebPath() + "/checks",
		RevertURL: webURL + strings.TrimPrefix(p.WebPath(), "/") + "/revert", RevertResourcePath: p.WebPath() + "/revert",
		IsMergeQueueEnabled: false,
	}
	if m.AutoMergeRequest, err = autoMergeRequest(p, m); err != nil {
		return nil, err
	}
	if p.Body != nil {
		m.Body = *p.Body // GraphQL's body is non-null: empty for none
	}
	if p.Editor != nil {
		m.Editor = actorModel(*p.Editor)
	}
	if p.MergedBy != nil {
		m.MergedBy = actorModel(*p.MergedBy)
	}
	if p.MergeCommit != nil {
		m.MergeCommit = commitModel(*p.MergeCommit)
	}
	if p.PotentialMergeCommit != nil {
		m.PotentialMergeCommit = commitModel(*p.PotentialMergeCommit)
	}
	if p.Milestone != nil {
		m.Milestone = milestoneModel(*p.Milestone)
	}
	return m, nil
}

func milestoneModel(ms prproj.Milestone) *model.Milestone {
	state, closed := model.MilestoneStateOpen, ms.Closed
	if closed {
		state = model.MilestoneStateClosed
	}
	path := fmt.Sprintf("/%s/milestone/%d", ms.Repo, ms.Number)
	return &model.Milestone{
		ID: ms.NodeID(), Number: ms.Number, Title: ms.Title, Description: ms.Description, State: state, Closed: closed,
		DueOn: optionalTimestamp(ms.DueOn), ClosedAt: optionalTimestamp(ms.ClosedAt),
		CreatedAt: timestamp(ms.CreatedAt), UpdatedAt: timestamp(ms.UpdatedAt), Creator: actorModel(ms.Creator),
		URL: webURL + strings.TrimPrefix(path, "/"), ResourcePath: path,
		OpenIssueCount: ms.OpenIssues, ClosedIssueCount: ms.ClosedIssues, ProgressPercentage: scalar.Float(progress(ms)),
	}
}

// progress is the share of a milestone's issues that are closed, as a
// percentage, 0 for one with none (captured: 0.0, issues-graphql 153; the
// formula is believed). It counts what REST's open_issues and closed_issues
// do, pull requests included (believed).
func progress(ms prproj.Milestone) float64 {
	total := ms.OpenIssues + ms.ClosedIssues
	if total == 0 {
		return 0
	}
	return 100 * float64(ms.ClosedIssues) / float64(total)
}

func labelModel(l prproj.Label) *model.Label {
	path := fmt.Sprintf("/%s/labels/%s", l.Repo, url.PathEscape(l.Name))
	return &model.Label{
		ID: l.NodeID(), Name: l.Name, Color: l.Color, Description: l.Description, IsDefault: l.Default,
		CreatedAt: new(timestamp(l.CreatedAt)), UpdatedAt: new(timestamp(l.UpdatedAt)),
		URL: webURL + strings.TrimPrefix(path, "/"), ResourcePath: path,
	}
}

// changeType maps a file's status to GraphQL's enum: removed is DELETED here
// and "removed" on REST.
func changeType(status string) (model.PatchStatus, error) {
	switch status {
	case "added":
		return model.PatchStatusAdded, nil
	case "removed":
		return model.PatchStatusDeleted, nil
	case "modified":
		return model.PatchStatusModified, nil
	case "renamed":
		return model.PatchStatusRenamed, nil
	}
	return "", fmt.Errorf("%w: file status %q", ErrUnexpected, status)
}

func fileModel(f prproj.File) (*model.PullRequestChangedFile, error) {
	ct, err := changeType(f.Status)
	if err != nil {
		return nil, err
	}
	return &model.PullRequestChangedFile{
		Path: f.Path, ChangeType: ct, Additions: f.Additions, Deletions: f.Deletions,
		ViewerViewedState: model.FileViewedState(f.ViewedState),
	}, nil
}

// headline is a commit message's first line, cut as GitHub cuts it: 69
// characters and an ellipsis when it has more than 70 (observed 2026-11-29 on
// cli/cli's merge commits: lines of 73 to 98 read as 70 with the ellipsis, and
// lines of 68 and exactly 70 whole).
func headline(message string) string {
	line, _, _ := strings.Cut(message, "\n")
	if utf8.RuneCountInString(line) <= 70 {
		return line
	}
	return string([]rune(line)[:69]) + "…"
}

// messageBody is what of a commit message the headline doesn't show: the
// lines after the first, without the blank lines between, and when the
// headline was cut, an ellipsis and the rest of the first line before them.
// Believed: GitHub's docs say only "the Git commit message body", nothing
// captured has messageBody, and the cut follows the web page, which shows the
// rest of a long title as "…" at the start of the body.
func messageBody(message string) string {
	line, rest, _ := strings.Cut(strings.TrimRight(message, "\n"), "\n")
	rest = strings.TrimLeft(rest, "\n")
	if r := []rune(line); len(r) > 70 {
		tail := "…" + string(r[69:])
		if rest == "" {
			return tail
		}
		return tail + "\n\n" + rest
	}
	return rest
}

func gitActor(g prproj.GitIdentity) *model.GitActor {
	a := &model.GitActor{Name: &g.Name, Email: &g.Email, Date: new(timestamp(g.At))}
	if g.User != nil {
		a.User = userOnly(*g.User)
	}
	return a
}

// commitModel is a commit. Card 113's fields are believed, none captured:
// commitUrl and commitResourcePath are its url and resourcePath; treeUrl
// and treeResourcePath browse its tree at the commit (/tree/<oid>, as
// GitHub's web links do); authoredByCommitter is whether the author and the
// committer have the same name and email; committedViaWeb is whether GitHub
// committed it (GitHub <noreply@github.com>, the web-flow identity its web
// edits, merges and generated commits carry).
func commitModel(c prproj.Commit) *model.Commit {
	path := fmt.Sprintf("/%s/commit/%s", c.Repo, c.SHA)
	tree := fmt.Sprintf("/%s/tree/%s", c.Repo, c.SHA)
	return &model.Commit{
		CommitURL: webURL + strings.TrimPrefix(path, "/"), CommitResourcePath: path,
		TreeURL: webURL + strings.TrimPrefix(tree, "/"), TreeResourcePath: tree,
		AuthoredByCommitter: c.Author.Name == c.Committer.Name && c.Author.Email == c.Committer.Email,
		CommittedViaWeb:     c.Committer.Name == "GitHub" && c.Committer.Email == "noreply@github.com",
		ID:                  c.NodeID(), Oid: c.SHA, AbbreviatedOid: c.SHA[:7], Message: c.Message,
		MessageHeadline: headline(c.Message), MessageBody: messageBody(c.Message),
		Author: gitActor(c.Author), Committer: gitActor(c.Committer),
		AuthoredDate: timestamp(c.Author.At), CommittedDate: timestamp(c.Committer.At),
		PushedDate: nil, // deprecated: GitHub answers null (captured)
		URL:        webURL + strings.TrimPrefix(path, "/"), ResourcePath: path,
	}
}

// pullCommitModel is an entry of a pull request's commits. pull is the pull
// request it is an entry of, which every caller has read
// already (card 130).
func pullCommitModel(c prproj.PullCommit, pull *model.PullRequest) *model.PullRequestCommit {
	path := fmt.Sprintf("%s/commits/%s", c.WebPath(), c.Commit.SHA)
	return &model.PullRequestCommit{
		ID: c.NodeID(), Commit: commitModel(c.Commit), URL: webURL + strings.TrimPrefix(path, "/"), ResourcePath: path,
		PullRequest: pull,
	}
}

// issueCommentModel is an issue comment. includesCreatedEdit is whether it
// has been edited: its edit history then starts with the creation (believed,
// from the schema's "Check if this comment was edited and includes an edit
// with the creation data"; not captured). isMinimized and minimizedReason
// are the classifier it was hidden behind (believed: no capture minimized a
// comment a viewer could read, so the reason's spelling, "off-topic" for
// OFF_TOPIC, is a guess).
func issueCommentModel(c prproj.IssueComment) *model.IssueComment {
	path := fmt.Sprintf("%s#issuecomment-%d", c.WebPath(), c.ID)
	m := &model.IssueComment{
		ID: c.NodeID(), DatabaseID: intp(c.ID), FullDatabaseID: new(strconv.FormatInt(c.ID, 10)),
		Author: actorModel(c.Author), AuthorAssociation: association(c.AuthorAssociation),
		Body: c.Body, CreatedAt: timestamp(c.CreatedAt), UpdatedAt: timestamp(c.UpdatedAt),
		PublishedAt: new(timestamp(c.CreatedAt)), LastEditedAt: optionalTimestamp(c.LastEditedAt),
		IncludesCreatedEdit: c.LastEditedAt != nil, IsMinimized: c.Minimized != "",
		URL: webURL + strings.TrimPrefix(path, "/"), ResourcePath: path,
		CreatedViaEmail: false, // the twin has no email
		IsPinned:        new(c.Pin != nil),
	}
	if c.Minimized != "" {
		m.MinimizedReason = new(c.Minimized.Reason())
	}
	if c.Editor != nil {
		m.Editor = actorModel(*c.Editor)
	}
	if c.Pin != nil {
		m.PinnedAt = new(timestamp(c.Pin.At))
		m.PinnedBy = userOnly(c.Pin.By)
	}
	return m
}

// reviewState maps the reader's state to GraphQL's enum.
func reviewState(s prproj.ReviewState) (model.PullRequestReviewState, error) {
	switch s {
	case prproj.ReviewApproved:
		return model.PullRequestReviewStateApproved, nil
	case prproj.ReviewChangesRequested:
		return model.PullRequestReviewStateChangesRequested, nil
	case prproj.ReviewCommented:
		return model.PullRequestReviewStateCommented, nil
	case prproj.ReviewDismissed:
		return model.PullRequestReviewStateDismissed, nil
	case prproj.ReviewPending:
		return model.PullRequestReviewStatePending, nil
	}
	return "", fmt.Errorf("%w: review state %q", ErrUnexpected, s)
}

// reviewStateOf is the reader's name for a state a client asks for.
func reviewStateOf(s model.PullRequestReviewState) prproj.ReviewState { return prproj.ReviewState(s) }

func reviewModel(rv prproj.Review) (*model.PullRequestReview, error) {
	state, err := reviewState(rv.State)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("%s#pullrequestreview-%d", rv.WebPath(), rv.ID)
	// publishedAt is the creation, pending or not (captured 2026-12-02: a
	// review started at 04:08:49 and submitted at 04:09:11 read 04:08:49).
	created := timestamp(rv.CreatedAt)
	m := &model.PullRequestReview{
		ID: rv.NodeID(), DatabaseID: intp(rv.ID), FullDatabaseID: new(strconv.FormatInt(rv.ID, 10)), Author: actorModel(rv.Author), AuthorAssociation: association(rv.AuthorAssociation),
		AuthorCanPushToRepository: rv.AuthorCanPush,
		State:                     state, Body: rv.Body, SubmittedAt: optionalTimestamp(rv.SubmittedAt), CreatedAt: created, UpdatedAt: timestamp(rv.UpdatedAt), PublishedAt: &created,
		LastEditedAt: optionalTimestamp(rv.LastEditedAt), IncludesCreatedEdit: rv.LastEditedAt != nil,
		URL: webURL + strings.TrimPrefix(path, "/"), ResourcePath: path,
		// No cause makes a Copilot code review (card 130): false, and no
		// effort.
		IsCopilotCodeReview: false, CopilotCodeReviewEffort: nil,
	}
	if rv.Editor != nil {
		m.Editor = actorModel(*rv.Editor)
	}
	return m, nil
}

func diffSide(s string) (model.DiffSide, error) {
	switch s {
	case "LEFT":
		return model.DiffSideLeft, nil
	case "RIGHT":
		return model.DiffSideRight, nil
	}
	return "", fmt.Errorf("%w: diff side %q", ErrUnexpected, s)
}

func threadModel(t prproj.Thread) (*model.PullRequestReviewThread, error) {
	side, err := diffSide(t.Side)
	if err != nil {
		return nil, err
	}
	m := &model.PullRequestReviewThread{
		ID: t.NodeID(), IsResolved: t.IsResolved, IsOutdated: t.IsOutdated, IsCollapsed: isCollapsed(t),
		Path: t.Path, OriginalLine: &t.Line, OriginalStartLine: t.StartLine, DiffSide: side,
		SubjectType: threadSubjectType(t), Line: t.CurrentLine,
		// Only a Copilot code review's thread records a reason (the
		// schema's description), and resolveReviewThread refuses one: null
		// (card 130).
		ResolutionReason: nil,
	}
	// A one-line thread reports a start line equal to its line (observed: 30,
	// 30), and a range its own; both null when outdated. A range also names its
	// start side (its own across the sides, card 134), which a one-line thread
	// leaves null.
	if t.CurrentLine != nil {
		m.StartLine = t.CurrentStartLine
		if m.StartLine == nil {
			m.StartLine = t.CurrentLine
		}
	}
	if t.StartLine != nil {
		start, err := diffSide(t.StartSide)
		if err != nil {
			return nil, err
		}
		m.StartDiffSide = &start
	}
	if t.ResolvedBy != nil {
		m.ResolvedBy = resolverModel(*t.ResolvedBy)
	}
	return m, nil
}

// reviewCommentModel is a review comment. publishedAt is its review's
// submission, null while pending (captured 2026-12-02); a file-level comment
// has no line here (line and originalLine null, captured), though REST and the
// thread read 1.
func reviewCommentModel(c prproj.ReviewComment) *model.PullRequestReviewComment {
	path := fmt.Sprintf("%s#discussion_r%d", c.WebPath(), c.ID)
	m := &model.PullRequestReviewComment{
		ID: c.NodeID(), DatabaseID: intp(c.ID), FullDatabaseID: new(strconv.FormatInt(c.ID, 10)), Author: actorModel(c.Author), AuthorAssociation: association(c.AuthorAssociation),
		Body: c.Body, Path: c.Path, Line: c.Line, OriginalLine: &c.OriginalLine, StartLine: c.StartLine, OriginalStartLine: c.OriginalStartLine,
		IncludesCreatedEdit: c.LastEditedAt != nil, SubjectType: model.PullRequestReviewThreadSubjectType(strings.ToUpper(string(c.SubjectType))),
		Position: &c.Position, OriginalPosition: c.OriginalPosition, Outdated: c.Outdated, DiffHunk: c.DiffHunk,
		CreatedAt: timestamp(c.CreatedAt), UpdatedAt: timestamp(c.UpdatedAt),
		PublishedAt: optionalTimestamp(c.PublishedAt), LastEditedAt: optionalTimestamp(c.LastEditedAt),
		URL: webURL + strings.TrimPrefix(path, "/"), ResourcePath: path,
		// Card 130: a comment is made in a draft, its review, when it is
		// created (believed: draftedAt is "when the comment was created in a
		// draft state", and every review comment starts in its review); no
		// cause makes a Copilot code review's comment.
		DraftedAt: timestamp(c.CreatedAt), IsCopilotCodeReview: false, CopilotCodeReviewSeverity: nil,
	}
	if c.Editor != nil {
		m.Editor = actorModel(*c.Editor)
	}
	if c.PublishedAt == nil {
		m.State = model.PullRequestReviewCommentStatePending
	} else {
		m.State = model.PullRequestReviewCommentStateSubmitted
	}
	if c.SubjectType == prdomain.OnFile {
		m.Line, m.OriginalLine = nil, nil
	}
	return m
}

func reactionContent(c prdomain.Content) (model.ReactionContent, error) {
	m := map[prdomain.Content]model.ReactionContent{
		prdomain.ThumbsUp: model.ReactionContentThumbsUp, prdomain.ThumbsDown: model.ReactionContentThumbsDown,
		prdomain.Laugh: model.ReactionContentLaugh, prdomain.Hooray: model.ReactionContentHooray,
		prdomain.Confused: model.ReactionContentConfused, prdomain.Heart: model.ReactionContentHeart,
		prdomain.Rocket: model.ReactionContentRocket, prdomain.Eyes: model.ReactionContentEyes,
	}
	g, ok := m[c]
	if !ok {
		return "", fmt.Errorf("%w: reaction content %q", ErrUnexpected, c)
	}
	return g, nil
}

// reactionContentOf is the reader's content for a GraphQL one.
func reactionContentOf(c model.ReactionContent) (prdomain.Content, error) {
	for _, k := range prproj.ReactionContents() {
		if g, err := reactionContent(k); err == nil && g == c {
			return k, nil
		}
	}
	return "", fmt.Errorf("%w: reaction content %q", ErrUnexpected, c)
}

// reactionModel is a reaction on the subject, which is its reactable.
func reactionModel(r prproj.Reaction, subject model.Reactable) (*model.Reaction, error) {
	content, err := reactionContent(r.Content)
	if err != nil {
		return nil, err
	}
	return &model.Reaction{
		ID: r.NodeID(), DatabaseID: intp(r.ID), Content: content, CreatedAt: timestamp(r.CreatedAt), User: userOnly(r.User),
		Reactable: subject,
	}, nil
}

// reactionGroupModels are the eight groups of the subject's reactions. A
// group holds its subject (ReactionGroup.subject, and the identity its
// reactors resolver reads), and whether the viewer is among its actors.
func reactionGroupModels(groups []prproj.ReactionGroup, subject model.Reactable) ([]*model.ReactionGroup, error) {
	out := make([]*model.ReactionGroup, len(groups))
	for i, g := range groups {
		content, err := reactionContent(g.Content)
		if err != nil {
			return nil, err
		}
		out[i] = &model.ReactionGroup{
			Content: content, CreatedAt: optionalTimestamp(g.CreatedAt), Subject: subject, ViewerHasReacted: g.ViewerHasReacted,
			Users: &model.ReactingUserConnection{TotalCount: g.Count},
		}
	}
	return out, nil
}

// reviewRequestModel is a request for a review. pull is the pull request it
// was made on, which every caller has read already. One of a team that the
// viewer can't see has no reviewer (reviewerSeen).
func reviewRequestModel(q prproj.ReviewRequest, pull *model.PullRequest) *model.ReviewRequest {
	rr := &model.ReviewRequest{ID: q.NodeID(), DatabaseID: intp(q.ID), PullRequest: pull, AsCodeOwner: q.AsCodeOwner}
	switch {
	case q.Hidden:
	case q.Team != nil:
		rr.RequestedReviewer = teamModel(*q.Team)
	case q.Reviewer.Kind == orgproj.KindBot:
		rr.RequestedReviewer = botModel(q.Reviewer)
	default:
		rr.RequestedReviewer = userModel(q.Reviewer)
	}
	return rr
}
