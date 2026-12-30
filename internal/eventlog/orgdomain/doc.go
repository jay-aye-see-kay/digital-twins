// Package orgdomain is the content of the organisation domain's writes: the causes in
// docs/domain.md (users, organisations, membership, repositories, collaborators, Apps and their
// installations), and the rules that can be said of their values alone. What checks and applies
// them on the state is internal/projection/orgproj (docs/projection.md).
//
// A payload is a plain struct with JSON tags in snake_case that names its type (EventType), and
// says by itself what no state would take (Valid). It is listed in Domain.Payloads. Its apply
// tells Domain, the index that the old rules of other domains read until card 408.
//
// Logins, repository names and App slugs are case-insensitive, as on GitHub,
// and keep the case they were created with.
package orgdomain
