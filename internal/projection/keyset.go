package projection

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/msgpack"
)

// ErrCursor means a cursor could not be decoded, or doesn't belong to the
// ordering it was given to.
var ErrCursor = errors.New("invalid cursor")

// cursorPrefix starts every cursor's bytes. It is GitHub's: observed
// 2026-11-29, a GraphQL cursor is URL-safe base64, with padding, of "cursor:v2:"
// and a MessagePack array.
const cursorPrefix = "cursor:v2:"

// Cursor is an opaque keyset cursor: where a page ended, as the sort key and
// the row ID (AGENTS.md: not an offset, so pagination under change behaves
// like GitHub's and a consumer sees duplicates and gaps the same way). A
// listing orders by (Key, ID) and the next page continues strictly after (or,
// descending, before) the pair, so rows created or changed meanwhile move in
// and out of the pages that haven't been read yet.
//
// The encoding is GitHub's (observed 2026-11-29 on repositories, members and
// collaborators): the MessagePack array [key, id] for an ordering with a
// sort key (a timestamp, or a name), and [id] for the default order, which is
// by ID alone. It doesn't name the ordering, as GitHub's doesn't, so a
// listing can only tell a cursor of the wrong shape from its own (HasKey, and
// whether the key is a timestamp for the time orderings).
type Cursor struct {
	// Key is the sort key's value on the last row, as text. Timestamps are
	// stored as ISO 8601 with a Z, so they sort as text. Unused unless HasKey.
	Key string
	// Key2 is a second sort key after Key, for an ordering with two (GitHub's
	// reviews are [submittedAt, createdAt, id]). Unused unless HasKey2.
	Key2 string
	// HasKey is false for the default order, by ID alone, and HasKey2 says
	// the cursor has a second key.
	HasKey, HasKey2 bool
	// Number says Key is a count, as CountKeySQL writes it, which GitHub puts
	// in the cursor as an integer (observed 2026-11-29: [0, id] for
	// repositories by STARGAZERS).
	Number bool
	// ID is the last row's database ID, the tie-break.
	ID int64
}

// CountKeySQL is the sort key of a count: the SQL expression, zero-padded so
// it sorts as text as it does as a number. Its Spec sets NumberKey.
func CountKeySQL(count string) string { return "printf('%010d', " + count + ")" }

// maxCount is the largest count CountKeySQL's ten digits hold.
const maxCount = 9_999_999_999

// Encode returns the cursor as the string given to clients.
func (c Cursor) Encode() string {
	buf := []byte(cursorPrefix)
	switch {
	case !c.HasKey:
		buf = append(buf, msgpack.Array1)
	case c.Number:
		n, err := strconv.ParseUint(c.Key, 10, 64)
		if err != nil {
			panic(fmt.Sprintf("projection: cursor count: %v", err)) // CountKeySQL writes digits
		}
		buf = msgpack.AppendUint(append(buf, msgpack.Array2), n)
	case c.HasKey2:
		buf = appendKeys(append(buf, msgpack.Array3), c.Key, c.Key2)
	default:
		buf = appendKeys(append(buf, msgpack.Array2), c.Key)
	}
	buf = msgpack.AppendUint(buf, uint64(c.ID)) //nolint:gosec // database IDs are positive sequence numbers
	return base64.URLEncoding.EncodeToString(buf)
}

// appendKeys appends a cursor's text keys.
func appendKeys(buf []byte, keys ...string) []byte {
	for _, k := range keys {
		var err error
		if buf, err = msgpack.AppendString(buf, k); err != nil {
			// A key is a timestamp or a name of at most 100 characters.
			panic(fmt.Sprintf("projection: cursor key: %v", err))
		}
	}
	return buf
}

// DecodeCursor parses what Encode made.
func DecodeCursor(s string) (Cursor, error) {
	raw, err := base64.URLEncoding.DecodeString(s)
	if err != nil || len(raw) <= len(cursorPrefix) || string(raw[:len(cursorPrefix)]) != cursorPrefix {
		return Cursor{}, fmt.Errorf("%w: %q", ErrCursor, s)
	}
	body := raw[len(cursorPrefix):]
	var c Cursor
	switch body[0] {
	case msgpack.Array1:
		body = body[1:]
	case msgpack.Array2, msgpack.Array3:
		c.HasKey = true
		n := 1
		if body[0] == msgpack.Array3 {
			n = 2
		}
		body = body[1:]
		if count, rest, err := msgpack.ReadUint(body); err == nil && n == 1 && count <= maxCount {
			c.Key, c.Number, body, n = fmt.Sprintf("%010d", count), true, rest, 0
		}
		for i := range n {
			var k string
			if k, body, err = msgpack.ReadString(body); err != nil {
				return Cursor{}, fmt.Errorf("%w: %q: %w", ErrCursor, s, err)
			}
			if i == 0 {
				c.Key = k
			} else {
				c.Key2, c.HasKey2 = k, true
			}
		}
	default:
		return Cursor{}, fmt.Errorf("%w: %q", ErrCursor, s)
	}
	id, rest, err := msgpack.ReadUint(body)
	if err != nil || len(rest) != 0 || id > 1<<62 {
		return Cursor{}, fmt.Errorf("%w: %q", ErrCursor, s)
	}
	c.ID = int64(id)
	return c, nil
}
