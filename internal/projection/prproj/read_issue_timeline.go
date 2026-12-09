package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// GraphQL's Issue.timelineItems (card 100, docs/domain-issues.md#events-and-the-timeline):
// the same events and comments as REST's timeline (IssueTimeline), with the
// filters GraphQL has: the kinds wanted (itemTypes), a lower bound on the
// time (since), a number of items to skip, and both directions. Its cursors
// are keyed on the same ordering key as REST's timeline, an event's ID or a
// comment's ID scaled into the events' (timelineOrd), so a cursor a read
// made is one a later read can continue from, whatever has been added
// meanwhile.

// TimelineQuery is a read of an issue's timeline.
type TimelineQuery struct {
	// Filter says only Kinds and Comments are wanted; without it every item is.
	Filter bool
	// Kinds are the event kinds wanted (REST's names), and Comments whether
	// the issue's comments are.
	Kinds    []string
	Comments bool
	// Since, if set, keeps the items created at or after it (believed).
	Since *time.Time
	// Skip drops this many items from the start of the window the cursors
	// bound, before Page's size is taken.
	Skip int
	// Page is the window and the page: After and Before cursors and a size,
	// forward or backward. Its Offset is not used (Skip is).
	Page projection.PageArgs
}

// TimelinePage is a page of an issue's timeline with the counts GraphQL's
// connection has besides Total (the items the kinds and since leave, which
// is totalCount).
type TimelinePage struct {
	projection.Paged[TimelineItem]
	// Window is the number of items the cursors bound, before Skip and the
	// page's size (GraphQL's filteredCount).
	Window int
}

// timelineOrd is the key an item sorts by in a timeline: an event's ID, or a
// comment's ID scaled to sit among them by the sequence that made it.
func timelineOrd(comment int64) int64 {
	return comment*int64(ids.ChildrenPerSequence) + ids.EventBase
}

// TimelineCursor is the cursor of a comment in its issue's timeline, for
// the edge of a comment just made (GraphQL's addComment timelineEdge).
func TimelineCursor(comment int64) string {
	return projection.Cursor{ID: timelineOrd(comment)}.Encode()
}

// timelineKey is one item's place: the ordering key and which row it is.
type timelineKey struct{ ord, event, comment int64 }

// IssueTimelineItems reads an issue's timeline as the viewer sees it, or
// ErrNotFound if the viewer can't read the issue. Cursors that can't be read
// are projection.ErrCursor.
func (r *Reader) IssueTimelineItems(ctx context.Context, v Viewer, issueID int64, q TimelineQuery) (TimelinePage, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return TimelinePage{}, err
	}
	if _, err := e.requireIssue(ctx, issueID); err != nil {
		return TimelinePage{}, err
	}
	if q.Page.Size < 0 {
		return TimelinePage{}, fmt.Errorf("%w: %d", projection.ErrPageSize, q.Page.Size)
	}
	keys, err := e.timelineKeys(ctx, issueID, q)
	if err != nil {
		return TimelinePage{}, err
	}
	total := len(keys)
	keys, err = boundBy(keys, q.Page)
	if err != nil {
		return TimelinePage{}, err
	}
	window := len(keys)
	keys = keys[min(max(q.Skip, 0), len(keys)):]
	more := len(keys) > q.Page.Size
	if more {
		if q.Page.Backward {
			keys = keys[len(keys)-q.Page.Size:]
		} else {
			keys = keys[:q.Page.Size]
		}
	}
	out := TimelinePage{Window: window,
		Total: total}
	for _, k := range keys {
		item, err := e.timelineItem(ctx, r, v, k)
		if err != nil {
			return TimelinePage{}, err
		}
		out.Items = append(out.Items, item)
		out.Cursors = append(out.Cursors, projection.Cursor{ID: k.ord}.Encode())
	}
	if n := len(out.Cursors); n > 0 {
		out.StartCursor, out.EndCursor = out.Cursors[0], out.Cursors[n-1]
	}
	// The flags are Paginate's (and the offset's rule for what is skipped).
	bothBounds := q.Page.After != "" && q.Page.Before != ""
	switch {
	case q.Page.Backward:
		out.HasNext, out.HasPrevious = q.Page.Before != "" && !bothBounds, more
	default:
		out.HasNext, out.HasPrevious = more, (q.Page.After != "" && !bothBounds) || q.Skip > 0
	}
	return out, nil
}

// boundBy is the keys the cursors bound: after the After cursor's key and
// before the Before cursor's. A cursor's row may be gone, or have moved: the
// window is the keys on either side of its place.
func boundBy(keys []timelineKey, page projection.PageArgs) ([]timelineKey, error) {
	for _, b := range []struct {
		cursor string
		keep   func(ord, at int64) bool
	}{
		{page.After, func(ord, at int64) bool { return ord > at }},
		{page.Before, func(ord, at int64) bool { return ord < at }},
	} {
		if b.cursor == "" {
			continue
		}
		c, err := projection.DecodeCursor(b.cursor)
		if err != nil || c.HasKey {
			return nil, fmt.Errorf("%w: %q", projection.ErrCursor, b.cursor)
		}
		kept := keys[:0:0]
		for _, k := range keys {
			if b.keep(k.ord, c.ID) {
				kept = append(kept, k)
			}
		}
		keys = kept
	}
	return keys, nil
}

// timelineKeys are the keys of the items the kinds and since select, oldest
// first.
func (e *env) timelineKeys(ctx context.Context, issueID int64, q TimelineQuery) ([]timelineKey, error) {
	eventConds, commentConds := []string{`e.issue_id = ?`}, []string{`c.issue_id = ?`}
	eventArgs, commentArgs := []any{issueID}, []any{issueID}
	if q.Since != nil {
		at := projection.FormatTime(*q.Since)
		eventConds, eventArgs = append(eventConds, `e.created_at >= ?`), append(eventArgs, at)
		commentConds, commentArgs = append(commentConds, `c.created_at >= ?`), append(commentArgs, at)
	}
	if q.Filter {
		if len(q.Kinds) == 0 {
			eventConds = append(eventConds, `0`)
		} else {
			eventConds = append(eventConds, `e.kind IN (`+strings.TrimSuffix(strings.Repeat("?,", len(q.Kinds)), ",")+`)`)
			for _, k := range q.Kinds {
				eventArgs = append(eventArgs, k)
			}
		}
		if !q.Comments {
			commentConds = append(commentConds, `0`)
		}
	}
	// The conditions are fixed text with a ? for each value.
	query := `SELECT e.id AS ord, e.id AS event, 0 AS comment FROM issue_events e WHERE ` + strings.Join(eventConds, ` AND `) +
		` UNION ALL SELECT c.id * ` + strconv.Itoa(ids.ChildrenPerSequence) + ` + ` + strconv.FormatInt(ids.EventBase, 10) + `, 0, c.id FROM issue_comments c WHERE ` + strings.Join(commentConds, ` AND `) +
		` ORDER BY 1`
	keys, err := projection.QueryAll(ctx, e.db, func(rows *sql.Rows) (timelineKey, error) {
		var k timelineKey
		return k, scanErr(rows.Scan(&k.ord, &k.event, &k.comment))
	}, query, append(eventArgs, commentArgs...)...)
	if err != nil {
		return nil, fmt.Errorf("list the timeline: %w", err)
	}
	return keys, nil
}

// timelineItem reads the event or the comment a key names.
func (e *env) timelineItem(ctx context.Context, r *Reader, v Viewer, k timelineKey) (TimelineItem, error) {
	if k.comment != 0 {
		c, err := r.IssueCommentByID(ctx, v, k.comment)
		return TimelineItem{Comment: &c}, err
	}
	ev, err := e.eventByID(ctx, k.event)
	return TimelineItem{Event: &ev}, err
}
