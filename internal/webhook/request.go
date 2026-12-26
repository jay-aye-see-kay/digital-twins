package webhook

import (
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // G505: GitHub signs with SHA-1 too, in X-Hub-Signature
	"crypto/sha256"
	"encoding/hex"
	"hash"
	"net/url"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// userAgent is GitHub's prefix, documented, and the suffix of its example.
const userAgent = "GitHub-Hookshot/044aadd"

// The resource the webhook was created on (documented).
const (
	targetID   = "X-GitHub-Hook-Installation-Target-ID"
	targetType = "X-GitHub-Hook-Installation-Target-Type"
)

// maxPayload is GitHub's cap, 25 MB: a larger payload isn't delivered.
const maxPayload = 25_000_000

// request is what a delivery sends (docs/webhooks.md#the-request): the body in
// the hook's content type, and its headers.
func request(to Recipient, event, guid string, payload []byte) ([]Header, []byte) {
	body := payload
	if to.Hook.ContentType == orgdomain.HookForm {
		body = []byte("payload=" + url.QueryEscape(string(payload)))
	}
	return requestHeaders(to, event, guid, body), body
}

// requestHeaders are the headers of a delivery with the body, signed if the hook
// has a secret.
func requestHeaders(to Recipient, event, guid string, body []byte) []Header {
	contentType := "application/json"
	if to.Hook.ContentType == orgdomain.HookForm {
		contentType = "application/x-www-form-urlencoded"
	}
	headers := []Header{
		{Name: "Content-Type", Value: contentType},
		{Name: "User-Agent", Value: userAgent},
		{Name: "X-GitHub-Delivery", Value: guid},
		{Name: "X-GitHub-Event", Value: event},
		{Name: "X-GitHub-Hook-ID", Value: strconv.FormatInt(to.Hook.ID, 10)},
	}
	switch {
	case to.RepoID != 0:
		headers = append(headers,
			Header{Name: targetID, Value: strconv.FormatInt(to.RepoID, 10)},
			Header{Name: targetType, Value: "repository"})
	case to.OrgID != 0:
		headers = append(headers,
			Header{Name: targetID, Value: strconv.FormatInt(to.OrgID, 10)},
			Header{Name: targetType, Value: "organization"})
	default:
		// What its companion, the Target-Type, is for an App is open question W1.
		headers = append(headers, Header{Name: targetID, Value: strconv.FormatInt(to.AppID, 10)})
	}
	if to.Hook.Secret != nil {
		headers = append(headers,
			Header{Name: "X-Hub-Signature", Value: "sha1=" + sign(sha1.New, *to.Hook.Secret, body)},
			Header{Name: "X-Hub-Signature-256", Value: "sha256=" + sign(sha256.New, *to.Hook.Secret, body)})
	}
	return headers
}

// sign is the hex HMAC of the body.
func sign(h func() hash.Hash, secret string, body []byte) string {
	mac := hmac.New(h, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}
