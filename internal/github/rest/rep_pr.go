package rest

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/render"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// Representations of the pull request domain (docs/rest-pull-requests.md):
// a pull request as pull-request (its own GET) and pull-request-simple (in a
// list), its changed files, commits, issue comments, reviews, review comments
// and reactions. Each is built as an obj from what prdb.Reader returns, the
// same reads GraphQL resolves from, so IDs, node IDs and URLs agree. Every
// field is modelled, derived from identity (a URL) or a documented constant
// (constants.go); what the twin has no cause for is cut in fields.txt.

// childPage is the window a pull request's nested list (labels, assignees,
// requested reviewers) is read with: all of them, as REST embeds them whole.
// GitHub caps labels at 100 and assignees at 10 per issue (believed, from the
// docs), so 100 holds every list the model can produce.
func childPage() statedb.PageArgs { return statedb.PageArgs{Size: 100} }

// pullURLs are a pull request's API URLs.
type pullURLs struct{ self, issue, repo string }

func (x *exchange) pullURLs(ref prdb.PullRef) pullURLs {
	repo := x.repoAPI(ref.Repo)
	return pullURLs{
		self:  fmt.Sprintf("%s/pulls/%d", repo, ref.Number),
		issue: fmt.Sprintf("%s/issues/%d", repo, ref.Number),
		repo:  repo,
	}
}

func webOf(ref prdb.PullRef) string { return webURL + ref.WebPath()[1:] }

// webOfIssue is an issue's web page: /issues/n, or /pull/n for a pull
// request's.
func webOfIssue(ref prdb.IssueRef) string { return webURL + ref.WebPath()[1:] }

// issueAPI is an issue's API URL, a pull request's included.
func (x *exchange) issueAPI(ref prdb.IssueRef) string {
	return fmt.Sprintf("%s/issues/%d", x.repoAPI(ref.Repo), ref.Number)
}

func link(href string) *obj { return newObj().set("href", href) }

// restState is REST's state: merged is closed (with merged true on the full
// representation).
func restState(s prdomain.State) string {
	if s == prdomain.Open {
		return stateOpen
	}
	return stateClosed
}

// REST's states of a pull request and a milestone.
const (
	stateOpen   = "open"
	stateClosed = "closed"
)

// autoMerge is a pull request's auto-merge as it was enabled, null while it
// isn't: its title and message are null unless they were given
// (docs/domain-pull-requests.md#auto-merge).
func (x *exchange) autoMerge(p prdb.Pull) any {
	am := p.AutoMerge
	if am == nil {
		return nil
	}
	return newObj().set("enabled_by", x.simpleUser(am.EnabledBy.Actor)).set(fieldMergeMethod, string(am.Method)).
		set("commit_title", optString(am.Title)).set("commit_message", optString(am.Message))
}

// pullObj builds the fields pull-request-simple and pull-request share. full
// adds the single GET's own fields (counts, merge state).
func (s *service) pullObj(ctx context.Context, x *exchange, v auth.Viewer, p prdb.Pull, full bool) (*obj, error) {
	u := x.pullURLs(p.PullRef)
	statuses := u.repo + "/statuses/" + p.HeadSHA
	labels, err := s.labels(ctx, x, v, p.IssueID())
	if err != nil {
		return nil, err
	}
	users, reviewers, teams, err := s.people(ctx, x, v, p)
	if err != nil {
		return nil, err
	}
	head, err := s.branchObj(ctx, x, p.HeadRepository, p.HeadOwner, p.HeadBranch, p.HeadSHA)
	if err != nil {
		return nil, err
	}
	base, err := s.branchObj(ctx, x, &p.Repository, p.Repository.Owner, p.BaseBranch, p.BaseSHA)
	if err != nil {
		return nil, err
	}
	o := newObj().
		set("url", u.self).set("id", p.ID).set("node_id", p.NodeID()).set("html_url", webOf(p.PullRef)).
		set("diff_url", webOf(p.PullRef)+".diff").set("patch_url", webOf(p.PullRef)+".patch").set("issue_url", u.issue).
		set("commits_url", u.self+"/commits").set("review_comments_url", u.self+"/comments").
		set("review_comment_url", u.repo+"/pulls/comments{/number}").set("comments_url", u.issue+"/comments").
		set("statuses_url", statuses).set("number", p.Number).set("state", restState(p.State)).set("locked", p.Locked).
		set("title", p.Title).set("user", x.simpleUser(p.Author.Actor)).set("body", optString(p.Body)).
		set("labels", labels).set("milestone", nil).set("active_lock_reason", optString(p.LockReason)).
		set("created_at", timestamp(p.CreatedAt)).set("updated_at", timestamp(p.UpdatedAt)).
		set("closed_at", optTimestamp(p.ClosedAt)).set("merged_at", optTimestamp(p.MergedAt))
	if x.version == Version20221128 {
		o.set("merge_commit_sha", mergeCommitSHA(p))
		var first any
		if len(users) > 0 {
			first = users[0]
		}
		o.set("assignee", first)
	}
	if p.Milestone != nil {
		o.set("milestone", x.milestone(*p.Milestone))
	}
	if err := x.renderedBody(o, p.Body); err != nil {
		return nil, err
	}
	o.set("assignees", users).set("requested_reviewers", reviewers).set("requested_teams", teams).
		set("head", head).set("base", base).
		set("_links", newObj().
			set("comments", link(u.issue+"/comments")).set("commits", link(u.self+"/commits")).
			set("statuses", link(statuses)).set("html", link(webOf(p.PullRef))).set("issue", link(u.issue)).
			set("review_comments", link(u.self+"/comments")).set("review_comment", link(u.repo+"/pulls/comments{/number}")).
			set("self", link(u.self))).
		set("author_association", string(p.AuthorAssociation)).set("auto_merge", x.autoMerge(p)).set("draft", p.IsDraft)
	if !full {
		return o, nil
	}
	s.pulls.NoteMissing(ctx, p.Repository, p.HeadSHA)
	return x.fullPull(o, p), nil
}

// assignees are an issue's assignees (a pull request's by its issue ID).
func (s *service) assignees(ctx context.Context, x *exchange, v auth.Viewer, issueID int64) ([]*obj, error) {
	assignees, err := s.pulls.Assignees(ctx, v, issueID, childPage())
	if err != nil {
		return nil, fmt.Errorf("assignees: %w", err)
	}
	users := make([]*obj, len(assignees.Items))
	for i, a := range assignees.Items {
		users[i] = x.simpleUser(a.Actor)
	}
	return users, nil
}

// people are a pull request's assignees, and its requested reviewers: the
// users and the teams.
func (s *service) people(ctx context.Context, x *exchange, v auth.Viewer, p prdb.Pull) (users, reviewers, teams []*obj, err error) {
	if users, err = s.assignees(ctx, x, v, p.IssueID()); err != nil {
		return nil, nil, nil, err
	}
	if reviewers, teams, err = s.reviewRequests(ctx, x, v, p); err != nil {
		return nil, nil, nil, err
	}
	return users, reviewers, teams, nil
}

// reviewRequests are the users and the teams asked to review a pull
// request, each in the order asked. A team is as a list shows it (team,
// with its parent: captured, graphql-shape 009, 010 and 068).
func (s *service) reviewRequests(ctx context.Context, x *exchange, v auth.Viewer, p prdb.Pull) (users, teams []*obj, err error) {
	requests, err := s.pulls.ReviewRequests(ctx, v, p.ID, childPage())
	if err != nil {
		return nil, nil, fmt.Errorf("review requests: %w", err)
	}
	users, teams = []*obj{}, []*obj{}
	for _, r := range requests.Items {
		if r.Hidden {
			continue // of a team the App can't see: not listed (believed)
		}
		if r.Team == nil {
			users = append(users, x.simpleUser(r.Reviewer.Actor))
			continue
		}
		o, err := s.teamInList(ctx, x, v, *r.Team)
		if err != nil {
			return nil, nil, err
		}
		teams = append(teams, o)
	}
	return users, teams, nil
}

// teamInList is a team as a list shows it, with its parent as the viewer
// sees it (parentOf).
func (s *service) teamInList(ctx context.Context, x *exchange, v auth.Viewer, t orgdb.Team) (*obj, error) {
	parent, err := s.parentOf(ctx, v, t)
	if err != nil {
		return nil, err
	}
	return x.team(t, parent, ""), nil
}

// fullPull adds the single GET's own fields: merge state and counts.
func (x *exchange) fullPull(o *obj, p prdb.Pull) *obj {
	known, ok := p.Mergeable()
	var mergeable any
	if known {
		mergeable = ok
	}
	var mergedBy any
	if p.MergedBy != nil {
		mergedBy = x.simpleUser(p.MergedBy.Actor)
	}
	var rebaseable any
	if known, ok := p.Rebaseable(); known {
		rebaseable = ok
	}
	return o.set("merged", p.State == prdomain.Merged).set("mergeable", mergeable).set("rebaseable", rebaseable).
		set("mergeable_state", strings.ToLower(p.MergeState())).set("merged_by", mergedBy).set("comments", p.Comments).set("review_comments", p.ReviewComments).
		set("maintainer_can_modify", p.MaintainerCanModify).set("commits", p.Commits).
		set("additions", p.Additions).set("deletions", p.Deletions).set("changed_files", p.ChangedFiles)
}

// mergeCommitSHA is the merge commit of a merged pull request, and the test
// merge's of one that isn't (captured): null while it conflicts, and the one
// readable before while mergeable is hidden (merge-gate 051 and 082). The
// twin's test merge SHAs are its own (docs/domain-pull-requests.md
// "Mergeability").
func mergeCommitSHA(p prdb.Pull) any {
	switch {
	case p.MergeCommit != nil:
		return p.MergeCommit.SHA
	case p.TestMergeSHA != "":
		return p.TestMergeSHA
	}
	return nil
}

// branchObj is head or base: a branch of the repository it is in (the base,
// or for a head a fork), labelled with the repository owner's login. The
// repository is branchRepo's. A head whose fork is gone has a null repo and
// keeps its label and user (captured 2026-12-02, forks 047).
func (s *service) branchObj(ctx context.Context, x *exchange, r *orgdb.Repo, owner orgdb.Actor, ref, sha string) (*obj, error) {
	var repo any
	if r != nil {
		raw, err := s.branchRepo(ctx, x, *r)
		if err != nil {
			return nil, err
		}
		repo = raw
	}
	return newObj().set("label", owner.Login+":"+ref).set("ref", ref).set(repoWord, repo).
		set("sha", sha).set("user", x.simpleUser(owner)), nil
}

// branchRepo is the repository of a branch, made once for an answer, as most pull requests of a
// list have the same at both ends. It is shown without the viewer's permissions (observed
// 2026-11-29: head.repo and base.repo have no permissions key), which is what repoObj
// gives an anonymous viewer.
func (s *service) branchRepo(ctx context.Context, x *exchange, r orgdb.Repo) (json.RawMessage, error) {
	if raw, ok := x.branchRepos[r.ID]; ok {
		return raw, nil
	}
	o, err := s.repoObj(ctx, x, "", r)
	if err != nil {
		return nil, err
	}
	raw, err := o.MarshalJSON()
	if err != nil {
		return nil, err
	}
	if x.branchRepos == nil {
		x.branchRepos = map[int64]json.RawMessage{}
	}
	x.branchRepos[r.ID] = raw
	return raw, nil
}

// labels are a pull request's labels in creation order (believed: GitHub's
// REST order isn't recorded; GraphQL's default is creation).
func (s *service) labels(ctx context.Context, x *exchange, v auth.Viewer, issueID int64) ([]*obj, error) {
	page, err := s.pulls.Labels(ctx, v, issueID, prdb.LabelsByCreated, false, childPage())
	if err != nil {
		return nil, fmt.Errorf("labels: %w", err)
	}
	out := make([]*obj, len(page.Items))
	for i, l := range page.Items {
		out[i] = x.labelObj(l)
	}
	return out, nil
}

// milestone is nullable-milestone. Its issue counts are the pull requests in
// it, as the twin has no issues.
func (x *exchange) milestone(m prdb.Milestone) *obj {
	api := fmt.Sprintf("%s/milestones/%d", x.repoAPI(m.Repo), m.Number)
	state := "open"
	if m.Closed {
		state = stateClosed
	}
	return newObj().
		set("url", api).set("html_url", fmt.Sprintf("%s%s/milestone/%d", webURL, m.Repo, m.Number)).
		set("labels_url", api+"/labels").set("id", m.ID).set("node_id", m.NodeID()).set("number", m.Number).
		set("state", state).set("title", m.Title).set("description", optString(m.Description)).
		set("creator", x.simpleUser(m.Creator.Actor)).set("open_issues", m.OpenIssues).set("closed_issues", m.ClosedIssues).
		set("created_at", timestamp(m.CreatedAt)).set("updated_at", timestamp(m.UpdatedAt)).
		set("closed_at", optTimestamp(m.ClosedAt)).set("due_on", optTimestamp(m.DueOn))
}

// file is a diff-entry. The blob, raw and contents URLs name the head commit,
// or the base commit for a removed file, with the path escaped as one
// segment ("/" is %2F); its sha is the blob there (observed 2026-11-29).
// patch is absent when GitHub shows none (binary, too large, or empty), and
// previous_filename is sent only for a rename, last (observed 2026-12-01).
func (x *exchange) file(p prdb.Pull, f prdb.File) *obj {
	return x.fileAt(p.Repo, p.HeadSHA, p.BaseSHA, f)
}

// fileAt is a changed file of repo from base to head: its URLs name head,
// or base for a removed file (observed: a pull request's base, a commit's
// parent).
func (x *exchange) fileAt(repo, head, base string, f prdb.File) *obj {
	at := head
	if f.Status == "removed" {
		at = base
	}
	path := url.PathEscape(f.Path)
	raw := localDownloadURL(x.api, mediaRaw, repo, at, f.Path)
	if x.canonicalDownloads {
		raw = fmt.Sprintf("%s%s/raw/%s/%s", webURL, repo, at, path)
	}
	return newObj().
		set("sha", f.BlobSHA).set("filename", f.Path).set("status", f.Status).
		set("additions", f.Additions).set("deletions", f.Deletions).set("changes", f.Additions+f.Deletions).
		set("blob_url", fmt.Sprintf("%s%s/blob/%s/%s", webURL, repo, at, path)).
		set("raw_url", raw).
		set("contents_url", fmt.Sprintf("%s/contents/%s?ref=%s", x.repoAPI(repo), path, at)).
		setIf(f.Patch != "", "patch", f.Patch).
		setIf(f.PreviousPath != "", "previous_filename", f.PreviousPath)
}

// commit is a commit in a list: git's identities and REST's accounts for
// them (null for an email that maps to none), its tree and parents.
func (x *exchange) commit(c prdb.Commit) *obj {
	api := x.repoAPI(c.Repo)
	parents := make([]*obj, len(c.ParentSHAs))
	for i, sha := range c.ParentSHAs {
		parents[i] = newObj().set("sha", sha).set("url", api+"/commits/"+sha).
			set("html_url", fmt.Sprintf("%s%s/commit/%s", webURL, c.Repo, sha))
	}
	gitUser := func(g prdb.GitIdentity) *obj {
		return newObj().set("name", g.Name).set("email", g.Email).set("date", timestamp(g.At))
	}
	account := func(g prdb.GitIdentity) any {
		if g.User == nil {
			return nil
		}
		return x.simpleUser(g.User.Actor)
	}
	return newObj().
		set("url", api+"/commits/"+c.SHA).set("sha", c.SHA).set("node_id", c.NodeID()).
		set("html_url", fmt.Sprintf("%s%s/commit/%s", webURL, c.Repo, c.SHA)).
		set("comments_url", api+"/commits/"+c.SHA+"/comments").
		set("commit", newObj().
			set("url", api+"/git/commits/"+c.SHA).set("author", gitUser(c.Author)).set("committer", gitUser(c.Committer)).
			set("message", c.Message).set("comment_count", commitCommentCount(c)).
			set("tree", newObj().set("sha", c.TreeSHA).set("url", api+"/git/trees/"+c.TreeSHA)).
			set("verification", verification(c))).
		set("author", account(c.Author)).set("committer", account(c.Committer)).set("parents", parents)
}

// reactions is the reaction-rollup of an issue or a comment on one (by the
// issue's ID, a pull request's issue ID for its own): every content's count,
// and the URL of its reactions.
func (s *service) reactions(ctx context.Context, v auth.Viewer, issueID int64, subject prdomain.Subject, id int64, api string) (*obj, error) {
	groups, err := s.pulls.ReactionGroups(ctx, v, issueID, subject, id)
	if err != nil {
		return nil, fmt.Errorf("reaction groups: %w", err)
	}
	counts := map[prdomain.Content]int{}
	total := 0
	for _, g := range groups {
		counts[g.Content] = g.Count
		total += g.Count
	}
	o := newObj().set("url", api+"/reactions").set("total_count", total)
	for _, c := range prdb.ReactionContents() {
		o.set(string(c), counts[c])
	}
	return o, nil
}

// commentApp is a comment's performed_via_github_app: the App whose bot wrote
// it, whoever is reading, and null for a person's (observed on public
// repositories, 2026-12-22). Every reader of the comment sees a private App
// too, as on a check run (believed). A review and a review comment have no
// such key at all, and an issue's event has it null even for a bot's
// (docs/app-writers.md#who-wrote-it).
func (s *service) commentApp(ctx context.Context, x *exchange, author orgdb.Account) (any, error) {
	if author.Kind != orgdb.KindBot {
		return nil, nil //nolint:nilnil // null: no App
	}
	a, err := s.reader.AppByID(ctx, author.ID) // a bot has its App's ID
	if err != nil {
		return nil, fmt.Errorf("the comment's App: %w", err)
	}
	return s.appObj(x, a, nil)
}

// issueComment is an issue comment, on a plain issue or a pull request.
func (s *service) issueComment(ctx context.Context, x *exchange, v auth.Viewer, c prdb.IssueComment) (*obj, error) {
	app, err := s.commentApp(ctx, x, c.Author)
	if err != nil {
		return nil, err
	}
	api := fmt.Sprintf("%s/issues/comments/%d", x.repoAPI(c.Repo), c.ID)
	reactions, err := s.reactions(ctx, v, c.IssueRef.ID, prdomain.OnIssueComment, c.ID, api)
	if err != nil {
		return nil, err
	}
	o := newObj().set("id", c.ID).set("node_id", c.NodeID()).set("url", api)
	raw, text, htmlBody := x.bodyReps()
	if raw {
		o.set("body", c.Body)
	}
	if text || htmlBody {
		if !render.Plain(c.Body) {
			return nil, x.notImplemented("body_text and body_html of a comment with Markdown, a mention, a link or more than one line (the twin renders only plain single-line text)")
		}
		o.setIf(text, "body_text", c.Body).setIf(htmlBody, "body_html", render.HTML(c.Body))
	}
	return o.set("html_url", fmt.Sprintf("%s#issuecomment-%d", webOfIssue(c.IssueRef), c.ID)).
		set("user", x.simpleUser(c.Author.Actor)).
		set("created_at", timestamp(c.CreatedAt)).set("updated_at", timestamp(c.UpdatedAt)).
		set("issue_url", x.issueAPI(c.IssueRef)).set("author_association", string(c.AuthorAssociation)).
		set("performed_via_github_app", app).set("reactions", reactions).
		set("pin", x.commentPin(c)).set("minimized", commentMinimized(c)), nil
}

// bodyReps are the representations of a comment's body the request asked
// for (media.go): body by default and for raw, body_text for text,
// body_html for html, all three for full (captured: media-types 54 and 55).
func (x *exchange) bodyReps() (raw, text, html bool) {
	if len(x.bodies) == 0 {
		return true, false, false
	}
	for _, p := range x.bodies {
		raw, text, html = raw || p == mediaRaw || p == mediaFull, text || p == mediaText || p == mediaFull, html || p == mediaHTML || p == mediaFull
	}
	return raw, text, html
}

// renderedBody adds the body_html and body_text the request asked for to a
// pull request or an issue, beside its body, which stays whichever was asked
// (captured for a pull request: media-types 48 to 50; an issue is asked only
// for raw and full, servesBody). body_text is GraphQL's bodyText. A body the
// twin can't render, and none at all, whose rendering no capture shows, is
// not implemented.
func (x *exchange) renderedBody(o *obj, written *string) error {
	_, text, html := x.bodyReps()
	if !text && !html {
		return nil
	}
	var body string
	if written != nil {
		body = *written
	}
	plain, ok := render.Text(body)
	if body == "" || !ok || html && !render.Plain(body) {
		return x.notImplemented("body_text and body_html of an empty body, or one with Markdown, a link or a mention (the twin renders only plain text)")
	}
	o.setIf(html, "body_html", render.HTML(body)).setIf(text, "body_text", plain)
	return nil
}

// commentPin is a comment's pin: null while it isn't pinned (captured:
// every comment of issues-rest), else when and by whom (captured: 125).
func (x *exchange) commentPin(c prdb.IssueComment) any {
	if c.Pin == nil {
		return nil
	}
	return newObj().set("pinned_at", timestamp(c.Pin.At)).set("pinned_by", x.simpleUser(c.Pin.By.Actor))
}

// review is a pull-request-review. A pending one has no submitted_at at all,
// not a null (captured 2026-12-02, review-extras).
func (x *exchange) review(r prdb.Review) *obj {
	html := fmt.Sprintf("%s#pullrequestreview-%d", webOf(r.PullRef), r.ID)
	self := x.pullURLs(r.PullRef).self
	return newObj().
		set("id", r.ID).set("node_id", r.NodeID()).set("user", x.simpleUser(r.Author.Actor)).set("body", r.Body).
		set("state", string(r.State)).set("is_copilot_code_review", copilotReview()).
		set("copilot_code_review_effort", nil).
		set("html_url", html).set("pull_request_url", self).
		set("_links", newObj().set("html", link(html)).set("pull_request", link(self))).
		setIf(r.SubmittedAt != nil, "submitted_at", optTimestamp(r.SubmittedAt)).set("commit_id", r.CommitSHA).
		set("author_association", string(r.AuthorAssociation))
}

// reviewComment is a review comment: pull-request-review-comment (where), or
// review-comment in a review's list, which has no line or side fields
// (observed 2026-11-29). line and start_line are null when outdated; a
// one-line comment has null start fields (observed). A file-level comment
// reads subject_type file, line and original_line 1 on the RIGHT side
// (captured 2026-12-02).
func (s *service) reviewComment(ctx context.Context, x *exchange, v auth.Viewer, c prdb.ReviewComment, where bool) (*obj, error) {
	api := fmt.Sprintf("%s/pulls/comments/%d", x.repoAPI(c.Repo), c.ID)
	html := fmt.Sprintf("%s#discussion_r%d", webOf(c.PullRef), c.ID)
	self := x.pullURLs(c.PullRef).self
	reactions, err := s.reactions(ctx, v, c.IssueID(), prdomain.OnReviewComment, c.ID, api)
	if err != nil {
		return nil, err
	}
	o := newObj().
		set("is_copilot_code_review", copilotReview()).set("copilot_code_review_severity", nil).
		set("copilot_code_review_sources", []any{}).
		set("url", api).set("pull_request_review_id", c.ReviewID).set("id", c.ID).set("node_id", c.NodeID()).
		set("diff_hunk", c.DiffHunk).set("path", c.Path).set("position", c.Position).set("original_position", c.OriginalPosition).
		set("commit_id", c.CommitSHA).set("original_commit_id", c.OriginalCommitSHA).
		setIf(c.ReplyToID != 0, "in_reply_to_id", c.ReplyToID).
		set("user", x.simpleUser(c.Author.Actor)).set("body", c.Body).
		set("created_at", timestamp(c.CreatedAt)).set("updated_at", timestamp(c.UpdatedAt)).
		set("html_url", html).set("pull_request_url", self).set("author_association", string(c.AuthorAssociation)).
		set("_links", newObj().set("self", link(api)).set("html", link(html)).set("pull_request", link(self))).
		set("reactions", reactions)
	if !where {
		return o, nil
	}
	var startSide any
	if c.OriginalStartLine != nil {
		startSide = c.StartSide // its range's start's side (captured RIGHT, review-extras 052; across the sides believed, card 134)
	}
	return o.set("start_line", optInt(c.StartLine)).set("original_start_line", optInt(c.OriginalStartLine)).
		set("start_side", startSide).set("line", optInt(c.Line)).set("original_line", c.OriginalLine).
		set("side", c.Side).set("subject_type", string(c.SubjectType)), nil
}

// reaction is one reaction.
func (x *exchange) reaction(r prdb.Reaction) *obj {
	return newObj().set("id", r.ID).set("node_id", r.NodeID()).set("user", x.simpleUser(r.User.Actor)).
		set("content", string(r.Content)).set("created_at", timestamp(r.CreatedAt))
}

func optInt(n *int) any {
	if n == nil {
		return nil
	}
	return *n
}

func optTimestamp(t *time.Time) any {
	if t == nil {
		return nil
	}
	return timestamp(*t)
}
