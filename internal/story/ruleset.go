package story

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Ruleset sets all that a repository's ruleset of this name says (a repository
// admin, card 224): it is made, or edited if there is one. The name is taken
// from the argument, whatever set has.
func (r *RepoRef) Ruleset(name string, set prdomain.Ruleset) *RepoRef {
	set.Name = name
	id, there, ok := r.rulesetID(name)
	switch {
	case !ok:
	case there:
		r.w.emit(r.actor, prdomain.RepositoryRulesetEdited{Repo: r.name, ID: id, Ruleset: set})
	default:
		r.w.emit(r.actor, prdomain.RepositoryRulesetCreated{Repo: r.name, Ruleset: set})
	}
	return r
}

// DeleteRuleset deletes the ruleset of this name. One that isn't there fails
// the story.
func (r *RepoRef) DeleteRuleset(name string) *RepoRef {
	if id, _, ok := r.rulesetID(name); ok {
		r.w.emit(r.actor, prdomain.RepositoryRulesetDeleted{Repo: r.name, ID: id})
	}
	return r
}

// rulesetID is the ID of the ruleset of this name after every event so far, and
// whether there is one; ok is false once the story has failed.
func (r *RepoRef) rulesetID(name string) (id int64, there, ok bool) {
	ok = r.w.ask(func(db projection.DB) error {
		there = db.Get(`SELECT s.id FROM rulesets s JOIN repos r ON r.id = s.repo_id WHERE r.full_name_key = ? AND s.name = ?`, []any{orgdomain.Fold(r.name), name}, &id)
		return nil
	})
	return id, there, ok
}
