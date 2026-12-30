package server

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/consistency"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

const wantConsistency = `consistency settings, such as {"updated_at_delay": 10, "mergeable_delay": 2}`

func setConsistency(p consistency.ConsistencySet) (write.Payload, error) { return p, nil }

func (c *ownControl) consistency(ctx context.Context) (any, error) {
	return c.twin.Consistency(ctx) //nolint:wrapcheck // the twin's error says what it was doing
}
