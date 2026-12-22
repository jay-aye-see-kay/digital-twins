package prdomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// A file of a pull request marked viewed, or unmarked, by a reader (card
// 125, GraphQL's markFileAsViewed and unmarkFileAsViewed): per-viewer state,
// which GraphQL reads as a changed file's viewerViewedState. The cause is
// the mark; what was viewed (the file's blob then) and whether it has
// changed since (DISMISSED) are the projection's.
//
// Believed, from the schema (FileViewedState: "The file has new changes
// since last viewed"): anyone who can read the pull request may mark its
// files, a path must be one of its changed files now, and neither event
// bumps anything.

// The viewed-file event types.
const (
	TypePRFileViewed   eventlog.Type = "pr_file_viewed"
	TypePRFileUnviewed eventlog.Type = "pr_file_unviewed"
)

func viewedPayloads() []eventlog.Payload {
	return []eventlog.Payload{PRFileViewed{}, PRFileUnviewed{}}
}

// PRFileViewed is the actor marking Path, a changed file of the pull
// request, as viewed: what it is at the pull request's head now.
type PRFileViewed struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Path   string `json:"path"`
}

// EventType implements eventlog.Payload.
func (PRFileViewed) EventType() eventlog.Type { return TypePRFileViewed }

func (p PRFileViewed) check(d *Domain, ev eventlog.Event) error {
	return d.checkChangedFile(ev, p.Repo, p.Number, p.Path)
}

func (PRFileViewed) apply(*Domain, eventlog.Event) {}

// PRFileUnviewed is the actor taking back their mark on Path, a changed
// file of the pull request.
type PRFileUnviewed struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Path   string `json:"path"`
}

// EventType implements eventlog.Payload.
func (PRFileUnviewed) EventType() eventlog.Type { return TypePRFileUnviewed }

func (p PRFileUnviewed) check(d *Domain, ev eventlog.Event) error {
	return d.checkChangedFile(ev, p.Repo, p.Number, p.Path)
}

func (PRFileUnviewed) apply(*Domain, eventlog.Event) {}

// checkChangedFile is the rule both share: the actor can read the pull
// request, and path is one of its changed files now (by its path at the
// head: a renamed file's new path).
func (d *Domain) checkChangedFile(ev eventlog.Event, repo string, number int, path string) error {
	a, pr, err := d.pullAccess(ev, repo, number, orgdomain.Read)
	if err != nil {
		return err
	}
	for _, f := range d.diff(a.rs, pr) {
		if f.Path == path {
			return nil
		}
	}
	return fmt.Errorf("%w: %q is not a changed file of #%d", eventlog.ErrReference, path, number)
}
