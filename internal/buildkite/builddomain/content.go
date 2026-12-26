package builddomain

import (
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// checkContent refuses a content whose bytes aren't there, naming them.
func (d *Domain) checkContent(c blob.Content) error {
	switch err := d.blobs.Check(c.Ref); {
	case err == nil:
		return nil
	case errors.Is(err, blob.ErrMissing):
		return fmt.Errorf("%w: %w. More than %d bytes are put at /_twin/blobs/{digest} first", eventlog.ErrReference, err, blob.InlineMax)
	default:
		return fmt.Errorf("%w: %w", eventlog.ErrInvalid, err)
	}
}
