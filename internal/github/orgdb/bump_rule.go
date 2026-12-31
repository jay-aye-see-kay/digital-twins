package orgdb

// Status says how well a rule the state implements is established: the
// terms of docs/domain.md "How to read this", plus captured.
type Status string

// The statuses a rule can have.
const (
	// Known: a recording settled it.
	Known Status = "known"
	// Captured: one capture run against the test org showed it
	// (docs/raw-captures.md); stronger than observed, not yet known.
	Captured Status = "captured"
	// Observed: seen by hand against real GitHub, not yet a recording.
	Observed Status = "observed"
	// Believed: from the spec and docs, or inferred.
	Believed Status = "believed"
)

// BumpRule describes, for one write type, the updatedAt rule that this package or prdb
// implements (card 013): what the write bumps, in words, how well that is
// established and where the rule comes from. Each keeps a table of
// these with one entry per write type it owns, beside the code that does the
// bumping, so the rule is in one place and a new write type can't forget it.
type BumpRule struct {
	// Bumps says what the write bumps, in words: "nothing" for none.
	Bumps string
	// Delayed says GitHub makes the bump readable only some seconds later
	// (docs/domain-pull-requests.md "updatedAt"), as the twin does when it is told to
	// (consistency.Settings.UpdatedAtDelay).
	Delayed bool
	Status  Status
	// Source is the doc row the rule implements, or why it bumps nothing.
	Source string
}
