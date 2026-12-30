package prdomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// App permissions a pull request's writes need (docs/app-writers.md#grants).
const (
	permContents = "contents"
	permIssues   = "issues"
	permPulls    = "pull_requests"
)

// appGrant checks that an App's bot holds one of the permissions at write on
// the repository, through the event's installation (orgdomain.BotGrant). It is
// asked besides the bot's role, never instead of it: the role comes from
// contents and administration (orgdomain.BotLevel), and on a public
// repository is read even where the App isn't installed.
//
// It is the installation's grant as it is at the event. What the request's
// token was narrowed to is the API's to check, so a replay needs no token. A
// person passes, and so does GitHub Actions' bot as a seed tells of it, with no job to
// say whose token it was; a job's token has its own permissions (orgdomain.BotGrant).
func (d *Domain) appGrant(ev eventlog.Event, repo string, anyOf ...string) error {
	if !d.org.IsBot(ev.Actor) || ByActions(ev) {
		return nil
	}
	for _, permission := range anyOf {
		if orgdomain.LevelRank(d.org.BotGrant(ev, repo, permission)) >= orgdomain.LevelRank("write") {
			return nil
		}
	}
	return fmt.Errorf("%w: %q needs write on %v on %s", orgdomain.ErrAppPermission, ev.Actor, anyOf, repo)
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
