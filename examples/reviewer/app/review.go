package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	// CheckName is the check to require in the base branch's rule, pinned to
	// this App.
	CheckName = "review"

	marker = "<!-- example-reviewer -->" // starts its one comment
)

// repo is a repository, as one installation reaches it.
type repo struct {
	app          *App
	installation int64
	name         string // owner/name
}

type pull struct {
	Number int    `json:"number"`
	State  string `json:"state"`
	Draft  bool   `json:"draft"`
	Head   struct {
		SHA string `json:"sha"`
	} `json:"head"`
}

type checkRun struct {
	ID         int64  `json:"id"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
}

func (r repo) client(ctx context.Context) (client, error) {
	return r.app.asInstallation(ctx, r.installation)
}

func (r repo) path(format string, args ...any) string {
	return "/repos/" + r.name + fmt.Sprintf(format, args...)
}

// review brings a pull request to the verdict its head deserves, from wherever
// it stands. A head that has its verdict is left alone, unless asked again.
func (r repo) review(ctx context.Context, number int, again bool) error {
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	var pr pull // as it is now, whatever head the App was told of
	if err := c.call(ctx, http.MethodGet, r.path("/pulls/%d", number), nil, &pr); err != nil {
		return err
	}
	if pr.State != "open" || pr.Draft {
		return nil
	}
	run, err := r.run(ctx, c, pr.Head.SHA)
	if err != nil || run.Status == "completed" && !again {
		return err
	}
	if run.ID == 0 || run.Status == "completed" { // else it is one that this App left unfinished
		if err := c.call(ctx, http.MethodPost, r.path("/check-runs"), map[string]any{"name": CheckName, "head_sha": pr.Head.SHA, "status": "in_progress"}, &run); err != nil {
			return err
		}
	}
	// From here until the run is completed the merge is held, so whatever goes
	// wrong, it isn't let through.
	diff, err := c.read(ctx, http.MethodGet, r.path("/pulls/%d", number), asDiff, nil)
	if err != nil {
		return err
	}
	var now pull
	if err := c.call(ctx, http.MethodGet, r.path("/pulls/%d", number), nil, &now); err != nil || now.Head.SHA != pr.Head.SHA {
		return err // the diff may be of the new head, whose delivery is on its way: no verdict on this one
	}
	open, err := r.settle(ctx, c, pr, findings(string(diff.body)))
	if err != nil {
		return err
	}
	conclusion, title := "success", "Nothing to settle"
	if open > 0 {
		conclusion, title = "failure", fmt.Sprintf("%d to settle", open)
	} else if err := r.approve(ctx, c, pr); err != nil {
		return err
	}
	if err := r.say(ctx, c, number, fmt.Sprintf("%s in %.7s.", title, pr.Head.SHA)); err != nil {
		return err
	}
	r.app.Log.Info("reviewed", "pull", fmt.Sprintf("%s#%d", r.name, number), "head", pr.Head.SHA, "check", conclusion)
	return c.call(ctx, http.MethodPatch, r.path("/check-runs/%d", run.ID), map[string]any{
		"conclusion": conclusion,
		"output":     map[string]any{"title": title, "summary": "Each TODO that is added has to go, or its thread has to be resolved."},
		"actions":    []map[string]any{{"label": "Review again", "description": "Read the diff once more", "identifier": "again"}},
	}, nil)
}

// rerun reviews again each open pull request with this head: none, if it is an
// old one. A check knows its pull requests, but not those from a fork.
func (r repo) rerun(ctx context.Context, sha string) error {
	pulls, err := r.open(ctx)
	if err != nil {
		return err
	}
	for _, p := range pulls {
		if p.Head.SHA == sha {
			if err := r.review(ctx, p.Number, true); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r repo) open(ctx context.Context) ([]pull, error) {
	c, err := r.client(ctx)
	if err != nil {
		return nil, err
	}
	return list[pull](ctx, c, r.path("/pulls?state=open&per_page=100"), "")
}

// run is the App's latest check run on a commit, or none.
func (r repo) run(ctx context.Context, c client, sha string) (checkRun, error) {
	runs, err := list[checkRun](ctx, c, r.path("/commits/%s/check-runs?check_name=%s&app_id=%d", sha, CheckName, r.app.id), "check_runs")
	if err != nil || len(runs) == 0 {
		return checkRun{}, err
	}
	return runs[0], nil
}

// settle has a thread for everything found in the diff, and resolves its own
// about what is gone. It is how many are open, of its own. A person resolving
// one settles it too.
func (r repo) settle(ctx context.Context, c client, pr pull, diff []finding) (open int, err error) {
	threads, err := r.threads(ctx, c, pr.Number)
	if err != nil {
		return 0, err
	}
	found := map[string]bool{} // by mark: the same words twice in a file are one thing to settle
	var fresh []map[string]any
	for _, f := range diff {
		mark := f.mark()
		if !found[mark] && !slices.ContainsFunc(threads, func(t thread) bool { return t.mark == mark }) {
			body := mark + "\nSettle this before the merge: `" + strings.ReplaceAll(f.text, "`", "'") + "`"
			fresh = append(fresh, map[string]any{"path": f.path, "line": f.line, "side": "RIGHT", "body": body})
		}
		found[mark] = true
	}
	if len(fresh) > 0 {
		if err := c.call(ctx, http.MethodPost, r.path("/pulls/%d/reviews", pr.Number), map[string]any{"commit_id": pr.Head.SHA, "event": "COMMENT", "comments": fresh}, nil); err != nil {
			return 0, err
		}
	}
	open = len(fresh)
	for _, t := range threads {
		if found[t.mark] && (!t.IsResolved || t.ResolvedBy.Login == r.app.bot) {
			open++
		}
		if err := r.keep(ctx, c, t, found[t.mark]); err != nil {
			return 0, err
		}
	}
	return open, nil
}

// keep resolves a thread about something gone, and reopens one that the App
// resolved about something that is back.
func (r repo) keep(ctx context.Context, c client, t thread, found bool) error {
	var change string
	switch {
	case !found && !t.IsResolved:
		change = "resolveReviewThread"
	case found && t.IsResolved && t.ResolvedBy.Login == r.app.bot:
		change = "unresolveReviewThread"
	default:
		return nil
	}
	return c.graphql(ctx, `mutation($id: ID!) { `+change+`(input: {threadId: $id}) { thread { id } } }`, map[string]any{"id": t.ID}, nil)
}

// thread is a review thread the App started. REST doesn't say whether one is
// resolved, and can't resolve it.
type thread struct {
	ID         string `json:"id"`
	IsResolved bool   `json:"isResolved"`
	ResolvedBy user   `json:"resolvedBy"`
	Comments   struct {
		Nodes []struct {
			Body            string `json:"body"`
			ViewerDidAuthor bool   `json:"viewerDidAuthor"`
		} `json:"nodes"`
	} `json:"comments"`

	mark string // of the finding it is about
}

const threadsQuery = `query($owner: String!, $name: String!, $number: Int!, $after: String) {
	repository(owner: $owner, name: $name) { pullRequest(number: $number) { reviewThreads(first: 100, after: $after) {
		nodes { id isResolved resolvedBy { login } comments(first: 1) { nodes { body viewerDidAuthor } } }
		pageInfo { hasNextPage endCursor }
	} } } }`

func (r repo) threads(ctx context.Context, c client, number int) ([]thread, error) {
	owner, name, _ := strings.Cut(r.name, "/")
	variables := map[string]any{"owner": owner, "name": name, "number": number}
	var mine []thread
	for {
		var data struct {
			Repository struct {
				PullRequest struct {
					ReviewThreads struct {
						Nodes    []thread `json:"nodes"`
						PageInfo struct {
							HasNextPage bool   `json:"hasNextPage"`
							EndCursor   string `json:"endCursor"`
						} `json:"pageInfo"`
					} `json:"reviewThreads"`
				} `json:"pullRequest"`
			} `json:"repository"`
		}
		if err := c.graphql(ctx, threadsQuery, variables, &data); err != nil {
			return nil, err
		}
		page := data.Repository.PullRequest.ReviewThreads
		for _, t := range page.Nodes {
			if len(t.Comments.Nodes) > 0 && t.Comments.Nodes[0].ViewerDidAuthor {
				t.mark, _, _ = strings.Cut(t.Comments.Nodes[0].Body, "\n")
				mine = append(mine, t)
			}
		}
		if !page.PageInfo.HasNextPage {
			return mine, nil
		}
		variables["after"] = page.PageInfo.EndCursor
	}
}

// approve approves the head it read, once. It counts only with contents:write.
func (r repo) approve(ctx context.Context, c client, pr pull) error {
	reviews, err := list[struct {
		User   user   `json:"user"`
		State  string `json:"state"`
		Commit string `json:"commit_id"`
	}](ctx, c, r.path("/pulls/%d/reviews?per_page=100", pr.Number), "")
	if err != nil {
		return err
	}
	for _, review := range reviews {
		if review.User.Login == r.app.bot && review.State == "APPROVED" && review.Commit == pr.Head.SHA {
			return nil
		}
	}
	return c.call(ctx, http.MethodPost, r.path("/pulls/%d/reviews", pr.Number), map[string]any{"commit_id": pr.Head.SHA, "event": "APPROVE"}, nil)
}

// say edits the App's one comment on a pull request, or posts it.
func (r repo) say(ctx context.Context, c client, number int, text string) error {
	comments, err := list[comment](ctx, c, r.path("/issues/%d/comments?per_page=100", number), "")
	if err != nil {
		return err
	}
	body := map[string]any{"body": marker + "\n" + text}
	for _, old := range comments {
		if old.User.Login == r.app.bot && strings.HasPrefix(old.Body, marker) {
			if old.Body == body["body"] {
				return nil
			}
			return c.call(ctx, http.MethodPatch, r.path("/issues/comments/%d", old.ID), body, nil)
		}
	}
	return c.call(ctx, http.MethodPost, r.path("/issues/%d/comments", number), body, nil)
}

// merge merges, if the one who asks could do it themselves: anyone who can read
// a pull request can comment on it. Whether it is ready is for the base branch's
// rule to say, not for the App.
func (r repo) merge(ctx context.Context, number int, asker string) error {
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	var may struct {
		Permission string `json:"permission"`
	}
	if err := c.call(ctx, http.MethodGet, r.path("/collaborators/%s/permission", url.PathEscape(asker)), nil, &may); err != nil {
		return err
	}
	if may.Permission != "admin" && may.Permission != "write" {
		return nil
	}
	var pr pull
	if err := c.call(ctx, http.MethodGet, r.path("/pulls/%d", number), nil, &pr); err != nil || pr.State != "open" {
		return err
	}
	got, err := c.send(ctx, http.MethodPut, r.path("/pulls/%d/merge", number), asJSON, map[string]any{"sha": pr.Head.SHA})
	r.app.Log.Info("asked to merge", "pull", fmt.Sprintf("%s#%d", r.name, number), "by", asker, "status", got.status)
	switch {
	case err != nil:
		return err
	case got.status == http.StatusOK:
		return r.say(ctx, c, number, fmt.Sprintf("Merged %.7s, as %s asked.", pr.Head.SHA, asker))
	case got.status == http.StatusMethodNotAllowed || got.status == http.StatusConflict: // not ready, or the head has moved
		return r.say(ctx, c, number, fmt.Sprintf("Not merged, as %s asked: %s", asker, got.message()))
	default:
		return fmt.Errorf("%w: the merge: %d %s", ErrGitHub, got.status, got.message())
	}
}

// finding is something wrong with a line of a diff.
type finding struct {
	path string
	line int // of the new file
	text string
}

// mark names the finding in the thread about it, so that it is found again when
// the line has moved.
func (f finding) mark() string {
	sum := sha256.Sum256([]byte(f.path + "\n" + f.text))
	return "<!-- example-reviewer " + hex.EncodeToString(sum[:8]) + " -->"
}

var hunk = regexp.MustCompile(`^@@ -\d+(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// findings is the App's judgement, and where a model goes: each line that a
// diff adds with a TODO on it.
func findings(diff string) []finding {
	var found []finding
	var path string
	var line, before, after int // where the hunk is, and how much is left of each side
	for l := range strings.Lines(diff) {
		l = strings.TrimSuffix(l, "\n")
		switch {
		case before > 0 || after > 0:
			if strings.HasPrefix(l, "+") && strings.Contains(l, "TODO") {
				found = append(found, finding{path, line, strings.TrimSpace(l[1:])})
			}
			switch {
			case strings.HasPrefix(l, "+"):
				line, after = line+1, after-1
			case strings.HasPrefix(l, "-"):
				before--
			case !strings.HasPrefix(l, `\`): // "\ No newline at end of file"
				line, before, after = line+1, before-1, after-1
			}
		case strings.HasPrefix(l, "+++ "):
			path = strings.TrimSuffix(l[4:], "\t")
			if unquoted, err := strconv.Unquote(path); err == nil { // a name git quotes
				path = unquoted
			}
			path = strings.TrimPrefix(path, "b/")
		default:
			if m := hunk.FindStringSubmatch(l); m != nil {
				before, line, after = count(m[1]), count(m[2]), count(m[3])
			}
		}
	}
	return found
}

// count is a number of a hunk's header, 1 where it is left out.
func count(s string) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return 1
}
