package prdomain

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Repository rulesets (card 224, docs/rulesets.md#causes): an admin making,
// changing and removing one. The three events are the three actions of GitHub's
// repository_ruleset webhook, and each that leaves a ruleset carries all of it.

// The ruleset event types.
const (
	TypeRepositoryRulesetCreated eventlog.Type = "repository_ruleset_created"
	TypeRepositoryRulesetEdited  eventlog.Type = "repository_ruleset_edited"
	TypeRepositoryRulesetDeleted eventlog.Type = "repository_ruleset_deleted"
)

func rulesetPayloads() []eventlog.Payload {
	return []eventlog.Payload{RepositoryRulesetCreated{}, RepositoryRulesetEdited{}, RepositoryRulesetDeleted{}}
}

// RepositoryRulesetCreated is an admin making a ruleset. Its database ID is this
// event's sequence.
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

// EventType implements eventlog.Payload.
func (RepositoryRulesetCreated) EventType() eventlog.Type { return TypeRepositoryRulesetCreated }

// EventType implements eventlog.Payload.
func (RepositoryRulesetEdited) EventType() eventlog.Type { return TypeRepositoryRulesetEdited }

// EventType implements eventlog.Payload.
func (RepositoryRulesetDeleted) EventType() eventlog.Type { return TypeRepositoryRulesetDeleted }
