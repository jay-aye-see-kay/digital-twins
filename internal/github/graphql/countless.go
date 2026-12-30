package graphql

import (
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/msgpack"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// countlessPrefix starts a countless cursor's bytes: GitHub's "cursor:v2:" and
// a two-element MessagePack array (msgpack.Array2) whose first element, the
// sort key, is nil (0xc0).
const countlessPrefix = "cursor:v2:\x92\xc0"

// countless is how GitHub pages pullRequests(orderBy: COMMENTS) (captured
// 2026-12-02, pr-orders, both directions on two repositories): ordered by the
// count, each cursor is [null, id], without it, so a page after one has no
// rows, no next or previous page and null cursors, whatever lies beyond it,
// while totalCount is still the whole list's. read is the keyset listing; the
// first page (and a last page without a cursor) is its, with its cursors
// made countless.
//
// believed: a page before a countless cursor is empty too, as after one is;
// and a cursor of another shape (a CREATED_AT one) is INVALID_CURSOR_ARGUMENTS,
// as for the other orderings.
func countless[T any](read func(statedb.PageArgs) (statedb.Paged[T], error)) func(statedb.PageArgs) (statedb.Paged[T], error) {
	return func(p statedb.PageArgs) (statedb.Paged[T], error) {
		if p.After == "" && p.Before == "" {
			page, err := read(p)
			if err != nil {
				return page, err
			}
			for i, c := range page.Cursors {
				if page.Cursors[i], err = countlessCursor(c); err != nil {
					return statedb.Paged[T]{}, err
				}
			}
			if n := len(page.Cursors); n > 0 {
				page.StartCursor, page.EndCursor = page.Cursors[0], page.Cursors[n-1]
			}
			return page, nil
		}
		for _, c := range []string{p.After, p.Before} {
			if c != "" && !isCountless(c) {
				return statedb.Paged[T]{}, fmt.Errorf("%w: %q is not a cursor of this ordering", statedb.ErrCursor, c)
			}
		}
		all, err := read(statedb.PageArgs{})
		if err != nil {
			return all, err
		}
		return statedb.Paged[T]{Total: all.Total}, nil
	}
}

// countlessCursor is a state cursor as GitHub's [null, id].
func countlessCursor(s string) (string, error) {
	c, err := statedb.DecodeCursor(s)
	if err != nil {
		return "", fmt.Errorf("countless cursor: %w", err)
	}
	buf := msgpack.AppendUint([]byte(countlessPrefix), uint64(c.ID)) //nolint:gosec // database IDs are positive sequence numbers
	return base64.URLEncoding.EncodeToString(buf), nil
}

// isCountless says whether s is a cursor countlessCursor made.
func isCountless(s string) bool {
	raw, err := base64.URLEncoding.DecodeString(s)
	if err != nil || !strings.HasPrefix(string(raw), countlessPrefix) {
		return false
	}
	_, rest, err := msgpack.ReadUint(raw[len(countlessPrefix):])
	return err == nil && len(rest) == 0
}
