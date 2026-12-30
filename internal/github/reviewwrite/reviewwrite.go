// Package reviewwrite is what REST's and GraphQL's review writes share
// (milestone 4, docs/rest-pull-requests.md#writes,
// docs/graphql-pull-requests.md#reviews): which of what a caller sends, or of
// the state it is sent in, the twin doesn't model, or has no capture of
// GitHub's answer to, decided before anything is appended. Each API answers
// an Unsupported its own way: REST a named 501, GraphQL NOT_IMPLEMENTED.
//
// The domain (prdomain.ReviewSubmitted, ReviewStarted, ReviewDismissed,
// ReviewEdited, ReviewDeleted) holds the rules; this package only names the
// cases it can't hold, or that no capture shows GitHub answer, so both APIs
// refuse the same cases with the same words.
package reviewwrite

import (
	"context"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Unsupported is a review write the twin refuses before appending: What it
// is, and whether GitHub has an answer no capture shows (Unrecorded, REST's
// "GitHub's answer to ...") or the twin doesn't model the case at all.
type Unsupported struct {
	What       string
	Unrecorded bool
}

func notModelled(what string) *Unsupported { return &Unsupported{What: what} }

func unrecorded(what string) *Unsupported { return &Unsupported{What: what, Unrecorded: true} }

// AppWrite refuses an App's installation token a write to a pull request's
// conversation (a comment, a review, a review comment or a thread) that no
// source says it may make (docs/app-writers.md#refusals): changing another
// actor's comment, and any write while the conversation is locked. author
// wrote the comment being changed, "" for any other write. For people both
// turn on write, which for a bot the domain takes from its installation's
// contents, whatever the token was narrowed to. Each API asks once the
// token's grant and reach are known and what the write names is found.
func AppWrite(bot, author string, locked bool) *Unsupported {
	switch {
	case locked:
		return notModelled("an App's installation token on a locked conversation")
	case author != "" && !strings.EqualFold(author, bot):
		return notModelled("an App's installation token on another actor's comment")
	}
	return nil
}

// AppVerdict refuses an App's installation token (g, nil for a person's) a
// review of p with a verdict, submitted at once or from a pending review,
// where what it would count for isn't known: prdomain.Voter.Counts, by the
// installation's grants, as the decision itself reads them. A token whose
// contents is narrowed below its installation's is refused whatever the
// verdict, as an event can't say it was and which one GitHub judges by isn't
// known. A comment decides nothing, and the App's own pull request takes no
// verdict from it whatever it may do: the domain's refusal
// (prdomain.ErrOwnPull).
func AppVerdict(ctx context.Context, pulls *prproj.Reader, g *orgproj.Grant, v prproj.Viewer, p prproj.Pull, state prdomain.ReviewState) (*Unsupported, error) {
	if g == nil || state == prdomain.Commented || strings.EqualFold(p.Author.Login, string(v)) {
		return nil, nil //nolint:nilnil // nothing to refuse
	}
	if g.Job != 0 {
		return notModelled("a verdict by GitHub Actions, with a job's token: what it counts for isn't known, nor GitHub's answer where the repository's settings don't let it approve (A54)"), nil
	}
	contents := g.Installed[permContents]
	if g.Permissions[permContents] != contents {
		return notModelled("a verdict by an App's installation token whose contents permission is narrowed below its installation's"), nil
	}
	required, err := pulls.RequiredApprovals(ctx, v, p)
	if err != nil {
		return nil, fmt.Errorf("the base branch's rule: %w", err)
	}
	voter := prdomain.VoterOf(string(v), true, orgdomain.BotLevel(g.Installed), contents)
	if _, known := voter.Counts(state, required); known {
		return nil, nil //nolint:nilnil // nothing to refuse
	}
	if state == prdomain.Approved {
		return notModelled("an approval by an App's installation token without contents:write, unless the base branch requires approvals and the App has no administration:write"), nil
	}
	return notModelled("a request for changes by an App's installation token without contents:write"), nil
}

// AppDismissal refuses an App's installation token (g, nil for a person's) a
// dismissal without contents:write on the token and its installation
// (docs/app-writers.md#who-a-verdict-counts-for; inferred, as a person needs
// write). The domain doesn't know what the token was narrowed to, so each API
// asks before it appends; who the base branch's rule lets is the domain's
// (prdomain.MayDismiss). A grant's permissions are already capped at the
// installation's, so they speak for both; the role won't do, as
// administration raises it without contents.
func AppDismissal(g *orgproj.Grant) *Unsupported {
	if g == nil || orgdomain.LevelRank(g.Permissions[permContents]) >= orgdomain.LevelRank("write") {
		return nil
	}
	return notModelled("a dismissal by an App's installation token without contents:write on both the token and its installation")
}

// permContents is the App permission that lets it push, and so be a reviewer
// with write.
const permContents = "contents"

// UnknownDecision is why neither reviewDecision nor a merge under the review
// rule is served where they turn on an App's verdict, accepted before its
// installation or the base branch's rule changed, whose effect now isn't
// known (prdomain.UnknownVerdict).
const UnknownDecision = "while it depends on what an App's review without contents:write counts for (dismiss that review, or review again)"

// WhyUnknown is UnknownDecision for whatever they turn on
// (prdomain.DecisionUnmodelled).
func WhyUnknown(on prdomain.Unknown) string {
	switch on {
	case prdomain.UnknownOwners:
		return "while it depends on a code owner who isn't modelled (an App's bot in the base branch's CODEOWNERS, a file that isn't a regular one, or a plan that isn't set)"
	case prdomain.UnknownPush:
		return "while it depends on which push is the most recent reviewable one, or on whether an approval is of it (approve the head commit again, as someone who hasn't pushed since the diff last changed)"
	case prdomain.UnknownVerdict:
	}
	return UnknownDecision
}

// AppResolution refuses an App's installation token resolving or unresolving a
// thread another actor started, whose first comment is root: whether GitHub
// lets an App that can push do so isn't known
// (docs/app-writers.md#inline-comments-and-threads). The domain would, by the
// role its installation's contents gives. An API asks for an App alone, once
// the token's grants (contents:write too) and reach are known.
func AppResolution(bot string, root prproj.ReviewComment) *Unsupported {
	if strings.EqualFold(root.Author.Login, bot) {
		return nil
	}
	return notModelled("an App's installation token on a thread another actor started")
}

// Verdict is the review state an event names ("APPROVE", "REQUEST_CHANGES"
// or "COMMENT", as both APIs spell them). ok is false for anything else:
// GraphQL's DISMISS, which isn't modelled as a submission.
func Verdict(event string) (prdomain.ReviewState, bool) {
	switch event {
	case "APPROVE":
		return prdomain.Approved, true
	case "REQUEST_CHANGES":
		return prdomain.ChangesRequested, true
	case "COMMENT":
		return prdomain.Commented, true
	}
	return "", false
}

// OtherCommit refuses a reply sent on a commit other than the pull
// request's head: a reply takes its place from its thread, and what GitHub
// makes of a reply's own commit_id isn't captured. A nil commit wasn't
// sent, and is the head.
func OtherCommit(sent *string, head string) *Unsupported {
	if sent == nil || strings.EqualFold(*sent, head) {
		return nil
	}
	return unrecorded("a reply on a commit other than the pull request's head")
}

// InPull answers whether a full SHA, in any case, is one of the pull
// request's commits, and the SHA as the event names it:
// prproj.Reader.PullHasCommit for the pull request written to.
type InPull func(sha string) (string, bool, error)

// Commit is the commit a review, or a new thread, is placed on as the
// event names it (card 134b): "" for none sent or the head, else the
// commit sent, one of the pull request's commits (believed: the
// description of commit_id, "the SHA of the commit needing a comment. Not
// using the latest commit SHA may render your comment outdated"). what
// ("a review of", "a review comment on") names the refusal of any other
// commit: GitHub's answer (believed a 422) isn't captured.
func Commit(what string, sent *string, head string, in InPull) (string, *Unsupported, error) {
	if sent == nil || strings.EqualFold(*sent, head) {
		return "", nil, nil
	}
	sha, ok, err := in(*sent)
	switch {
	case err != nil:
		return "", nil, err
	case !ok:
		return "", unrecorded(what + " a commit that is not one of the pull request's commits"), nil
	}
	return sha, nil, nil
}

// ChangesWithoutBody refuses a request for changes with no body sent or
// pending: create-review's description requires one, and GitHub's answer
// isn't captured.
func ChangesWithoutBody(state prdomain.ReviewState, body string) *Unsupported {
	if state == prdomain.ChangesRequested && body == "" {
		return unrecorded("a request for changes without a body")
	}
	return nil
}

// TeamAsked refuses what, a write of v's that publishes a review of p, where
// v stands so to the teams asked to review it that no source says whether it
// ends their requests (docs/domain-pull-requests.md#a-teams-request, P24): a
// reply on its own, the pull request's author, and someone in a team under the
// one asked but not in it. A member's other
// reviews end the request, and anyone else's leave the team asked (believed).
func TeamAsked(p prproj.Pull, v prproj.Viewer, in prproj.InTeamsAsked, reply bool, what string) *Unsupported {
	var who string
	switch {
	case !in.Member:
		return nil
	case reply:
		who = "a member of the team"
	case strings.EqualFold(p.Author.Login, string(v)):
		who = "the pull request's author, a member of the team"
	case in.ChildOnly:
		who = "a member of a team under it"
	default:
		return nil
	}
	return notModelled(what + " while a team is asked to review, by " + who + " (whether it ends the team's request isn't modelled)")
}

// Place is a new thread's first comment as a caller sends it: a line, or a
// range ending at it, on a side of the diff now, or a position in the
// file's diff (REST's deprecated position, GraphQL's deprecated comments).
// The *Set fields say what was sent.
type Place struct {
	Path, Body            string
	Position              int
	PositionSet           bool
	Line, StartLine       int
	LineSet, StartLineSet bool
	// Side and StartSide are "" when not sent.
	Side, StartSide string
}

// PositionAt is the line a position names in a file of the pull request's
// diff as of the commit the comment is on (its head now, or an earlier
// commit, card 134b), false if it names none: prproj.Reader.DiffPlaceAt for
// the pull request and commit written to.
type PositionAt func(path string, position int) (gitmodel.DiffPlace, bool, error)

// Comment is the place as the event holds it, or what of it the twin
// refuses. A range may start on the other side (start_side, card 134); the
// domain checks it starts earlier in the diff. A position is placed by at
// on the line it names (believed, from the description of
// pulls/create-review-comment: "the number of lines down from the first
// "@@" hunk header"): an added or context line on the RIGHT, a removed line
// on the LEFT, as GitHub's own comments by position read back.
func (c Place) Comment(at PositionAt) (prdomain.InlineComment, *Unsupported, error) {
	if c.PositionSet {
		return c.byPosition(at)
	}
	switch {
	case !c.LineSet:
		return prdomain.InlineComment{}, unrecorded("a review comment with neither line nor position"), nil
	case c.StartLineSet && c.StartLine < 1:
		return prdomain.InlineComment{}, unrecorded("a review comment's start_line below 1"), nil
	case c.StartSide != "" && !c.StartLineSet:
		return prdomain.InlineComment{}, unrecorded("a review comment's start_side without start_line"), nil
	}
	ic := prdomain.InlineComment{Path: c.Path, Line: c.Line, Side: prdomain.Side(c.Side), Body: c.Body}
	if c.StartLineSet {
		ic.StartLine = c.StartLine
	}
	// A range on one side says no start side: the event names one only
	// across the sides, as a story would.
	if s := prdomain.Side(c.StartSide); s != "" && s != ic.SideOrDefault() {
		ic.StartSide = s
	}
	return ic, nil, nil
}

// byPosition is a comment by position on the line it names.
func (c Place) byPosition(at PositionAt) (prdomain.InlineComment, *Unsupported, error) {
	switch {
	case c.LineSet || c.StartLineSet || c.Side != "" || c.StartSide != "":
		return prdomain.InlineComment{}, unrecorded("a review comment by position that also names a line, range or side"), nil
	case c.Position < 1:
		return prdomain.InlineComment{}, unrecorded("a review comment at a position below 1"), nil
	}
	p, ok, err := at(c.Path, c.Position)
	if err != nil {
		return prdomain.InlineComment{}, nil, err
	}
	if !ok {
		return prdomain.InlineComment{}, unrecorded("a review comment at a position that names no line of the file's diff (a later hunk's header, a \"No newline\" line, past the diff, or a file not in it)"), nil
	}
	side := prdomain.Left
	if p.Right {
		side = prdomain.Right
	}
	return prdomain.InlineComment{Path: c.Path, Line: p.Line, Side: side, Body: c.Body}, nil, nil
}

// FileComment is a file-level comment on path, refused if it also names a
// place in the file (whether GitHub ignores it isn't captured).
func FileComment(path, body string, namesPlace bool) (prdomain.InlineComment, *Unsupported) {
	if namesPlace {
		return prdomain.InlineComment{}, notModelled("a file-level review comment that names a line, range, position or side")
	}
	return prdomain.InlineComment{Path: path, SubjectType: prdomain.OnFile, Body: body}, nil
}

// Submission refuses submitting the pending review r of p with state and
// the body sent (bodySent: one was sent, maybe empty) where the twin
// doesn't model it or no capture shows GitHub's answer. The team check is
// TeamAsked's.
func Submission(p prproj.Pull, r prproj.Review, state prdomain.ReviewState, body string, bodySent bool) *Unsupported {
	switch {
	case r.State != prproj.ReviewPending:
		return unrecorded("submitting a review that is already submitted")
	case !strings.EqualFold(r.CommitSHA, p.HeadSHA):
		return notModelled("submitting a pending review of an earlier commit than the head, started before a push or on an earlier commit (whether its commit_id moves to the head isn't modelled)")
	case bodySent && body == "" && r.Body != "":
		return notModelled("an empty body for a pending review with a body (whether it clears the body isn't modelled; leave body out to keep it)")
	}
	if body == "" {
		return ChangesWithoutBody(state, r.Body)
	}
	return nil
}

// Dismissal refuses each dismissal of r the domain refuses and no capture
// shows GitHub's answer to.
func Dismissal(p prproj.Pull, r prproj.Review, message string) *Unsupported {
	switch {
	case !p.Repository.Permission.AtLeast(orgdomain.Write):
		return unrecorded("dismissing a review without write")
	case r.State == prproj.ReviewPending:
		return unrecorded("dismissing a pending review")
	case r.State == prproj.ReviewCommented:
		return unrecorded("dismissing a comment-only review")
	case r.State == prproj.ReviewDismissed:
		return unrecorded("dismissing a review already dismissed")
	case strings.TrimSpace(message) == "":
		return unrecorded("a dismissal with an empty or blank message")
	}
	return nil
}

// Deletion refuses deleting a submitted review (the description documents
// a 422 with no body; no capture shows it).
func Deletion(r prproj.Review) *Unsupported {
	if r.State != prproj.ReviewPending {
		return unrecorded("deleting a submitted review")
	}
	return nil
}

// Edit refuses each edit of r's body the domain refuses and no capture shows
// GitHub's answer to: someone else's review, a pending one (the twin gives a
// pending review its body when it is submitted) and an empty or blank body.
func Edit(viewer string, r prproj.Review, body string) *Unsupported {
	switch {
	case !strings.EqualFold(r.Author.Login, viewer):
		return unrecorded("editing someone else's review")
	case r.State == prproj.ReviewPending:
		return notModelled("editing a pending review's body (submit it with the body instead)")
	case strings.TrimSpace(body) == "":
		return unrecorded("a review edit with an empty or blank body")
	}
	return nil
}

// Draft refuses adding a comment, a new thread or a reply, to r, the
// pending review a caller names or has on p (card 122b): a submitted review
// (no capture shows GitHub's answer), and one of an earlier commit than the
// head, started before a push or on an earlier commit (card 134b), when the
// comment names no commit of its own (which commit it is on, the review's
// or the head, isn't modelled, as for Submission).
func Draft(p prproj.Pull, r prproj.Review) *Unsupported {
	if u := DraftOnCommit(r); u != nil {
		return u
	}
	if !strings.EqualFold(r.CommitSHA, p.HeadSHA) {
		return notModelled("adding a comment to a pending review of an earlier commit than the head without naming the comment's commit (which commit it is on isn't modelled)")
	}
	return nil
}

// DraftOnCommit is Draft for a new comment that names its own commit
// (GraphQL's addPullRequestReviewComment with commitOID, card 134b): only
// a submitted review is refused, as the comment is on the commit it names
// whatever the review's.
func DraftOnCommit(r prproj.Review) *Unsupported {
	if r.State != prproj.ReviewPending {
		return unrecorded("adding a comment to a review that is already submitted")
	}
	return nil
}

// Reply refuses a reply to c: to a reply (REST's description: "Replies to
// replies are not supported"; GitHub's answer isn't captured), and to a
// comment of a pending review, the viewer's own included (the domain
// refuses it: answering one's own pending thread isn't modelled).
func Reply(c prproj.ReviewComment) *Unsupported {
	switch {
	case c.ReplyToID != 0:
		return notModelled("a reply to a reply (the description says replies to replies are not supported)")
	case c.PublishedAt == nil:
		return unrecorded("a reply to a comment of a pending review")
	}
	return nil
}

// Resolution refuses resolving (resolve true) or unresolving thread t, whose
// first comment is root, in the cases no capture shows GitHub's answer to
// (card 125): a thread of the viewer's own pending review (the domain keeps
// it the author's alone), and a thread already as asked.
func Resolution(t prproj.Thread, root prproj.ReviewComment, resolve bool) *Unsupported {
	switch {
	case root.PublishedAt == nil:
		return notModelled("a thread of a pending review")
	case resolve && t.IsResolved:
		return unrecorded("resolving a thread already resolved")
	case !resolve && !t.IsResolved:
		return unrecorded("unresolving a thread that isn't resolved")
	}
	return nil
}

// CommentEdit refuses editing review comment c's body in the cases the twin
// doesn't model or no capture shows GitHub's answer to (cards 125 and 126):
// a comment of a pending review, someone else's comment by a viewer with
// admin (admin may edit someone else's issue comment, captured; whether the
// same holds for a review comment isn't), and an empty or blank body.
// Someone else's comment by anyone else is the domain's refusal (only the
// author edits; believed, as issue comments' captured FORBIDDEN).
func CommentEdit(viewer string, admin bool, c prproj.ReviewComment, body string) *Unsupported {
	switch {
	case c.PublishedAt == nil:
		return notModelled("editing a comment of a pending review")
	case !strings.EqualFold(c.Author.Login, viewer) && admin:
		return notModelled("an admin editing someone else's review comment")
	case strings.TrimSpace(body) == "":
		return unrecorded("a review comment edit with an empty or blank body")
	}
	return nil
}

// CommentDeletion refuses deleting review comment c in the cases the twin
// doesn't model (cards 125 and 126): a comment of a pending review (deleting
// the review removes it whole), and a thread's first comment while the
// thread has replies (what becomes of them isn't documented). Someone else's
// comment by a viewer without write is the domain's refusal.
func CommentDeletion(c prproj.ReviewComment, hasReplies bool) *Unsupported {
	switch {
	case c.PublishedAt == nil:
		return notModelled("deleting a comment of a pending review")
	case c.ReplyToID == 0 && hasReplies:
		return notModelled("deleting a thread's first comment while it has replies (what becomes of them isn't documented)")
	}
	return nil
}
