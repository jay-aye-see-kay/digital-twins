// Package ids makes Buildkite's identifiers: a UUID for each thing an event makes,
// and the GraphQL ID made from it. They depend on the event alone, never on chance,
// so a log gives the same ones each time it is loaded.
package ids

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"time"
)

// Kind is a type of Buildkite's GraphQL API, as its IDs name it.
type Kind string

// The kinds, as the examples of the REST pages have them.
const (
	User         Kind = "User"
	Organization Kind = "Organization"
	Cluster      Kind = "Cluster"
	Pipeline     Kind = "Pipeline"
	Build        Kind = "Build"
	Job          Kind = "Job"
	Agent        Kind = "Agent"
	// WebhookService is a notification service that is a webhook.
	WebhookService Kind = "NotificationServiceWebhook"
	// Queue is believed: the page's example of one has its cluster's (K2).
	Queue Kind = "ClusterQueue"
)

// UUID is the ID of the nth thing, from 0, that the event seq made at a time.
//
// It has the shape of a job's on public repositories (docs/buildkite.md, K2): 48
// bits of the time in milliseconds, then what looks like chance, with the version
// nibble 4. Here that is a hash of seq and n, so two things made in one second
// have IDs that say nothing of their order, as there.
func UUID(at time.Time, seq int64, n int) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%d/%d", seq, n))
	var b [16]byte
	binary.BigEndian.PutUint64(b[:8], uint64(at.UnixMilli())<<16)
	copy(b[6:], sum[:10])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// GraphQL is the GraphQL ID of a thing, the graphql_id of REST's bodies.
func GraphQL(kind Kind, uuid string) string {
	return base64.StdEncoding.EncodeToString([]byte(string(kind) + "---" + uuid))
}

// Secret is the part of an address that nobody is to guess, of a thing that the event
// seq made: 50 hex digits, as a pipeline's webhook and badge have. It is made as a UUID
// is, so whoever has the log can: a fixture, and no secret.
func Secret(seq int64, what string) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%d/%s", seq, what))
	return hex.EncodeToString(sum[:25])
}
