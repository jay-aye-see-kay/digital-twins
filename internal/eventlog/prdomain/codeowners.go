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

// UnmodelledOwners refuses by name what the twin has no rule for of code owners.
func UnmodelledOwners(format string, args ...any) error {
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
		return nil, UnmodelledOwners("%s", caseOf(err, ErrProtectionUnmodelled))
	}
	if m, ok := tip.Modes[path]; ok && m != gitmodel.ModeExec {
		return nil, UnmodelledOwners("%s isn't a regular file", path)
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
				return nil, UnmodelledOwners("team %q owns %s and has review assignment on", o.Name, p)
			case o.Team:
				teams = append(teams, o)
			default:
				users = append(users, o)
			}
		}
	}
	return append(users, teams...), nil
}

// ChangedPaths are the paths a diff changes, whose owners CODEOWNERS asks: each
// file's, and a renamed one's old path too, as if it were deleted there (B17).
func ChangedPaths(files []gitmodel.FileDiff) []string {
	out := make([]string, 0, len(files))
	for _, f := range files {
		out = append(out, f.Path)
		if f.PreviousPath != "" {
			out = append(out, f.PreviousPath)
		}
	}
	return out
}
