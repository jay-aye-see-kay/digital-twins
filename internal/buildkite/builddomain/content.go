package builddomain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Content is the bytes of a log or an artifact as an event has them. In JSON it is the
// text itself, or an object that names a blob (blob.Ref). A log is saved as its text if
// it is one and small enough to be in its event (blob.InlineMax), so that a seed can be
// written, and read, by hand.
type Content struct{ blob.Ref }

// Text is a content that is a text.
func Text(s string) Content { return Content{blob.NewRef([]byte(s))} }

// MarshalJSON implements json.Marshaler.
func (c Content) MarshalJSON() ([]byte, error) {
	if c.Inline() && utf8.Valid(c.Data) {
		return json.Marshal(string(c.Data)) //nolint:wrapcheck // a text always does
	}
	return json.Marshal(c.Ref) //nolint:wrapcheck // the log's encoder says whose it is
}

// UnmarshalJSON implements json.Unmarshaler. It refuses a field that a blob hasn't, as
// the log's own decoder does.
func (c *Content) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		var text string
		if err := json.Unmarshal(data, &text); err != nil {
			return fmt.Errorf("a content's text: %w", err)
		}
		*c = Text(text)
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&c.Ref); err != nil {
		return fmt.Errorf("a content is a text, or a blob's digest, size and data: %w", err)
	}
	return nil
}

// checkContent refuses a content whose bytes aren't there, naming them.
func (d *Domain) checkContent(c Content) error {
	switch err := d.blobs.Check(c.Ref); {
	case err == nil:
		return nil
	case errors.Is(err, blob.ErrMissing):
		return fmt.Errorf("%w: %w. More than %d bytes are put at /_twin/blobs/{digest} first", eventlog.ErrReference, err, blob.InlineMax)
	default:
		return fmt.Errorf("%w: %w", eventlog.ErrInvalid, err)
	}
}
