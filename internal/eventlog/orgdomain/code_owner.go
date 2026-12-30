package orgdomain

// What CODEOWNERS asks of this domain (card 178,
// docs/domain-branch-protection.md#codeowners): who an owner it names is, and
// their access. Whether they count is prdomain's rule (CodeOwners), which the
// projection asks the same of its tables.

// OwnerUser is a user a CODEOWNERS file may name.
type OwnerUser struct {
	ID    int64
	Login string
	// Permission is theirs on the repository, from any source.
	Permission Permission
}

// OwnerTeam is a team a CODEOWNERS file may name.
type OwnerTeam struct {
	ID   int64
	Slug string
	// Privacy is who sees the team, and Permission what it, or a team above
	// it, was granted on the repository.
	Privacy    TeamPrivacy
	Permission Permission
	// Assigns says review assignment is on.
	Assigns bool
}
