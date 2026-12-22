package rest

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The rest of milestone 3's repository reads and forks (card 112,
// docs/domain-git.md#tags-contributors-forks-templates-and-commit-search): tags, contributors, the
// hash algorithm, create-fork and create-using-template.

// tagsPrefix is where a tag's ref lives.
const tagsPrefix = "refs/tags/"

// ReposListTags is GET /repos/{owner}/{repo}/tags: every tag, lightweight or
// annotated (peeled to its commit), newest version first as git's
// -v:refname sorts them, with archive URLs by ref (captured: page-cap 002 to
// 005 on cli/cli, where v2.100.0 comes before v2.99.0). The node ID is the
// ref's (captured: git-rest 236 and 563; cli/cli, a repository from before
// 2021, gave the legacy "03:Ref..." format, which the twin's repositories
// never have), and Last-Modified the repository's updated_at, as the other
// git reads (captured: 236 and 563 matched matching-refs'). An empty
// repository lists none (believed).
func (s *service) ReposListTags(ctx context.Context, params oas.ReposListTagsParams) (*oas.ReposListTagsOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	x.lastModified = r.UpdatedAt
	g, err := s.gitObjects(ctx, x, v, r.FullName())
	if err != nil {
		return nil, err
	}
	var names []string
	for _, ref := range g.Store.Refs() {
		if name, ok := strings.CutPrefix(ref, tagsPrefix); ok {
			names = append(names, name)
		}
	}
	slices.SortStableFunc(names, func(a, b string) int { return versionCompare(b, a) })
	args := pg.args()
	api := x.repoAPI(r.FullName())
	var objs []*obj
	for i := args.Offset; i < len(names) && i < args.Offset+args.Size; i++ {
		ref := tagsPrefix + names[i]
		c, ok := g.Commit(ref)
		if !ok {
			// A tag of a tree or a blob: GitHub's answer isn't known.
			return nil, x.notImplemented("a list of tags with a tag of other than a commit")
		}
		objs = append(objs, newObj().set("name", names[i]).
			set("zipball_url", api+"/zipball/"+ref).set("tarball_url", api+"/tarball/"+ref).
			set("commit", newObj().set("sha", c.SHA).set("url", api+"/commits/"+c.SHA)).
			set("node_id", ids.NodeRef(r.ID, ref)))
	}
	items, err := decodeAll[oas.Tag](objs)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []oas.Tag{}
	}
	link := x.link(fmt.Sprintf("/repositories/%d/tags", r.ID), pg, len(names))
	return &oas.ReposListTagsOKHeaders{Link: optLink(link), Response: items}, nil
}

// versionCompare orders two names as git's version sort does: runs of
// digits compare as numbers, everything else byte by byte.
func versionCompare(a, b string) int {
	for a != "" && b != "" {
		da, db := isDigit(a[0]), isDigit(b[0])
		if da && db {
			na, ra := digitRun(a)
			nb, rb := digitRun(b)
			na, nb = strings.TrimLeft(na, "0"), strings.TrimLeft(nb, "0")
			if c := cmpInt(len(na), len(nb)); c != 0 {
				return c
			}
			if c := strings.Compare(na, nb); c != 0 {
				return c
			}
			a, b = ra, rb
			continue
		}
		if a[0] != b[0] {
			return cmpInt(int(a[0]), int(b[0]))
		}
		a, b = a[1:], b[1:]
	}
	return cmpInt(len(a), len(b))
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// digitRun splits s after its leading digits.
func digitRun(s string) (digits, rest string) {
	i := 0
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	return s[:i], s[i:]
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// hashSHA1 is every repository's hash algorithm: the twin makes no SHA-256
// repositories (gitmodel hashes with SHA-1).
const hashSHA1 = oas.RepositoryHashAlgorithmHashAlgorithmSHA1

// ReposGetHashAlgorithm is GET /repos/{owner}/{repo}/hash-algorithm: sha1,
// for any repository the viewer can read (believed, from the description:
// not captured).
func (s *service) ReposGetHashAlgorithm(ctx context.Context, params oas.ReposGetHashAlgorithmParams) (oas.ReposGetHashAlgorithmRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if _, err := s.repo(ctx, x, v, params.Owner, params.Repo); err != nil {
		return nil, err
	}
	return &oas.RepositoryHashAlgorithm{HashAlgorithm: hashSHA1}, nil
}

// contributor is one line of the contributors list: an account, or with
// anon an email no account has.
type contributor struct {
	user        *obj
	email, name string
	count       int
	first       int // where it first appears in the history, newest first
}

// ReposListContributors is GET /repos/{owner}/{repo}/contributors: the
// authors of the default branch's history, one line per account their
// email belongs to, by commits made, most first; with anon=1 or true, the
// emails no account has as well, as "Anonymous". An empty repository is a
// 204 (the description). Believed, from the description: not captured.
// Ties keep the order of each one's newest commit (believed), co-authors
// don't count (believed: GitHub's docs count "commits authored"), and the
// list is computed at once where GitHub caches it.
func (s *service) ReposListContributors(ctx context.Context, params oas.ReposListContributorsParams) (oas.ReposListContributorsRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	branch, g, err := s.commitRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	tip, ok := g.Store.Tip(branch)
	if !ok {
		return &oas.ReposListContributorsNoContent{}, nil
	}
	var anon bool
	switch params.Anon.Value {
	case "":
	case "1", "true":
		anon = true
	default:
		return nil, x.notImplemented("GitHub's answer to anon=" + params.Anon.Value)
	}
	list, err := s.contributors(ctx, x, v, g, tip.SHA, anon)
	if err != nil {
		return nil, err
	}
	args := pg.args()
	var objs []*obj
	for i := args.Offset; i < len(list) && i < args.Offset+args.Size; i++ {
		c := list[i]
		o := c.user
		if o == nil {
			o = newObj().set("email", c.email).set("name", c.name).set("type", "Anonymous")
		}
		objs = append(objs, o.set("contributions", c.count))
	}
	items, err := decodeAll[oas.Contributor](objs)
	if err != nil {
		return nil, err
	}
	link := x.link(fmt.Sprintf("/repositories/%d/contributors", g.RepoID), pg, len(list))
	return &oas.ReposListContributorsOKHeaders{Link: optLink(link), Response: items}, nil
}

// contributors counts the history from head by author.
func (s *service) contributors(ctx context.Context, x *exchange, v auth.Viewer, g prproj.GitObjects, head string, anon bool) ([]*contributor, error) {
	shas, err := s.pulls.History(ctx, v, g, head, prproj.HistoryFilter{})
	if err != nil {
		return nil, fmt.Errorf("history: %w", err)
	}
	byKey := map[string]*contributor{}
	var list []*contributor
	for i, sha := range shas {
		c, err := s.pulls.Commit(ctx, v, g.RepoID, sha)
		if err != nil {
			return nil, fmt.Errorf("commit %s: %w", sha, err)
		}
		a := c.Author
		key := "email:" + strings.ToLower(a.Email)
		if a.User != nil {
			key = fmt.Sprintf("user:%d", a.User.ID)
		} else if !anon {
			continue
		}
		e, ok := byKey[key]
		if !ok {
			e = &contributor{email: a.Email, name: a.Name, first: i}
			if a.User != nil {
				e.user = x.simpleUser(a.User.Actor)
			}
			byKey[key] = e
			list = append(list, e)
		}
		e.count++
	}
	slices.SortStableFunc(list, func(a, b *contributor) int {
		if c := cmpInt(b.count, a.count); c != 0 {
			return c
		}
		return cmpInt(a.first, b.first)
	})
	return list, nil
}

// msgForkNeedsOrg is GitHub's answer to a fork into an organisation the
// viewer can't create repositories in (believed: create's message,
// msgNeedOrgAdmin, as the check is the same).
const msgForkNeedsOrg = msgNeedOrgAdmin

// ReposCreateFork is POST /repos/{owner}/{repo}/forks: a fork of a
// repository the viewer can read, into their own account or an
// organisation's, named as the source unless a name is sent, with every
// branch or only the default one. The 202 is the fork as GitHub answers
// before its git is ready: the repository without the merge settings,
// temp_clone_token and security_and_analysis, and network_count 0 (captured:
// forks 002, where a read two seconds later had network_count 1 and the
// merge settings, 003). A name already taken in the account is "not
// implemented": GitHub would answer with the viewer's existing fork, or add
// a number to the name (believed, from its docs), which the twin doesn't
// model.
func (s *service) ReposCreateFork(ctx context.Context, req oas.OptNilReposCreateForkReq, params oas.ReposCreateForkParams) (oas.ReposCreateForkRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	body := req.Value
	p := orgdomain.RepoForked{Source: r.FullName(), Name: body.Name.Or(r.Name), DefaultBranchOnly: body.DefaultBranchOnly.Or(false)}
	if org, ok := body.Organization.Get(); ok {
		o, err := s.org(ctx, x, v, org)
		if err != nil {
			return nil, err
		}
		p.Owner = o.Login
	} else {
		a, err := s.user(ctx, x, v, genericDocs)
		if err != nil {
			return nil, err
		}
		p.Owner = a.Login
	}
	// believed: as a create, a classic token needs repo, or public_repo for
	// a public source (X-Accepted-OAuth-Scopes was "", captured: forks 002).
	need := []orgdomain.Scope{scopeRepo}
	if !r.Private() {
		need = append(need, "public_repo")
	}
	if err := x.requireScope(x.notFound, need...); err != nil {
		return nil, err
	}
	if err := x.checkRepoName(p.Name); err != nil {
		return nil, err
	}
	if _, err := s.reader.Repo(ctx, v, p.Owner+"/"+p.Name); err == nil {
		return nil, x.notImplemented("a fork into an account that has a repository of its name")
	}
	if err := s.command(x, v, p, refusals{
		notAllowed: func() error { return x.fail(http.StatusForbidden, msgForkNeedsOrg) },
		exists:     func() error { return x.notImplemented("a fork into an account that has a repository of its name") },
		// The source's own owner: GitHub's answer isn't known.
		invalid: func() error { return x.notImplemented("a fork into the account that owns the source") },
	}); err != nil {
		return nil, err
	}
	return s.forkAnswer(ctx, x, v, p.Owner+"/"+p.Name)
}

// ReposCreateUsingTemplate is POST /repos/{template_owner}/{template_repo}/generate:
// a new repository, in the caller's account or one named in the body, whose
// branches are new root commits of the template's files
// (orgdomain.RepoGenerated). Believed throughout, from GitHub's docs: nothing
// is captured. The scope follows the creates (repo, or public_repo for a
// public result); a template the caller can't read is its 404 (s.repo); the
// 201 is the new repository as create's answer is, with its URL in Location.
// A repository that isn't a template, a name the account already has, and
// custom properties are "not implemented": GitHub's answers aren't known.
func (s *service) ReposCreateUsingTemplate(ctx context.Context, req *oas.ReposCreateUsingTemplateReq, params oas.ReposCreateUsingTemplateParams) (*oas.FullRepositoryHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	t, err := s.repo(ctx, x, v, params.TemplateOwner, params.TemplateRepo)
	if err != nil {
		return nil, err
	}
	if req.CustomProperties.Set {
		return nil, x.notImplemented("a repository from a template with custom_properties")
	}
	p := orgdomain.RepoGenerated{
		Template: t.FullName(), Name: req.Name, Description: req.Description.Or(""),
		Visibility: orgdomain.Public, IncludeAllBranches: req.IncludeAllBranches.Or(false),
	}
	if req.Private.Or(false) {
		p.Visibility = orgdomain.Private
	}
	if owner, ok := req.Owner.Get(); ok {
		a, err := s.reader.Owner(ctx, owner)
		if err != nil {
			return nil, x.notImplemented("a repository from a template for an owner that isn't there")
		}
		p.Owner = a.Login
	} else {
		a, err := s.user(ctx, x, v, genericDocs)
		if err != nil {
			return nil, err
		}
		p.Owner = a.Login
	}
	need := []orgdomain.Scope{scopeRepo}
	if p.Visibility == orgdomain.Public {
		need = append(need, "public_repo")
	}
	if err := x.requireScope(x.notFound, need...); err != nil {
		return nil, err
	}
	if err := x.checkRepoName(p.Name); err != nil {
		return nil, err
	}
	if err := s.command(x, v, p, refusals{
		notAllowed: func() error { return x.fail(http.StatusForbidden, msgNeedOrgAdmin) },
		exists:     func() error { return x.notImplemented("a repository from a template with a name the account has") },
		invalid:    func() error { return x.notImplemented("a repository from one that isn't a template") },
		reference:  func() error { return x.notImplemented("a repository from a template for an owner that isn't there") },
	}); err != nil {
		return nil, err
	}
	body, err := s.writtenRepo(ctx, x, v, p.Owner+"/"+p.Name, false)
	if err != nil {
		return nil, err
	}
	return &oas.FullRepositoryHeaders{Location: oas.NewOptString(x.repoAPI(body.FullName)), Response: *body}, nil
}

// forkAnswer is create-fork's 202 (ReposCreateFork).
func (s *service) forkAnswer(ctx context.Context, x *exchange, v auth.Viewer, fullName string) (*oas.FullRepository, error) {
	r, err := s.reader.Repo(ctx, v, fullName)
	if err != nil {
		return nil, fmt.Errorf("the fork just made: %w", err)
	}
	o, err := s.fullRepoObj(ctx, x, v, r)
	if err != nil {
		return nil, err
	}
	o.without(append(mergeSettingFields(), "temp_clone_token", "security_and_analysis")...)
	o.set("network_count", 0)
	var body oas.FullRepository
	if err := decodeInto(o, &body); err != nil {
		return nil, err
	}
	return &body, nil
}

// mergeSettingFields are the repository's merge settings, which a writer
// reads (fullRepoObj) and a fork's 202 leaves out.
//
//nolint:goconst // GitHub's field names, spelled as the body has them
func mergeSettingFields() []string {
	return []string{
		"allow_merge_commit", "allow_squash_merge", "allow_rebase_merge", "allow_auto_merge",
		"delete_branch_on_merge", "allow_update_branch", "use_squash_pr_title_as_default",
		"squash_merge_commit_title", "squash_merge_commit_message", "merge_commit_title", "merge_commit_message",
	}
}
