package ids

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
)

// MergeRequestUUID is the UUID of the asynchronous merge request the event
// seq made (REST's merge-async, card 121): a version 4 layout whose bits
// come from a hash of the sequence, so it is stable across runs and unique
// per event. GitHub's are random version 4 UUIDs (the description's
// examples).
func MergeRequestUUID(seq int64) string {
	var in [8]byte
	binary.BigEndian.PutUint64(in[:], uint64(seq)) //nolint:gosec // a sequence is positive
	h := sha256.Sum256(append([]byte("merge-async:"), in[:]...))
	b := h[:16]
	b[6] = b[6]&0x0f | 0x40 // version 4
	b[8] = b[8]&0x3f | 0x80 // RFC 4122 variant
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
