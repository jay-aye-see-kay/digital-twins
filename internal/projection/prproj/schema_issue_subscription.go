package prproj

// The issue thread subscriptions (card 101, docs/domain-issues.md): who
// watches an issue's or pull request's conversation, for GraphQL's
// Issue.viewerSubscription and viewerThreadSubscriptionStatus and REST's
// filter=subscribed across repositories (the repository watch: see
// docs/domain-issues.md#issue-lists). The causes subscribe an issue's author,
// its commenters, its assignees and the users a body mentions (believed,
// from GitHub's docs on notifications; the captures show the mentioned user's
// subscribed event and the author's SUBSCRIBED on their own reads), and
// issue_subscription_set is a viewer changing their own (updateSubscription).

func subscriptionTables() []string {
	return []string{
		`CREATE TABLE issue_subscriptions (
		issue_id INTEGER NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
		user_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		-- the thread subscription's state: watching (subscribed) or ignoring
		-- it; no row is no subscription
		state TEXT NOT NULL CHECK (state IN ('subscribed', 'ignored')),
		-- when the subscription was made (the event that caused it)
		created_at TEXT NOT NULL,
		PRIMARY KEY (issue_id, user_id)
	) STRICT, WITHOUT ROWID`,
	}
}
