package prproj

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// GraphQL's Issue.timelineItems (card 100, docs/domain-issues.md#events-and-the-timeline):
// the same events and comments as REST's timeline (IssueTimeline), with the
// filters GraphQL has: the kinds wanted (itemTypes), a lower bound on the
// time (since), a number of items to skip, and both directions. Its cursors
// are keyed on the same ordering key as REST's timeline, an event's ID or a
// comment's ID scaled into the events' (timelineOrd), so a cursor a read
// made is one a later read can continue from, whatever has been added
// meanwhile.

// A pull request's timeline (card 128, docs/domain-pull-requests.md#the-timeline)
// is its issue's, with its reviews, review threads and commits besides. A
// submitted review sits at the cause that submitted it, its key that cause's
// sequence scaled as a comment's is; the viewer's own pending review (card
// 128b) at the cause that started it, which is its ID. A review thread sits
// just after the review its first comment is in, after that cause's events:
// the key plus threadSlot and its place among that review's threads. A
// commit sits at the cause that first brought it into the pull request,
// after that cause's events and threads: the cause's key plus commitSlot
// and its place among the commits the cause brought. Believed: no capture
// has a pull request's timeline.

// threadSlot and commitSlot are where a cause's threads and commits start
// among the keys of its items: after any events it made, which are fewer.
const (
	threadSlot = ids.ChildrenPerSequence / 4
	commitSlot = ids.ChildrenPerSequence / 2
)

// ErrUnmodelled is a timeline the twin can't key: a cause that brought more
// commits into a pull request than its keys have room for (commitSlot), or
// a review with more threads than threadSlot leaves room for.
var ErrUnmodelled = errors.New("not modelled")

// TimelineQuery is a read of an issue's timeline.
type TimelineQuery struct {
	// Filter says only Kinds, Comments, Reviews, Threads and Commits are
	// wanted; without it every item is.
	Filter bool
	// Kinds are the event kinds wanted (REST's names), and Comments whether
	// the issue's comments are, Reviews a pull request's reviews, Threads
	// its review threads and Commits its commits.
	Kinds    []string
	Comments bool
	Reviews  bool
	Threads  bool
	Commits  bool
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
type timelineKey struct {
	ord, event, comment, review, thread int64
	commit                              string
}

// IssueTimelineItems reads an issue's timeline as the viewer sees it, or
// ErrNotFound if the viewer can't read the issue. Cursors that can't be read
// are projection.ErrCursor.
func (r *Reader) IssueTimelineItems(ctx context.Context, v Viewer, issueID int64, q TimelineQuery) (TimelinePage, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return TimelinePage{}, err
	}
	ref, err := e.requireIssue(ctx, issueID)
	if err != nil {
		return TimelinePage{}, err
	}
	if q.Page.Size < 0 {
		return TimelinePage{}, fmt.Errorf("%w: %d", projection.ErrPageSize, q.Page.Size)
	}
	keys, pull, err := e.allTimelineKeys(ctx, issueID, ref.PullID, q)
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
	out := TimelinePage{Window: window, Total: total}
	for _, k := range keys {
		item, err := e.timelineItem(ctx, r, v, pull, k)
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

// allTimelineKeys is the keys of an issue's events and comments, and, for a
// pull request (pullID not 0), its reviews and commits merged in.
func (e *env) allTimelineKeys(ctx context.Context, issueID, pullID int64, q TimelineQuery) ([]timelineKey, *pullItems, error) {
	keys, err := e.timelineKeys(ctx, issueID, q)
	if err != nil || pullID == 0 {
		return keys, nil, err
	}
	pull, err := e.pullTimeline(ctx, pullID, q)
	if err != nil {
		return nil, nil, err
	}
	return mergeKeys(keys, pull.keys), pull, nil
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

// timelineItem reads the event, the comment, the review or the commit a key
// names.
func (e *env) timelineItem(ctx context.Context, r *Reader, v Viewer, pull *pullItems, k timelineKey) (TimelineItem, error) {
	switch {
	case k.review != 0:
		rv, err := r.ReviewByID(ctx, v, k.review)
		return TimelineItem{Review: &rv}, err
	case k.thread != 0:
		t, err := r.ThreadByID(ctx, v, k.thread)
		return TimelineItem{Thread: &t}, err
	case k.commit != "":
		c, err := e.commit(ctx, pull.ref.RepoID, k.commit)
		c.NodeRepoID = pull.nodeRepo
		return TimelineItem{Commit: &PullCommit{PullRef: pull.ref, Commit: c}}, err
	case k.comment != 0:
		c, err := r.IssueCommentByID(ctx, v, k.comment)
		return TimelineItem{Comment: &c}, err
	}
	ev, err := e.eventByID(ctx, k.event)
	return TimelineItem{Event: &ev}, err
}

// pullItems are a pull request's own timeline items, with what reading
// them needs.
type pullItems struct {
	ref      PullRef
	nodeRepo int64
	keys     []timelineKey
}

// pullTimeline keys a pull request's submitted reviews and its commits as
// a read sees them (shownTables), oldest first.
func (e *env) pullTimeline(ctx context.Context, pullID int64, q TimelineQuery) (*pullItems, error) {
	ref, err := e.requirePull(ctx, pullID)
	if err != nil {
		return nil, err
	}
	out := &pullItems{ref: ref}
	if out.nodeRepo, err = e.commitNodeRepo(ctx, pullID); err != nil {
		return nil, err
	}
	scaled := func(seq int64) int64 { return seq*int64(ids.ChildrenPerSequence) + ids.EventBase }
	var since string
	if q.Since != nil {
		since = projection.FormatTime(*q.Since)
	}
	viewer := orgproj.ViewerKey(e.v)
	if !q.Filter || q.Reviews {
		reviews, err := e.reviewKeys(ctx, pullID, since, viewer, scaled)
		if err != nil {
			return nil, err
		}
		out.keys = append(out.keys, reviews...)
	}
	if !q.Filter || q.Threads {
		threads, err := e.threadKeys(ctx, pullID, since, viewer, scaled)
		if err != nil {
			return nil, err
		}
		out.keys = append(out.keys, threads...)
	}
	if !q.Filter || q.Commits {
		commits, err := e.commitKeys(ctx, pullID, since, scaled)
		if err != nil {
			return nil, err
		}
		out.keys = append(out.keys, commits...)
	}
	slices.SortFunc(out.keys, func(a, b timelineKey) int { return cmp.Compare(a.ord, b.ord) })
	return out, nil
}

// commitKeys are the keys of the commits a pull request has now, each at
// the cause that first brought it in, after that cause's events (believed).
func (e *env) commitKeys(ctx context.Context, pullID int64, since string, scaled func(int64) int64) ([]timelineKey, error) {
	commits, _, err := e.shownTables(ctx, pullID)
	if err != nil {
		return nil, err
	}
	type arrival struct {
		seq int64
		sha string
	}
	// The arrivals of the commits the pull request has, by cause and
	// then by their place in its list.
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (arrival, error) {
		var a arrival
		return a, scanErr(rows.Scan(&a.seq, &a.sha))
	}, `SELECT a.seq, a.sha FROM `+commits+` c JOIN pull_commit_arrivals a ON a.pull_id = c.pull_id AND a.sha = c.sha
		WHERE c.pull_id = ? AND a.created_at >= ? ORDER BY a.seq, c.pos`, pullID, since)
	if err != nil {
		return nil, err
	}
	keys := make([]timelineKey, 0, len(rows))
	var last int64
	n := 0
	for _, a := range rows {
		if a.seq != last {
			last, n = a.seq, 0
		}
		if n >= commitSlot-1 {
			return nil, fmt.Errorf("%w: more than %d commits brought into a pull request at once", ErrUnmodelled, commitSlot-1)
		}
		n++
		keys = append(keys, timelineKey{ord: scaled(a.seq) + commitSlot + int64(n), commit: a.sha})
	}
	return keys, nil
}

// reviewKeys are the keys of a pull request's reviews since since: a
// submitted review at the cause that submitted it, and a pending review,
// its author's alone, at the cause that started it (its ID), with the time
// it was started (believed).
func (e *env) reviewKeys(ctx context.Context, pullID int64, since, viewer string, scaled func(int64) int64) ([]timelineKey, error) {
	reviews, err := queryAll(ctx, e.db, func(rows *sql.Rows) ([2]int64, error) {
		var x [2]int64
		return x, scanErr(rows.Scan(&x[0], &x[1]))
	}, `SELECT r.id, coalesce(r.submitted_seq, r.id) FROM reviews r WHERE r.pull_id = ? AND coalesce(r.submitted_at, r.created_at) >= ? AND `+reviewVisible+`
		ORDER BY 2`, pullID, since, viewer)
	if err != nil {
		return nil, err
	}
	keys := make([]timelineKey, 0, len(reviews))
	for _, rv := range reviews {
		keys = append(keys, timelineKey{ord: scaled(rv[1]), review: rv[0]})
	}
	return keys, nil
}

// threadKeys are the keys of a pull request's review threads since since:
// a thread is where its first comment's review is, the threads of one
// review in the order they were started; one whose first comment is pending
// is its author's alone (as reviewThreads).
func (e *env) threadKeys(ctx context.Context, pullID int64, since, viewer string, scaled func(int64) int64) ([]timelineKey, error) {
	threads, err := queryAll(ctx, e.db, func(rows *sql.Rows) ([2]int64, error) {
		var x [2]int64
		return x, scanErr(rows.Scan(&x[0], &x[1]))
	}, `SELECT t.id, coalesce(r.submitted_seq, r.id) FROM review_threads t JOIN review_comments c ON c.id = t.id JOIN reviews r ON r.id = c.review_id
		WHERE t.pull_id = ? AND coalesce(r.submitted_at, c.created_at) >= ? AND `+commentVisible+`
		ORDER BY 2, c.created_at, t.id`, pullID, since, viewer)
	if err != nil {
		return nil, err
	}
	keys := make([]timelineKey, 0, len(threads))
	var last int64
	n := 0
	for _, t := range threads {
		if t[1] != last {
			last, n = t[1], 0
		}
		if n >= commitSlot-threadSlot-1 {
			return nil, fmt.Errorf("%w: more than %d review threads started by one review", ErrUnmodelled, commitSlot-threadSlot-1)
		}
		n++
		keys = append(keys, timelineKey{ord: scaled(t[1]) + threadSlot + int64(n), thread: t[0]})
	}
	return keys, nil
}

// mergeKeys merges two lists of keys, each in order, into one.
func mergeKeys(a, b []timelineKey) []timelineKey {
	out := make([]timelineKey, 0, len(a)+len(b))
	out = append(append(out, a...), b...)
	slices.SortStableFunc(out, func(x, y timelineKey) int { return cmp.Compare(x.ord, y.ord) })
	return out
}

// PullCommitOf is a commit of a pull request as its timeline gives it (a
// stale dismissal's, card 128b), or ErrNotFound if the pull request doesn't
// have it now (believed: one a force push took away).
func (r *Reader) PullCommitOf(ctx context.Context, v Viewer, pullID int64, sha string) (PullCommit, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return PullCommit{}, err
	}
	ref, err := e.requirePull(ctx, pullID)
	if err != nil {
		return PullCommit{}, err
	}
	commits, _, err := e.shownTables(ctx, pullID)
	if err != nil {
		return PullCommit{}, err
	}
	var has int
	// commits is one of this package's table names.
	if err := e.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM `+commits+` WHERE pull_id = ? AND sha = ?)`, pullID, sha).Scan(&has); err != nil {
		return PullCommit{}, fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	if has == 0 {
		return PullCommit{}, fmt.Errorf("%w: commit %s of pull request %d", ErrNotFound, sha, pullID)
	}
	c, err := e.commit(ctx, ref.RepoID, sha)
	if err != nil {
		return PullCommit{}, err
	}
	if c.NodeRepoID, err = e.commitNodeRepo(ctx, pullID); err != nil {
		return PullCommit{}, err
	}
	return PullCommit{PullRef: ref, Commit: c}, nil
}
