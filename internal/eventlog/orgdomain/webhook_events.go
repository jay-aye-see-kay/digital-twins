package orgdomain

import (
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// WebhookEvent is a webhook event the twin serves
// (docs/webhooks.md#who-gets-a-delivery) and what an App needs to get it. A
// repository's or an organisation's own webhook needs nothing but to subscribe.
type WebhookEvent struct {
	Name string
	// Permission is the App permission it needs, at read or above; "" for none.
	Permission string
	// Or is another permission that will do in its place, "" for none.
	Or string
	// Automatic is true for an event an App whose Permission is write gets
	// without subscribing.
	Automatic bool
	// Unsubscribable is true for an event GitHub sends every App, or for the
	// hook itself, and that can't be subscribed to.
	Unsubscribable bool
	// Organizations is true for an event that is an organisation's, which a
	// repository's own webhook can't subscribe to.
	Organizations bool
	// AppsOnly is true for an event that no repository's or organisation's own
	// webhook can subscribe to, nor gets by subscribing to all.
	AppsOnly bool
	// OwnOnly is true for an event that no App can subscribe to, only a
	// repository's or an organisation's own webhook.
	OwnOnly bool
}

// WebhookEvents is the one table of the webhook events the twin serves, by
// name. Believed, each row: GitHub's "Webhook events and payloads" (read
// 2026-12-23, and for Actions' 2026-12-27), which gives each event's least permission. An event not here
// can't be subscribed to, so nobody waits for one the twin never sends. Those
// that can be are an organisation's webhook's too, and but for those marked
// Organizations a repository's, unless marked AppsOnly, and no App's if marked OwnOnly
// (documented: the descriptions' supported-webhook-types).
func WebhookEvents() []WebhookEvent {
	const actions, checks, pulls, issues, contents, metadata, members, deployments = "actions", "checks", "pull_requests", "issues", "contents", "metadata", "members", "deployments"
	return []WebhookEvent{
		{Name: "branch_protection_rule", Permission: "administration"},
		{Name: "check_run", Permission: checks, Automatic: true},
		{Name: "check_suite", Permission: checks, Automatic: true},
		{Name: "commit_comment", Permission: contents},
		{Name: "create", Permission: contents},
		{Name: "delete", Permission: contents},
		{Name: "deployment", Permission: deployments},
		{Name: "deployment_review", Permission: deployments},
		{Name: "deployment_status", Permission: deployments},
		{Name: "fork", Permission: contents},
		{Name: "installation", Unsubscribable: true},
		{Name: "installation_repositories", Unsubscribable: true},
		{Name: "issue_comment", Permission: issues}, // on a pull request too
		{Name: "issue_dependencies", Permission: issues},
		{Name: issues, Permission: issues},
		{Name: "label", Permission: metadata},
		{Name: "member", Permission: members},
		{Name: "membership", Permission: members, Organizations: true},
		{Name: "merge_group", Permission: "merge_queues", AppsOnly: true},
		{Name: "milestone", Permission: issues, Or: pulls},
		{Name: "org_block", Permission: "organization_administration", Organizations: true},
		{Name: "organization", Permission: members, Organizations: true},
		{Name: "package", OwnOnly: true},
		{Name: "ping", Unsubscribable: true},
		{Name: "public", Permission: metadata},
		{Name: "pull_request", Permission: pulls},
		{Name: "pull_request_review", Permission: pulls},
		{Name: "pull_request_review_comment", Permission: pulls},
		{Name: "pull_request_review_thread", Permission: pulls},
		{Name: "push", Permission: contents},
		{Name: "registry_package", Permission: "packages"},
		{Name: "release", Permission: contents},
		{Name: "repository", Permission: metadata},
		{Name: "repository_dispatch", Permission: contents, AppsOnly: true},
		{Name: "repository_ruleset", Permission: "administration"},
		{Name: "star", Permission: metadata},
		{Name: "status", Permission: "statuses"},
		{Name: "sub_issues", Permission: issues},
		{Name: "team", Permission: members, Organizations: true},
		{Name: "team_add", Permission: members},
		{Name: "watch", Permission: metadata},
		{Name: "workflow_dispatch", Permission: contents, AppsOnly: true},
		{Name: "workflow_job", Permission: actions},
		{Name: "workflow_run", Permission: actions},
	}
}

// readableWith reports whether an App with the permissions may subscribe to
// the event.
func (e WebhookEvent) readableWith(permissions map[string]string) bool {
	held := max(LevelRank(permissions[e.Permission]), LevelRank(permissions[e.Or]))
	return !e.Unsubscribable && !e.OwnOnly && held >= LevelRank("read")
}

// needs is what readableWith asks for, in words.
func (e WebhookEvent) needs() string {
	if e.Or == "" {
		return e.Permission + ": read"
	}
	return e.Permission + ": read or " + e.Or + ": read"
}

// SubscribableEvents are the names of the events an App with the permissions
// may subscribe to, sorted.
func SubscribableEvents(permissions map[string]string) []string {
	out := []string{}
	for _, e := range WebhookEvents() {
		if e.readableWith(permissions) {
			out = append(out, e.Name)
		}
	}
	return out
}

// AppEvents are the events an App, or one of its installations, gets with the
// permissions it holds, sorted: those subscribed to whose permission is held,
// and the automatic ones. It is `events` in the API's bodies. Those every App
// gets (installation) aren't in it, as in the recorded Apps' (org-apps).
func AppEvents(subscribed []string, permissions map[string]string) []string {
	out := []string{}
	for _, e := range WebhookEvents() {
		automatic := e.Automatic && LevelRank(permissions[e.Permission]) >= LevelRank("write")
		if automatic || slices.Contains(subscribed, e.Name) && e.readableWith(permissions) {
			out = append(out, e.Name)
		}
	}
	return out
}

// KeptSubscriptions are the subscriptions that survive an App's permissions
// becoming these, in their order.
//
// Inferred, not documented word for word: "Changing the permissions of an app
// may also change the webhooks that your app can subscribe to" and "If you
// remove permissions or webhooks from your GitHub App, the changes will take
// effect immediately" (GitHub's "Modifying a GitHub App registration", read
// 2026-12-23).
func KeptSubscriptions(subscribed []string, permissions map[string]string) []string {
	allowed := SubscribableEvents(permissions)
	return slices.DeleteFunc(slices.Clone(subscribed), func(name string) bool { return !slices.Contains(allowed, name) })
}

// CheckSubscriptions refuses, by name, an event an App asking for the
// permissions can't subscribe to.
func CheckSubscriptions(events []string, permissions map[string]string) error {
	table, seen := WebhookEvents(), map[string]bool{}
	for _, name := range events {
		if seen[name] {
			return fmt.Errorf("%w: webhook event %q listed twice", eventlog.ErrInvalid, name)
		}
		seen[name] = true
		i := slices.IndexFunc(table, func(e WebhookEvent) bool { return e.Name == name })
		switch {
		case i < 0:
			return fmt.Errorf("%w: the twin doesn't send the webhook event %q", eventlog.ErrInvalid, name)
		case table[i].Unsubscribable, table[i].OwnOnly:
			return fmt.Errorf("%w: an App can't subscribe to the webhook event %q", eventlog.ErrInvalid, name)
		case permissions == nil:
			return fmt.Errorf("%w: the webhook event %q needs %s, and the App doesn't say what permissions it asks for", eventlog.ErrInvalid, name, table[i].needs())
		case !table[i].readableWith(permissions):
			return fmt.Errorf("%w: the webhook event %q needs %s, which the App doesn't ask for", eventlog.ErrInvalid, name, table[i].needs())
		}
	}
	return nil
}
