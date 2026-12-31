package feed

import (
	"maps"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// GitHub's event types that the feed has. The others are named, with why, in
// docs/events-feed.md#what-isnt-in-it.
const (
	Push          = "PushEvent"
	Create        = "CreateEvent"
	Delete        = "DeleteEvent"
	Watch         = "WatchEvent"
	Public        = "PublicEvent"
	Issues        = "IssuesEvent"
	IssueComment  = "IssueCommentEvent"
	CommitComment = "CommitCommentEvent"
	PullRequest   = "PullRequestEvent"
	Release       = "ReleaseEvent"
)

// kind is a webhook event that the feed has too, under its own type.
type kind struct {
	typ string
	// actions are those of the webhook event's that the feed has: one empty for
	// an event without any.
	actions []string
}

// kinds are the feed's, by the webhook event's name.
func kinds() map[string]kind {
	changes := []string{"opened", "closed", "reopened"}
	return map[string]kind{
		"push":           {Push, []string{""}},
		"create":         {Create, []string{""}},
		"delete":         {Delete, []string{""}},
		"watch":          {Watch, []string{"started"}},
		"public":         {Public, []string{""}},
		"issues":         {Issues, changes},
		"issue_comment":  {IssueComment, []string{"created"}},
		"commit_comment": {CommitComment, []string{"created"}},
		"pull_request":   {PullRequest, changes},
		// "The action that was performed. Can be published" (GitHub's page on
		// the write types, from memory: docs/events-feed.md).
		"release": {Release, []string{"published"}},
	}
}

// sources are the webhook events the feed listens to.
func sources() []string { return slices.Sorted(maps.Keys(kinds())) }

// typeOf is the type of the item a notice makes; ok is false for none. What a
// webhook withholds, as no document says what GitHub does, the feed leaves out
// for the same reason.
func typeOf(a webhook.Announced) (typ string, ok bool) {
	k := kinds()[a.Event]
	if a.Withheld != "" || !slices.Contains(k.actions, a.Action) {
		return "", false
	}
	if p, push := a.About.(webhook.AboutPush); push {
		// A ref made or deleted is a CreateEvent or a DeleteEvent (open question
		// E2), and a tag that moves is E3.
		if p.Before == "" || p.After == "" || !strings.HasPrefix(p.Ref, gitmodel.HeadsPrefix) {
			return "", false
		}
	}
	return k.typ, true
}
