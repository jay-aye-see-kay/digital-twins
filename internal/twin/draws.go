package twin

import (
	"context"
	"encoding/binary"
	"fmt"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// Draws is the twin's seeded random source as API handlers draw from it:
// GitHub's own random choices, such as GET /zen's phrase. Each draw is the
// next from its stream, so it depends on every draw before it. Only draw inside Exclusive.
type Draws struct{ t *Twin }

// Draws is the API's random source (Draws).
func (t *Twin) Draws() Draws { return Draws{t: t} }

// From has fn draw from a stream of the twin's, by its name.
func (d Draws) From(stream string, fn func(from *rng.Source)) error { return d.t.held.Draw(stream, fn) }

// api is the stream of the API's own random answers.
const api = "api"

// IntN returns a number in [0, n).
func (d Draws) IntN(n int) (drawn int, err error) {
	err = d.From(api, func(from *rng.Source) { drawn = from.IntN(n) })
	return drawn, err
}

// Seed is 32 bytes for a name, of the twin's random seed and the name alone, and not from the
// stream: the same whenever it is asked. The key that a repository's secrets are sealed for is
// made of it (docs/actions-config.md#secrets).
func (d Draws) Seed(name string) [32]byte {
	from := d.t.Rand().Fork(api).Fork("seed " + name)
	var out [32]byte
	for i := 0; i < len(out); i += 8 {
		binary.BigEndian.PutUint64(out[i:], from.Uint64())
	}
	return out
}

// Token draws the string of an installation token that no token has or had. It is drawn for
// the number of the write that will issue it, and not from the stream, so one
// twin's differ from each other. A story or the harness may have told that very one: the next is
// drawn then.
func (d Draws) Token(ctx context.Context) (string, error) {
	draws := d.t.Rand().Fork(api).Fork("token " + strconv.FormatInt(d.t.held.Seq()+1, 10))
	for {
		token := orgdomain.NewToken(draws.IntN)
		taken, err := d.t.reader.TokenTaken(ctx, token)
		if err != nil {
			return "", fmt.Errorf("whether a token is taken: %w", err)
		}
		if !taken {
			return token, nil
		}
	}
}
