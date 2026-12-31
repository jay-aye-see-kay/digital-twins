package twin

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/consistency"
)

// Settings are the consistency settings in force, as an API request reads
// them (card 023). Only use it inside Exclusive.
func (t *Twin) Settings(ctx context.Context) consistency.Settings {
	return consistency.Load(t.state.Read(ctx))
}
