package prdomain

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// A file of a pull request marked viewed, or unmarked, by a reader (card
// 125, GraphQL's markFileAsViewed and unmarkFileAsViewed): per-viewer state,
// which GraphQL reads as a changed file's viewerViewedState. The cause is
// the mark; what was viewed (the file's blob then) and whether it has
// changed since (DISMISSED) are the state's.
//
// Believed, from the schema (FileViewedState: "The file has new changes
// since last viewed"): anyone who can read the pull request may mark its
// files, a path must be one of its changed files now, and neither write
// bumps anything.

// The viewed-file write types.
const (
	TypePRFileViewed   write.Type = "pr_file_viewed"
	TypePRFileUnviewed write.Type = "pr_file_unviewed"
)

func viewedPayloads() []write.Payload {
	return []write.Payload{PRFileViewed{}, PRFileUnviewed{}}
}

// PRFileViewed is the actor marking Path, a changed file of the pull
// request, as viewed: what it is at the pull request's head now.
type PRFileViewed struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Path   string `json:"path"`
}

// WriteType implements write.Payload.
func (PRFileViewed) WriteType() write.Type { return TypePRFileViewed }

// PRFileUnviewed is the actor taking back their mark on Path, a changed
// file of the pull request.
type PRFileUnviewed struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Path   string `json:"path"`
}

// WriteType implements write.Payload.
func (PRFileUnviewed) WriteType() write.Type { return TypePRFileUnviewed }
