package statedb

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
)

// Some of GitHub's connections (a pull request's files, commits and labels, a
// commit's parents, a pull request's assignees) don't page by key: a cursor is
// a position in the list, the base64 of its number ("1", "2", ...), so a row
// inserted or removed between pages shifts the next page, as REST's page
// numbers do (observed 2026-11-29 on cli/cli, docs/domain-pull-requests.md
// "Pagination and ordering"). PaginatePositions is their engine.

// PositionCursor is the cursor of the row at a position, counted from 1.
func PositionCursor(position int) string {
	return base64.RawStdEncoding.EncodeToString([]byte(strconv.Itoa(position)))
}

// DecodePosition parses a position cursor: the base64 (with or without
// padding, which GitHub accepts) of a non-negative number. Zero is "before
// the first row".
func DecodePosition(c string) (int, error) {
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(c, "="))
	if err != nil {
		return 0, fmt.Errorf("%w: %q", ErrCursor, c)
	}
	for _, b := range raw {
		if b < '0' || b > '9' {
			return 0, fmt.Errorf("%w: %q", ErrCursor, c)
		}
	}
	n, err := strconv.Atoi(string(raw))
	if err != nil {
		return 0, fmt.Errorf("%w: %q", ErrCursor, c)
	}
	return n, nil
}

// PaginatePositions pages a whole list by position. The window is the rows
// after the After cursor and before the Before cursor, with GitHub's odd
// rule, observed on `files`: Before alone excludes its own position, but
// with After as well it is included (rows after < n <= before), as if the
// window were a slice of the list of length before - after. A Before at or
// below the first position gives an empty window, where GitHub returns the
// last page of the list (an off-by-one that a consumer can't rely on).
//
// The flags follow the same observations, and differ from the keyset ones:
// forward, HasNext is whether the window holds more than the page and
// HasPrevious whether After (or Offset) is positive; backward, HasPrevious is
// whether the window holds more and HasNext whether Before was given. Offset,
// for REST's page numbers, skips that many rows and can't be combined with
// the cursors or Backward (ErrPageArgs).
func PaginatePositions[T any](items []T, p PageArgs) (Paged[T], error) {
	if p.Size < 0 {
		return Paged[T]{}, fmt.Errorf("%w: %d", ErrPageSize, p.Size)
	}
	if p.Offset < 0 || (p.Offset > 0 && (p.Backward || p.After != "" || p.Before != "")) {
		return Paged[T]{}, fmt.Errorf("%w: offset %d with backward %v, after %q, before %q", ErrPageArgs, p.Offset, p.Backward, p.After, p.Before)
	}
	// An offset (REST's page) is a window after that many rows.
	after, before := p.Offset, 0
	if p.After != "" {
		n, err := DecodePosition(p.After)
		if err != nil {
			return Paged[T]{}, err
		}
		after = n
	}
	hasBefore := p.Before != ""
	if hasBefore {
		n, err := DecodePosition(p.Before)
		if err != nil {
			return Paged[T]{}, err
		}
		before = n
	}

	// first and last are the window's positions, from 1.
	first, last := after+1, len(items)
	if hasBefore {
		last = min(last, before-1)
		if p.After != "" {
			last = min(len(items), before)
		}
	}
	window := max(0, last-first+1)

	size := min(p.Size, window)
	start := first
	if p.Backward {
		start = last - size + 1
	}
	page := Paged[T]{Total: len(items)}
	for i := range size {
		page.Items = append(page.Items, items[start+i-1])
		page.Cursors = append(page.Cursors, PositionCursor(start+i))
	}
	if size > 0 {
		page.StartCursor, page.EndCursor = page.Cursors[0], page.Cursors[size-1]
	}
	more := window > size
	if p.Backward {
		page.HasNext, page.HasPrevious = hasBefore, more
	} else {
		page.HasNext, page.HasPrevious = more, after > 0
	}
	return page, nil
}
