package rest

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// The payload of a push (docs/webhooks.md#payloads). REST has nothing in its
// shape, so it is made here, from the commits REST's compare lists.

const (
	// maxPushCommits and maxPushFiles are the most commits a push lists and
	// files a commit in it, from the schema's descriptions.
	maxPushCommits = 2048
	maxPushFiles   = 3000

	zeroSHA     = "0000000000000000000000000000000000000000"
	compareSHA  = 12 // digits of each commit in a compare URL (published samples)
	pushOnOther = "a new ref with commits that another ref already had: which are its pushed commits isn't documented (open question W51)"
)

// pushPayload is a ref made, moved or deleted. base_ref, the pusher's email and
// a few fields that no document settles are left out (webhooktest/omitted.txt).
func pushPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, ok := p.About.(webhook.AboutPush)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	r, err := s.reader.RepoByID(ctx, x.viewer, p.Repo)
	if err != nil {
		return nil, fmt.Errorf("payload repository: %w", err)
	}
	g, err := s.gitObjects(ctx, x, x.viewer, r.FullName())
	if err != nil {
		return nil, err
	}
	was, err := about.Was(ctx)
	if err != nil {
		return nil, fmt.Errorf("payload refs: %w", err)
	}
	pushed := pushedRef{s: s, x: x, g: g, about: about, was: was}
	shas, compare, err := pushed.commits(webURL + r.FullName())
	if err != nil {
		return nil, err
	}
	commits := make([]*obj, 0, len(shas))
	for _, sha := range shas {
		c, err := pushed.commit(ctx, sha)
		if err != nil {
			return nil, err
		}
		distinct, known, err := pushed.distinct(ctx, sha)
		if err != nil {
			return nil, err
		}
		commits = append(commits, c.setIf(known, "distinct", distinct))
	}
	var head any
	switch {
	case len(commits) > 0:
		head = commits[len(commits)-1]
	case about.After != "":
		// It was pushed before, and yet the published sample of a ref made at a
		// known commit has it distinct: left out (open question W56).
		if head, err = pushed.commit(ctx, about.After); err != nil {
			return nil, err
		}
	}
	forced := about.Before != "" && about.After != "" && !g.Store.IsAncestor(about.Before, about.After)
	return newObj().set("ref", about.Ref).set("before", orZeros(about.Before)).set("after", orZeros(about.After)).
		set("created", about.Before == "").set("deleted", about.After == "").set("forced", forced).
		setIf(compare != "", "compare", compare).set("commits", commits).set("head_commit", head).
		set("pusher", newObj().set("name", p.Sender)), nil
}

func orZeros(sha string) string {
	if sha == "" {
		return zeroSHA
	}
	return sha
}

// pushedRef is one ref's push, with the repository's git database after it.
type pushedRef struct {
	s     *service
	x     *exchange
	g     prdb.GitObjects
	about webhook.AboutPush
	// was is the repository before the write.
	was prdb.PushState
}

// commits are the pushed commits, oldest first, and the URL that shows them:
// the schema's "all commits that are included in the compare", from the old
// commit, or for a new ref from the default branch's, or without one the whole
// history. The URL is empty where no document or sample gives its form.
func (p pushedRef) commits(repo string) (shas []string, compare string, err error) {
	before, after := p.about.Before, p.about.After
	switch {
	case after == "":
		return nil, repo + "/compare/" + before[:compareSHA] + "..." + zeroSHA[:compareSHA], nil
	case before != "":
		shas, ok := p.between(before)
		if !ok {
			return nil, "", p.x.notImplemented("a push between commits that share no history: what its commits are isn't documented (open question W60)")
		}
		return shas, repo + "/compare/" + before[:compareSHA] + "..." + after[:compareSHA], p.capped(shas)
	}
	shas, based := p.between(p.was.Default())
	if !based {
		shas = p.g.Store.Between("", after)
	}
	if slices.ContainsFunc(shas, p.reached) {
		return nil, "", p.x.notImplemented(pushOnOther)
	}
	switch {
	case based:
		_, name, _ := strings.Cut(strings.TrimPrefix(p.about.Ref, "refs/"), "/")
		compare = repo + "/compare/" + escapedPath(name)
	case len(shas) == 1:
		compare = repo + "/commit/" + after
	}
	return shas, compare, p.capped(shas)
}

func (p pushedRef) capped(shas []string) error {
	if len(shas) > maxPushCommits {
		return p.x.notImplemented(fmt.Sprintf("a push of %d commits: which %d of them it lists isn't documented (open question W58)", len(shas), maxPushCommits))
	}
	return nil
}

// between are the commits from another commit to the pushed one, as REST's
// compare has them, and whether they share any history.
func (p pushedRef) between(from string) ([]string, bool) {
	base, ok := p.g.Store.Commit(from)
	head, there := p.g.Store.Commit(p.about.After)
	if !ok || !there {
		return nil, false
	}
	c, ok := p.g.Compare(base, head)
	return c.Ahead, ok
}

// reached reports whether a ref reached the commit before the push.
func (p pushedRef) reached(sha string) bool {
	for _, ref := range p.was.Refs {
		if tip, ok := p.g.Commit(ref.SHA); ok && p.g.Store.IsAncestor(sha, tip.SHA) {
			return true
		}
	}
	return false
}

// distinct is the schema's "whether this commit is distinct from any that have
// been pushed before". It isn't known of one that the repository had and no ref
// reached, unless it was made over the API, nor of one that a ref written
// together with this one may have brought (open question W56).
func (p pushedRef) distinct(ctx context.Context, sha string) (distinct, known bool, err error) {
	had, made, err := p.s.pulls.HadCommit(ctx, p.g.RepoID, sha, p.was.Seq)
	switch {
	case err != nil:
		return false, false, fmt.Errorf("a pushed commit: %w", err)
	case !had:
		return true, true, nil
	case p.reached(sha):
		return false, !p.about.Several, nil
	}
	return true, made, nil
}

// commit is a commit in the shape a push has, as the published samples have it:
// github.com's URL, and the logins of its author and committer where their
// emails are an account's.
func (p pushedRef) commit(ctx context.Context, sha string) (*obj, error) {
	c, err := p.s.pulls.Commit(ctx, p.x.viewer, p.g.RepoID, sha)
	if err != nil {
		return nil, fmt.Errorf("payload commit: %w", err)
	}
	stored, ok := p.g.Store.Commit(sha)
	if !ok {
		return nil, fmt.Errorf("%w: pushed commit %s isn't in the repository", ErrRepresentation, sha)
	}
	paths := p.g.Store.CommitPaths(stored)
	if paths.Len() > maxPushFiles {
		return nil, p.x.notImplemented(fmt.Sprintf("a pushed commit that changes %d files: which %d of them it lists isn't documented (open question W58)", paths.Len(), maxPushFiles))
	}
	o := suiteCommit(c).set("url", webURL+c.Repo+"/commit/"+sha).
		set("added", paths.Added).set("removed", paths.Removed).set("modified", paths.Modified)
	for key, who := range map[string]prdb.GitIdentity{"author": c.Author, "committer": c.Committer} {
		if who.User != nil {
			o.set(key, newObj().set("name", who.Name).set("email", who.Email).set("username", who.User.Login))
		}
	}
	return o, nil
}

// pushRepository turns REST's repository into a push's own variant, as every
// published sample has it: github.com's URL, two times in seconds since 1970,
// and older names for some fields (open question W57).
func (x *exchange) pushRepository(repo *obj, r orgdb.Repo) {
	repo.set("url", webURL+r.FullName()).set("created_at", r.CreatedAt.Unix()).
		set("owner", x.simpleUser(r.Owner).set("name", r.Owner.Login)).
		set("stargazers", repo.vals["stargazers_count"]).set("master_branch", r.DefaultBranch).
		setIf(r.Owner.Kind == orgdb.KindOrganization, "organization", r.Owner.Login)
	if r.PushedAt != nil {
		repo.set("pushed_at", r.PushedAt.Unix())
	}
}
