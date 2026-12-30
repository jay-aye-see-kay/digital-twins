package orgdomain

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// What the configuration variables and the secrets of GitHub Actions share
// (docs/actions-config.md): a name, a value, and for an organisation's which of its
// repositories may read it.

// The visibilities of an organisation's variable or secret (documented: the
// descriptions' enum).
const (
	ActionsVisibilityAll      = "all"
	ActionsVisibilityPrivate  = "private"
	ActionsVisibilitySelected = "selected"
)

// The limits GitHub's pages give (documented: "Variables reference", "Secrets
// reference", read 2026-12-28).
const (
	// MaxActionsValue is the size of one value: "limited to 48 KB in size".
	MaxActionsValue = 48 * 1024
	// MaxRepoActionsVariables and MaxOrgActionsVariables: "up to 1,000 organization
	// variables, 500 variables per repository".
	MaxRepoActionsVariables = 500
	MaxOrgActionsVariables  = 1000
	// MaxRepoActionsSecrets and MaxOrgActionsSecrets: "up to 1,000 organization secrets,
	// 100 repository secrets".
	MaxRepoActionsSecrets = 100
	MaxOrgActionsSecrets  = 1000
)

var (
	// ErrActionsName means a name GitHub's naming conventions don't allow.
	ErrActionsName = errors.New("a name of letters, digits and underscores, that starts with neither a digit nor GITHUB_")
	// ErrActionsLimit means one of GitHub's documented limits, which no page says the
	// answer for.
	ErrActionsLimit = errors.New("over a documented limit")
	// ErrActionsNotSelected means an organisation's variable or secret whose visibility
	// isn't "selected" was asked of its selected repositories (documented: the 409).
	ErrActionsNotSelected = errors.New("its visibility is not selected")
	// ErrActionsSelection means selected repositories were given with another visibility,
	// or one of them isn't the organisation's.
	ErrActionsSelection = errors.New("selected repositories")
)

var actionsName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// CheckActionsName refuses a name of a variable or a secret that GitHub's naming
// conventions don't allow (documented: "Can only contain alphanumeric characters
// ([a-z], [A-Z], [0-9]) or underscores (_). Spaces are not allowed. Must not start with
// the GITHUB_ prefix. Must not start with a number"). That the prefix is told without its
// case is believed: names are "case insensitive when referenced".
func CheckActionsName(name string) error {
	if !actionsName.MatchString(name) || strings.HasPrefix(strings.ToUpper(name), "GITHUB_") {
		return fmt.Errorf("%w: %w: %q", eventlog.ErrInvalid, ErrActionsName, name)
	}
	return nil
}

// ReservedActionsName says that a name is refused for its GITHUB_ prefix alone.
func ReservedActionsName(name string) bool {
	return actionsName.MatchString(name) && CheckActionsName(name) != nil
}

// ActionsName is a name as GitHub keeps it: "GitHub stores secret names as uppercase
// regardless of how they are entered" (documented, of variables too, on their page).
func ActionsName(name string) string { return strings.ToUpper(name) }

// actionsValue is a variable or a secret, as the domain's rules read it.
type actionsValue struct {
	value string
	// sealed is of a secret whose value nobody can read (ActionsSecretSet.Sealed).
	sealed bool
	// visibility and selected are an organisation's alone: selected is by repository ID,
	// so that a deleted repository's name isn't left selected for the next of that name.
	visibility string
	selected   map[int64]bool
}

// actionsValues are those of one repository or organisation, by ActionsName.
type actionsValues map[string]*actionsValue

// actionsOwner is where an event's variable or secret is: a repository's or an
// organisation's.
type actionsOwner struct {
	repo *repo
	org  *org
}

// actionsKind is variables or secrets.
type actionsKind bool

const (
	variables actionsKind = false
	secrets   actionsKind = true
)

func (k actionsKind) values(at actionsOwner) *actionsValues {
	switch {
	case at.repo != nil && k == variables:
		return &at.repo.variables
	case at.repo != nil:
		return &at.repo.secrets
	case k == variables:
		return &at.org.variables
	}
	return &at.org.secrets
}

// selection is the repositories that are named, by ID.
func (d *Domain) selection(names []string) map[int64]bool {
	out := make(map[int64]bool, len(names))
	for _, name := range names {
		out[d.repos[fold(name)].id] = true
	}
	return out
}

// CheckActionsVisibility refuses what an organisation's variable or secret can't have: a
// visibility that isn't one of the three, and selected repositories with another than
// "selected" (documented: "You can only provide a list of repository ids when the
// visibility is set to selected"; what GitHub answers isn't said).
func CheckActionsVisibility(visibility string, selected []string) error {
	switch visibility {
	case ActionsVisibilitySelected:
		return nil
	case ActionsVisibilityAll, ActionsVisibilityPrivate:
		if selected != nil {
			return fmt.Errorf("%w: %w with the visibility %q", eventlog.ErrInvalid, ErrActionsSelection, visibility)
		}
		return nil
	}
	return fmt.Errorf("%w: visibility %q (want all, private or selected)", eventlog.ErrInvalid, visibility)
}

// checkActionsValue refuses a value over GitHub's size.
func checkActionsValue(value string) error {
	if len(value) > MaxActionsValue {
		return fmt.Errorf("%w: %w: a value of %d bytes, over 48 KB", eventlog.ErrInvalid, ErrActionsLimit, len(value))
	}
	return nil
}

func (k actionsKind) put(at actionsOwner, name string, v *actionsValue) {
	have := k.values(at)
	if *have == nil {
		*have = actionsValues{}
	}
	(*have)[ActionsName(name)] = v
}

// forgetSelected takes a deleted repository out of what its organisation selected.
func (d *Domain) forgetSelected(r *repo) {
	if !r.ownerIsOrg {
		return
	}
	o := d.orgs[fold(r.owner)]
	delete(o.actionsSelected, r.id)
	for _, values := range []actionsValues{o.variables, o.secrets} {
		for _, v := range values {
			delete(v.selected, r.id)
		}
	}
}

// reads says whether a repository may read its organisation's variable or secret
// (documented: all, "private" for "only private repositories", or the selected ones).
// That an internal repository counts as private follows the pages' "private and internal
// repositories"; the twin has no internal ones.
func (v *actionsValue) reads(r *repo) bool {
	switch v.visibility {
	case ActionsVisibilityAll:
		return true
	case ActionsVisibilityPrivate:
		return r.visibility != Public
	}
	return v.selected[r.id]
}

// ActionsValue is a variable or a secret as a job of a repository has it.
type ActionsValue struct {
	Name, Value string
	// Sealed is of a secret whose value nobody can read.
	Sealed bool
}

// actionsFor is what a repository's workflows have: its organisation's that it may
// read, under its own (documented: "the variable at the lowest level takes precedence",
// and the same of secrets), by name. An organisation on the Free plan gives none to a
// private repository (documented: "Organization-level secrets and variables are not
// accessible by private repositories for GitHub Free").
func (d *Domain) actionsFor(k actionsKind, fullName string) []ActionsValue {
	r := d.repos[fold(fullName)]
	if r == nil {
		return nil
	}
	have := map[string]*actionsValue{}
	if o := d.orgs[fold(r.owner)]; r.ownerIsOrg && (o.plan != PlanFree || r.visibility == Public) {
		for name, v := range *k.values(actionsOwner{org: o}) {
			if v.reads(r) {
				have[name] = v
			}
		}
	}
	maps.Copy(have, *k.values(actionsOwner{repo: r}))
	out := make([]ActionsValue, 0, len(have))
	for name, v := range have {
		out = append(out, ActionsValue{Name: name, Value: v.value, Sealed: v.sealed})
	}
	slices.SortFunc(out, func(a, b ActionsValue) int { return cmp.Compare(a.Name, b.Name) })
	return out
}

// ActionsVariables are the configuration variables that a repository's workflows have:
// the `vars` context.
func (d *Domain) ActionsVariables(fullName string) []ActionsValue {
	return d.actionsFor(variables, fullName)
}
