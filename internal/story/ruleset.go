package story

import "github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"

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
	pd, ok := r.w.replayed("find the rulesets of " + r.name + " in")
	if !ok {
		return 0, false, false
	}
	for _, i := range pd.Rulesets(r.name) {
		if i.Ruleset.Name == name {
			return i.ID, true, true
		}
	}
	return 0, false, true
}
