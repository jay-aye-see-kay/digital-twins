package prdomain

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Repository rulesets (card 224, docs/rulesets.md#causes): an admin making,
// changing and removing one. The three events are the three actions of GitHub's
// repository_ruleset webhook, and each that leaves a ruleset carries all of it.

// The ruleset write types.
const (
	TypeRepositoryRulesetCreated write.Type = "repository_ruleset_created"
	TypeRepositoryRulesetEdited  write.Type = "repository_ruleset_edited"
	TypeRepositoryRulesetDeleted write.Type = "repository_ruleset_deleted"
)

func rulesetPayloads() []write.Payload {
	return []write.Payload{RepositoryRulesetCreated{}, RepositoryRulesetEdited{}, RepositoryRulesetDeleted{}}
}

// RepositoryRulesetCreated is an admin making a ruleset. Its database ID is this
// write's sequence.
type RepositoryRulesetCreated struct {
	Repo    string  `json:"repo"`
	Ruleset Ruleset `json:"ruleset"`
}

// RepositoryRulesetEdited is an admin changing a ruleset, which keeps its ID.
type RepositoryRulesetEdited struct {
	Repo string `json:"repo"`
	ID   int64  `json:"id"`
	// Ruleset is all of it as it stands after, not what changes.
	Ruleset Ruleset `json:"ruleset"`
}

// RepositoryRulesetDeleted is an admin removing a ruleset.
type RepositoryRulesetDeleted struct {
	Repo string `json:"repo"`
	ID   int64  `json:"id"`
}

// WriteType implements write.Payload.
func (RepositoryRulesetCreated) WriteType() write.Type { return TypeRepositoryRulesetCreated }

// WriteType implements write.Payload.
func (RepositoryRulesetEdited) WriteType() write.Type { return TypeRepositoryRulesetEdited }

// WriteType implements write.Payload.
func (RepositoryRulesetDeleted) WriteType() write.Type { return TypeRepositoryRulesetDeleted }
