package webhook

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// issueComment is the issue_comment event, not built yet: a conversation comment, on an issue or a pull request.
func issueComment() Family {
	const event = "issue_comment"
	return Family{Event: event, Causes: unbuilt(event,
		prdomain.TypeIssueCommentPosted,
		prdomain.TypeIssueCommentEdited,
		prdomain.TypeIssueCommentDeleted,
		prdomain.TypeIssueCommentPinned,
		prdomain.TypeIssueCommentUnpinned,
	)}
}
