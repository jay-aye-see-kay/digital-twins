package orgproj

// invitationTables are the organisation invitations' (card 076).
func invitationTables() []string {
	return []string{
		// Invitations to join an organisation, to a user or an email
		// address, one per invitee: the ID is the member_invited event's
		// sequence, the time the event's, the inviter its actor. A user's
		// invitation is also their pending memberships row. Accepting or
		// cancelling deletes the row; an invitation older than the lifetime
		// in force has failed (read against the clock: invitationLive), and
		// stays until it is cancelled or the invitee is invited again.
		`CREATE TABLE org_invitations (
		id INTEGER PRIMARY KEY,
		org_id INTEGER NOT NULL REFERENCES orgs (actor_id) ON DELETE NO ACTION,
		invitee_id INTEGER REFERENCES actors (id) ON DELETE NO ACTION,
		email TEXT,
		email_key TEXT,
		role TEXT NOT NULL CHECK (role IN ('member', 'admin')),
		inviter_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		created_at TEXT NOT NULL,
		CHECK ((invitee_id IS NULL) <> (email IS NULL)),
		UNIQUE (org_id, invitee_id),
		UNIQUE (org_id, email_key)
	) STRICT`,

		// The teams an invitation adds its invitee to, as a member, when
		// they accept.
		`CREATE TABLE org_invitation_teams (
		invitation_id INTEGER NOT NULL REFERENCES org_invitations (id) ON DELETE CASCADE,
		team_id INTEGER NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
		PRIMARY KEY (invitation_id, team_id)
	) STRICT, WITHOUT ROWID`,
		`CREATE INDEX org_invitation_teams_by_team ON org_invitation_teams (team_id, invitation_id)`,

		// The IDs of cancelled invitations: cancelling one again answers as
		// the first time did (captured: GitHub answered 204 twice,
		// docs/raw-captures.md#card-049-progress).
		`CREATE TABLE cancelled_org_invitations (
		id INTEGER PRIMARY KEY,
		org_id INTEGER NOT NULL REFERENCES orgs (actor_id) ON DELETE NO ACTION
	) STRICT`,

		// The invitation rate limit's counter: each invitation-type change
		// (an invitation made, a role changed) with the moment it stops
		// counting, 24 hours after it.
		`CREATE TABLE invitation_changes (
		seq INTEGER PRIMARY KEY,
		org_id INTEGER NOT NULL REFERENCES orgs (actor_id) ON DELETE NO ACTION,
		ends_at TEXT NOT NULL
	) STRICT`,
		`CREATE INDEX invitation_changes_by_org ON invitation_changes (org_id, ends_at)`,

		// The same for a repository (card 272): each invitation sent to it,
		// whatever became of it since.
		`CREATE TABLE repo_invitations_sent (
		seq INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		ends_at TEXT NOT NULL
	) STRICT`,
		`CREATE INDEX repo_invitations_sent_by_repo ON repo_invitations_sent (repo_id, ends_at)`,

		// The invitation limits the harness set (invitation_limits_set): the
		// rate limit and the lifetime in seconds (0 never expires); NULL, or
		// no row, is GitHub's (invitationLimit and
		// OrgInvitationLifetime).
		`CREATE TABLE invitation_settings (
		only INTEGER PRIMARY KEY CHECK (only = 1),
		rate_limit INTEGER,
		lifetime INTEGER
	) STRICT`,
	}
}
