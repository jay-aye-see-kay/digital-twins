package prdomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// App permissions the conversation's writes need (docs/app-writers.md#grants).
const (
	permContents = "contents"
	permIssues   = "issues"
	permPulls    = "pull_requests"
)

// ErrAppPermission is an App's bot whose installation doesn't give it the
// permission a comment, review or thread write needs on the repository
// (GitHub: "Resource not accessible by integration"). It wraps
// eventlog.ErrNotAllowed.
var ErrAppPermission = fmt.Errorf("%w: the App's installation doesn't grant this", eventlog.ErrNotAllowed)

// appGrant checks that an App's bot holds one of the permissions at write on
// the repository, through the event's installation (orgdomain.BotGrant). It is
// asked besides the bot's role, never instead of it: the role comes from
// contents and administration (orgdomain.BotLevel), and on a public
// repository is read even where the App isn't installed.
//
// It is the installation's grant as it is at the event. What the request's
// token was narrowed to is the API's to check, so a replay needs no token. A
// person passes, and so does GitHub Actions' bot, which has no installation:
// its job token's permissions aren't modelled.
func (d *Domain) appGrant(ev eventlog.Event, repo string, anyOf ...string) error {
	if !d.org.IsBot(ev.Actor) || orgdomain.IsActions(ev.Actor) {
		return nil
	}
	for _, permission := range anyOf {
		if orgdomain.LevelRank(d.org.BotGrant(ev, repo, permission)) >= orgdomain.LevelRank("write") {
			return nil
		}
	}
	return fmt.Errorf("%w: %q needs write on %v on %s", ErrAppPermission, ev.Actor, anyOf, repo)
}

// commentAccess is issueAccess for an event on an issue's conversation
// comments. An App may comment on a pull request with issues or
// pull_requests, and on a plain issue with issues alone (believed).
func (d *Domain) commentAccess(ev eventlog.Event, repo string, number int) (access, *issue, error) {
	a, is, err := d.issueAccess(ev, repo, number, orgdomain.Read)
	if err != nil {
		return access{}, nil, err
	}
	anyOf := []string{permIssues}
	if is.pull != nil {
		anyOf = append(anyOf, permPulls)
	}
	return a, is, d.appGrant(ev, repo, anyOf...)
}

// reviewAccess is pullAccess for an event on a pull request's reviews, their
// comments and their threads: an App needs pull_requests.
func (d *Domain) reviewAccess(ev eventlog.Event, repo string, number int, need orgdomain.Permission) (access, *pull, error) {
	a, pr, err := d.pullAccess(ev, repo, number, need)
	if err != nil {
		return access{}, nil, err
	}
	return a, pr, d.appGrant(ev, repo, permPulls)
}
