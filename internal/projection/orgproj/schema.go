package orgproj

// Schema implements projection.Module: the organisation domain's tables, from
// docs/domain.md, each in its feature (features). Both APIs read these rows:
// REST's snake_case and GraphQL's camelCase fields come from the same columns.
//
// Conventions:
//   - Database IDs are the sequence of the event that created the row
//     (internal/ids). Node IDs are derived from a kind and the ID, never
//     stored.
//   - Timestamps are text in projection.TimeFormat, so they sort as text.
//   - Logins, repository names and slugs keep the case they were created with;
//     the *_key columns are lowercase and carry the lookups and uniqueness
//     (GitHub matches case-insensitively).
//   - NULL means "not set": the API decides how each side renders it.
//   - Columns marked derived are written only by systems.
//   - Tables are STRICT with foreign keys on, so a dangling reference fails
//     loudly instead of reading as an empty result.
//   - A row that belongs to a repository references repos (or a row that
//     does) ON DELETE CASCADE, so deleting the repository (repo_deleted)
//     deletes it, in every module.
//   - Every reference says what deleting its target does: CASCADE or SET
//     NULL, or NO ACTION for a target never deleted while it is referenced
//     (actors, or a row whose apply deletes what references it first), so
//     such a delete fails the tick. prproj's schema_test.go checks this over
//     every module's tables.
func (m *Module) Schema() []string { return m.wiring.Tables }
