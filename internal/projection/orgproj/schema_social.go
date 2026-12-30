package orgproj

// socialTables are follows, SSH keys and social accounts (card 068), each
// kept apart from actors. Counts (followers, following) and a key's
// fingerprint are derived when read, never stored.
func socialTables() []string {
	return []string{
		// Who follows whom: a user follows a user or an organisation. seq is
		// the event that made the follow, the lists' order.
		`CREATE TABLE follows (
		follower_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		target_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		seq INTEGER NOT NULL,
		PRIMARY KEY (follower_id, target_id)
	) STRICT, WITHOUT ROWID`,
		`CREATE INDEX follows_by_target ON follows (target_id, seq)`,

		// A user's SSH public keys, for authentication or signing. id is the
		// event that added it (internal/ids). key is the type and the blob,
		// without the comment (orgdomain.SSHKey).
		`CREATE TABLE ssh_keys (
		id INTEGER PRIMARY KEY,
		user_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		use TEXT NOT NULL CHECK (use IN ('authentication', 'signing')),
		title TEXT NOT NULL,
		key TEXT NOT NULL,
		read_only INTEGER NOT NULL,
		created_at TEXT NOT NULL,
		UNIQUE (key, use)
	) STRICT`,

		// A user's social accounts, in the order they were added: seq is
		// the event that added it, and ord its place on the profile, unique
		// as a cursor needs (card 080: one event may add several, so it is
		// seq times orgdomain.MaxSocialAccounts plus its place in the
		// event's list). The provider is derived from the URL
		// (orgdomain.SocialProviderOf).
		`CREATE TABLE social_accounts (
		user_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		url TEXT NOT NULL,
		url_key TEXT NOT NULL,
		seq INTEGER NOT NULL,
		ord INTEGER NOT NULL,
		PRIMARY KEY (user_id, url_key)
	) STRICT, WITHOUT ROWID`,
	}
}
