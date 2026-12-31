package blob

import (
	"bytes"
	"encoding/json"
	"fmt"
	"unicode/utf8"
)

// Content is a blob that a write may tell as its text, such as a log. In JSON it is
// the text itself, or an object that names the blob (Ref). It is written as its text if it
// has its bytes and they are one, so that a rule or a report can be written, and read, by
// hand.
type Content struct{ Ref }

// Text is a content that is a text.
func Text(s string) Content { return Content{NewRef([]byte(s))} }

// MarshalJSON implements json.Marshaler.
func (c Content) MarshalJSON() ([]byte, error) {
	if c.Brought() && utf8.Valid(c.Data) {
		return json.Marshal(string(c.Data)) //nolint:wrapcheck // a text always does
	}
	return json.Marshal(c.Ref) //nolint:wrapcheck // the encoder says whose it is
}

// UnmarshalJSON implements json.Unmarshaler. It refuses a field that a Ref hasn't, as
// the bodies of /__control are read (control.Body).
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
