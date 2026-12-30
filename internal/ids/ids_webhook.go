package ids

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
)

// WebhookGUID is X-GitHub-Delivery of the place'th webhook event (from 1)
// that the write with the sequence causes: the shape of GitHub's example, a
// version 1 UUID ("0b989ba4-242f-11e5-81e1-c7b6966d2516"), whose bits come
// from a hash of the two, so it is stable across runs and its time means
// nothing. Every hook the event goes to shares it, as GitHub documents, and so
// does a redelivery.
func WebhookGUID(seq int64, place int) string {
	var in [16]byte
	binary.BigEndian.PutUint64(in[:8], uint64(seq))   //nolint:gosec // a sequence is positive
	binary.BigEndian.PutUint64(in[8:], uint64(place)) //nolint:gosec // a place is positive
	h := sha256.Sum256(append([]byte("webhook:"), in[:]...))
	b := h[:16]
	b[6] = b[6]&0x0f | 0x10 // version 1
	b[8] = b[8]&0x3f | 0x80 // RFC 4122 variant
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// InstallationNode is an App installation's node ID, still GitHub's legacy
// format whatever its age: base64 of "023:IntegrationInstallation" and the ID.
// Believed, from published samples of real payloads (docs/webhooks.md, [S12]).
func InstallationNode(id int64) string { return LegacyNode("IntegrationInstallation", id) }
