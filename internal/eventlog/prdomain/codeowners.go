package prdomain

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/codeowners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// Who owns the files a pull request changes, and which of them count (card
// 178, docs/domain-branch-protection.md#codeowners). CodeOwners is the one
// rule: the domain asks it of its index, and the projection of its tables.

// ErrOwnersUnmodelled is a case of code ownership whose answer isn't known. It
// is wrapped with eventlog.ErrInvalid, and is the twin's refusal, not
// GitHub's: an API answers it as not implemented (OwnersCase).
var ErrOwnersUnmodelled = errors.New("code owners not modelled")

func unmodelledOwners(format string, args ...any) error {
	return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, ErrOwnersUnmodelled, fmt.Sprintf(format, args...))
}

// OwnersCase is what an ErrOwnersUnmodelled is about: what an API names in its
// own refusal.
func OwnersCase(err error) string { return "CODEOWNERS: " + caseOf(err, ErrOwnersUnmodelled) }

// caseOf is what an error says after the sentinel's words.
func caseOf(err, sentinel error) string {
	what := err.Error()
	if _, named, ok := strings.Cut(what, sentinel.Error()+": "); ok {
		return named
	}
	return what
}

// CodeOwner is an owner who counts: a user, or a team as a team.
type CodeOwner struct {
	// ID is the user's, or the team's if Team.
	ID   int64
	Team bool
	// Name is the user's login or the team's slug.
	Name string
	// assigns says the team has review assignment on.
	assigns bool
}

// OwnerDirectory is who there is, and their access to the repository the file
// is in. false is nobody.
type OwnerDirectory interface {
	OwnerByLogin(login string) (orgdomain.OwnerUser, bool, error)
	// OwnerByEmail is the user who verified the address.
	OwnerByEmail(email string) (orgdomain.OwnerUser, bool, error)
	OwnerTeam(org, slug string) (orgdomain.OwnerTeam, bool, error)
}

// CodeOwners is a branch's CODEOWNERS file, read against who there is. A nil
// one, a branch without a file, owns nothing.
type CodeOwners struct {
	// Path is where the file is.
	Path string
	file *codeowners.File
	dir  OwnerDirectory
}

// FindCodeOwners is the commit's CODEOWNERS file, the first of GitHub's three
// places that has one.
func FindCodeOwners(tip *gitmodel.Commit) (path, text string, ok bool) {
	for _, p := range codeowners.Paths() {
		if text, ok := tip.Files[p]; ok {
			return p, text, true
		}
	}
	return "", "", false
}

// LoadCodeOwners reads the file at a branch's tip, for what it does: nil where
// there is none, where it is too big to be loaded (GitHub's docs: "won't be
// loaded"), and where the repository's plan has no code owners.
func LoadCodeOwners(info orgdomain.RepoInfo, tip *gitmodel.Commit, dir OwnerDirectory) (*CodeOwners, error) {
	path, text, ok := FindCodeOwners(tip)
	if !ok || len(text) >= codeowners.MaxSize {
		return nil, nil //nolint:nilnil // no file, no owners
	}
	switch err := CheckPlan(info); {
	case errors.Is(err, ErrProtectionPlan):
		return nil, nil //nolint:nilnil // the plan gives the file no effect
	case err != nil:
		return nil, unmodelledOwners("%s", caseOf(err, ErrProtectionUnmodelled))
	}
	if m, ok := tip.Modes[path]; ok && m != gitmodel.ModeExec {
		return nil, unmodelledOwners("%s isn't a regular file", path)
	}
	return &CodeOwners{Path: path, file: codeowners.Parse(text), dir: dir}, nil
}

// Of are the owners of a path who count: the last matching line's, in its
// order, each once. It is empty where no line matches, and where the one that
// does names nobody or only people who don't count.
func (c *CodeOwners) Of(path string) ([]CodeOwner, error) {
	if c == nil {
		return nil, nil
	}
	rule, ok := c.file.Match(path)
	if !ok {
		return nil, nil
	}
	var out []CodeOwner
	for _, o := range rule.Owners {
		owner, ok, err := c.resolve(o)
		if err != nil {
			return nil, err
		}
		if ok && !slices.Contains(out, owner) {
			out = append(out, owner)
		}
	}
	return out, nil
}

// Errors are what is wrong with the file, by line: its syntax, and the owners
// who don't count.
func (c *CodeOwners) Errors() ([]codeowners.Error, error) {
	out := slices.Clone(c.file.Errors())
	for _, rule := range c.file.Rules() {
		for _, o := range rule.Owners {
			_, ok, err := c.resolve(o)
			if err != nil {
				return nil, err
			}
			if !ok {
				out = append(out, rule.Unknown(o))
			}
		}
	}
	slices.SortStableFunc(out, func(a, b codeowners.Error) int { return a.Line - b.Line })
	return out, nil
}

// resolve is who an owner is, if they count (GitHub's docs): a user with write
// on the repository, from any source, by login or by an email address of
// theirs; a team that is visible and has write itself.
func (c *CodeOwners) resolve(o codeowners.Owner) (CodeOwner, bool, error) {
	var (
		u   orgdomain.OwnerUser
		ok  bool
		err error
	)
	switch o.Kind {
	case codeowners.Team:
		t, ok, err := c.dir.OwnerTeam(o.Org, o.Name)
		if err != nil || !ok || t.Privacy != orgdomain.TeamClosed || !t.Permission.AtLeast(orgdomain.Write) {
			return CodeOwner{}, false, wrapOwner(err)
		}
		return CodeOwner{ID: t.ID, Team: true, Name: t.Slug, assigns: t.Assigns}, true, nil
	case codeowners.User:
		u, ok, err = c.dir.OwnerByLogin(o.Name)
	case codeowners.Email:
		u, ok, err = c.byEmail(o.Name)
	}
	if err != nil || !ok || !u.Permission.AtLeast(orgdomain.Write) {
		return CodeOwner{}, false, wrapOwner(err)
	}
	return CodeOwner{ID: u.ID, Name: u.Login}, true, nil
}

func (c *CodeOwners) byEmail(email string) (orgdomain.OwnerUser, bool, error) {
	id, login, ok := gitmodel.ParseNoReplyEmail(email)
	if !ok {
		u, ok, err := c.dir.OwnerByEmail(email)
		return u, ok, wrapOwner(err)
	}
	u, ok, err := c.dir.OwnerByLogin(login)
	return u, ok && u.ID == id, wrapOwner(err)
}

func wrapOwner(err error) error {
	if err != nil {
		return fmt.Errorf("find a code owner: %w", err)
	}
	return nil
}

// ToAsk are the owners a pull request's changed files bring in, less its
// author: users then teams, each in the order the files by path name them
// (believed). already says who to leave out.
func (c *CodeOwners) ToAsk(paths []string, author int64, already func(CodeOwner) bool) ([]CodeOwner, error) {
	if c == nil {
		return nil, nil
	}
	var users, teams []CodeOwner
	for _, p := range slices.Sorted(slices.Values(paths)) {
		owners, err := c.Of(p)
		if err != nil {
			return nil, err
		}
		for _, o := range owners {
			switch {
			case slices.Contains(users, o), slices.Contains(teams, o), already(o), !o.Team && o.ID == author:
			case o.assigns:
				return nil, unmodelledOwners("team %q owns %s and has review assignment on", o.Name, p)
			case o.Team:
				teams = append(teams, o)
			default:
				users = append(users, o)
			}
		}
	}
	return append(users, teams...), nil
}

// ownerDirectory is the organisation domain as an OwnerDirectory.
type ownerDirectory struct {
	org  *orgdomain.Domain
	repo string
}

func (o ownerDirectory) OwnerByLogin(login string) (orgdomain.OwnerUser, bool, error) {
	u, ok := o.org.OwnerByLogin(o.repo, login)
	return u, ok, nil
}

func (o ownerDirectory) OwnerByEmail(email string) (orgdomain.OwnerUser, bool, error) {
	u, ok := o.org.OwnerByEmail(o.repo, email)
	return u, ok, nil
}

func (o ownerDirectory) OwnerTeam(org, slug string) (orgdomain.OwnerTeam, bool, error) {
	t, ok := o.org.OwnerTeam(o.repo, org, slug)
	return t, ok, nil
}

// codeOwners are the owners by the file at the tip of a branch of the
// repository, as store has it.
func (d *Domain) codeOwners(rs *repoState, store *gitmodel.Store, branch string) (*CodeOwners, error) {
	info, _ := d.org.Repo(rs.fullName)
	tip, ok := store.Tip(branch)
	if !ok {
		return nil, nil //nolint:nilnil // no branch, no owners
	}
	return LoadCodeOwners(info, tip, ownerDirectory{d.org, rs.fullName})
}

// ownerKey is a user or a team asked to review.
type ownerKey struct {
	id   int64
	team bool
}

func (o CodeOwner) key() ownerKey { return ownerKey{o.ID, o.Team} }

// asked says a pull request has asked them now.
func (d *Domain) asked(pr *pull, o CodeOwner) bool {
	return !o.Team && pr.requested[fold(o.Name)] || o.Team && pr.requestedTeams[o.ID]
}

// openingOwners are the owners opening a pull request asks, none for a draft.
// store has the base's branches and the head.
func (d *Domain) openingOwners(ev eventlog.Event, rs *repoState, store *gitmodel.Store, p PROpened, head string) ([]CodeOwner, error) {
	if p.Draft {
		return nil, nil
	}
	c, err := d.codeOwners(rs, d.git(rs), p.Base)
	if c == nil || err != nil {
		return nil, err
	}
	base, _ := d.git(rs).Tip(p.Base)
	mb, _ := store.MergeBase(base.SHA, head)
	author, _ := d.org.AccountID(ev.Actor)
	return c.ToAsk(filePaths(store.DiffRange(mb, head)), author, func(CodeOwner) bool { return false })
}

// broughtOwners are the owners a change asks of an open pull request that isn't
// a draft: a move of its head, a new base, or its being opened again. Those its
// files have after it, by the whole diff, less who is asked now, who was once
// asked as an owner, whether or not the request was withdrawn, and who has
// reviewed it, before they owned a file too (B19). store has the commits, and
// base and head are where they are after the change.
func (d *Domain) broughtOwners(rs *repoState, store *gitmodel.Store, pr *pull, base, head string) ([]CodeOwner, error) {
	c, err := d.codeOwners(rs, store, base)
	if c == nil || err != nil {
		return nil, err
	}
	tip, _ := store.Tip(base)
	mb, _ := store.MergeBase(tip.SHA, head)
	author, _ := d.org.AccountID(pr.author)
	return c.ToAsk(filePaths(store.DiffRange(mb, head)), author, func(o CodeOwner) bool {
		return d.asked(pr, o) || pr.ownerAsked[o.key()] || !o.Team && pr.reviewedBy(o.Name)
	})
}

// readyOwners are the owners marking a draft ready asks: broughtOwners. Whether
// it asks an owner whose request was withdrawn, as a push doesn't, isn't known
// (B40).
func (d *Domain) readyOwners(rs *repoState, pr *pull) ([]CodeOwner, error) {
	c, err := d.codeOwners(rs, d.git(rs), pr.base)
	if c == nil || err != nil {
		return nil, err
	}
	for _, p := range filePaths(d.diff(rs, pr)) {
		owners, err := c.Of(p)
		if err != nil {
			return nil, err
		}
		for _, o := range owners {
			if pr.ownerAsked[o.key()] && pr.withdrawn[o.key()] && (o.Team || !pr.reviewedBy(o.Name)) {
				return nil, unmodelledOwners("#%d of %s marked ready for review, whose request of the code owner %q was withdrawn", pr.number, rs.fullName, o.Name)
			}
		}
	}
	return d.ownersNow(rs, pr)
}

// ownersNow are broughtOwners of the pull request as it is.
func (d *Domain) ownersNow(rs *repoState, pr *pull) ([]CodeOwner, error) {
	head, _, ok := d.span(rs, pr)
	if _, there := d.git(rs).Tip(pr.base); !ok || !there {
		return nil, nil
	}
	return d.broughtOwners(rs, d.git(rs), pr, pr.base, head)
}

// askMovedOwners asks the owners an event brings in by moving a pull request's
// head, changing its base or opening it again. The event's check has refused what isn't known.
func (d *Domain) askMovedOwners(ev eventlog.Event) {
	var repo, branch string
	switch p := ev.Payload.(type) {
	case PREdited:
		if rs := d.state(p.Repo); p.Base != nil {
			d.askNow(rs, rs.prs[p.Number])
		}
		return
	case PRReopened:
		rs := d.state(p.Repo)
		d.askNow(rs, rs.prs[p.Number])
		return
	case PRMerged:
		repo, branch = p.Repo, d.state(p.Repo).prs[p.Number].base
	case MergeGroupMerged:
		repo, branch = p.Repo, p.Branch
	default:
		var ok bool
		if repo, branch, ok = MovedBranchOf(p); !ok {
			return
		}
	}
	for rs, pr := range d.headPulls(repo, branch) {
		if !pr.headDeleted {
			d.askNow(rs, pr)
		}
	}
}

func (d *Domain) askNow(rs *repoState, pr *pull) {
	if pr.state == Open && !pr.draft {
		owners, _ := d.ownersNow(rs, pr)
		pr.ask(owners)
	}
}

// reviewedBy says the user has submitted a review.
func (pr *pull) reviewedBy(login string) bool {
	for _, r := range pr.reviews {
		if !r.pending && fold(r.author) == fold(login) {
			return true
		}
	}
	return false
}

// ask records the requests made of code owners.
func (pr *pull) ask(owners []CodeOwner) {
	for _, o := range owners {
		if o.Team {
			pr.requestedTeams[o.ID] = true
		} else {
			pr.requested[fold(o.Name)] = true
		}
		pr.ownerAsked[o.key()], pr.asOwner[o.key()] = true, true
		delete(pr.withdrawn, o.key())
	}
}

// askedBySomeone records a request someone made.
func (pr *pull) askedBySomeone(k ownerKey) {
	delete(pr.asOwner, k)
	delete(pr.withdrawn, k)
}

// checkReopenOwners refuses opening a pull request again where whom it asks
// isn't known (broughtOwners). head is the commit its head branch is at now.
func (d *Domain) checkReopenOwners(rs *repoState, pr *pull, head string) error {
	store := d.git(rs)
	if h, ok := d.headState(pr); ok {
		store = store.Clone()
		store.Fetch(d.git(h), head)
	}
	_, err := d.broughtOwners(rs, store, pr, pr.base, head)
	return err
}

// checkMove is checkJobRef and checkUpdate, and then checkHeadOwners.
func (d *Domain) checkMove(ev eventlog.Event, a access, store *gitmodel.Store, branch, tip string, planned ...*gitmodel.Commit) error {
	if err := d.checkJobRef(ev, a, store, gitmodel.HeadsPrefix+branch, tip, planned...); err != nil {
		return err
	}
	if err := d.checkUpdate(ev, a, store, branch, tip, planned...); err != nil {
		return err
	}
	return d.checkHeadOwners(a, store, branch, tip, planned...)
}

// checkHeadOwners refuses a move of a branch that is the head of a pull request
// where whom it asks isn't known (broughtOwners).
func (d *Domain) checkHeadOwners(a access, store *gitmodel.Store, branch, tip string, planned ...*gitmodel.Commit) error {
	type head struct {
		rs *repoState
		pr *pull
	}
	var heads []head
	for rs, pr := range d.headPulls(a.rs.fullName, branch) {
		if base, ok := d.git(rs).Tip(pr.base); ok && !pr.draft && !pr.headDeleted {
			if _, _, owned := FindCodeOwners(base); owned {
				heads = append(heads, head{rs, pr})
			}
		}
	}
	if len(heads) == 0 {
		return nil
	}
	slices.SortFunc(heads, func(x, y head) int {
		if x.rs.repoID != y.rs.repoID {
			return int(x.rs.repoID - y.rs.repoID)
		}
		return x.pr.number - y.pr.number
	})
	store = store.Clone()
	for _, c := range planned {
		store.Add(c)
	}
	for _, h := range heads {
		in := store
		if h.rs != a.rs { // a fork's branch, into the upstream repository
			in = d.git(h.rs).Clone()
			in.Fetch(store, tip)
		}
		if _, err := d.broughtOwners(h.rs, in, h.pr, h.pr.base, tip); err != nil {
			return err
		}
	}
	return nil
}

// filePaths are the paths a diff changes, whose owners CODEOWNERS asks: each
// file's, and a renamed one's old path too, as if it were deleted there (B17).
func filePaths(files []gitmodel.FileDiff) []string {
	out := make([]string, 0, len(files))
	for _, f := range files {
		out = append(out, f.Path)
		if f.PreviousPath != "" {
			out = append(out, f.PreviousPath)
		}
	}
	return out
}

// requestInfo is who is asked, for PullInfo: the teams, "@slug", and those
// asked as code owners, the users and then the teams.
func (d *Domain) requestInfo(pr *pull) (teams, owners []string) {
	for _, login := range sortedKeys(pr.requested) {
		if id, _ := d.org.UserID(login); pr.asOwner[ownerKey{id, false}] {
			owners = append(owners, login)
		}
	}
	var asked []string
	for id := range pr.requestedTeams {
		slug, there := d.org.TeamSlug(id)
		if !there {
			continue // deleted since
		}
		teams = append(teams, "@"+slug)
		if pr.asOwner[ownerKey{id, true}] {
			asked = append(asked, "@"+slug)
		}
	}
	slices.Sort(teams)
	slices.Sort(asked)
	return teams, append(owners, asked...)
}
