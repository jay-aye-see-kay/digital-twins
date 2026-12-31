package orgdomain

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// sshKeyTypes are the public key types GitHub accepts (GitHub's docs,
// "Generating a new SSH key": RSA, ECDSA, Ed25519 and their security-key
// forms; DSA was dropped in 2022). Believed: no capture adds a key.
var sshKeyTypes = []string{ //nolint:gochecknoglobals // a constant list
	"ssh-rsa", "ssh-ed25519",
	"ecdsa-sha2-nistp256", "ecdsa-sha2-nistp384", "ecdsa-sha2-nistp521",
	"sk-ssh-ed25519@openssh.com", "sk-ecdsa-sha2-nistp256@openssh.com",
}

// SSHKey is a public key as GitHub keeps it: its type and its base64 blob,
// joined by a space. GitHub drops the comment (the third field of an
// authorized_keys line): its API gives the key back without it (GitHub's
// docs' examples; believed, as no capture lists a key).
type SSHKey string

// ParseSSHKey reads a public key in OpenSSH's one-line form ("type base64
// [comment]"): the type must be one GitHub accepts and the blob must be
// base64 that names the same type, as ssh-keygen writes it.
func ParseSSHKey(text string) (SSHKey, error) {
	fields := strings.Fields(text)
	if len(fields) < 2 {
		return "", fmt.Errorf("%w: %q is not an SSH public key", write.ErrInvalid, text)
	}
	typ, enc := fields[0], fields[1]
	if !slices.Contains(sshKeyTypes, typ) {
		return "", fmt.Errorf("%w: key type %q is not one GitHub accepts", write.ErrInvalid, typ)
	}
	blob, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return "", fmt.Errorf("%w: the key's base64: %w", write.ErrInvalid, err)
	}
	if len(blob) < 4 {
		return "", fmt.Errorf("%w: the key is too short", write.ErrInvalid)
	}
	n := binary.BigEndian.Uint32(blob)
	if uint64(n) > uint64(len(blob)-4) || //nolint:gosec // len(blob) >= 4 above
		string(blob[4:4+n]) != typ {
		return "", fmt.Errorf("%w: the key's blob is not a %s key", write.ErrInvalid, typ)
	}
	return SSHKey(typ + " " + enc), nil
}

// Fingerprint is the key's SHA-256 fingerprint as `ssh-keygen -l` prints it,
// "SHA256:" and the unpadded base64 of the blob's digest: derived, never
// stored. Believed to be the form GraphQL's PublicKey.fingerprint gives, as
// GitHub's settings page shows it; GitHub once showed MD5 hex, and no capture
// lists a key (docs/domain.md, Actor).
func (k SSHKey) Fingerprint() string {
	_, enc, _ := strings.Cut(string(k), " ")
	blob, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return "" // unreachable: an SSHKey comes from ParseSSHKey
	}
	sum := sha256.Sum256(blob)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}
