package orgdomain

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// The token of a GitHub Actions job, GITHUB_TOKEN (card 325,
// docs/actions.md#job-tokens): an installation token of the built-in App for one job, in
// the repository its workflow is in, with the permissions the job asked for. An event made with one names the job (eventlog.Event.Job).

// JobTokenLifetime is how long a job's token lasts if the job does: "it can only be
// refreshed for up to 24 hours" (GitHub's page on GITHUB_TOKEN).
const JobTokenLifetime = 24 * time.Hour

// ErrJobTokenOver means an event names a job whose token has ended, or that has none.
var ErrJobTokenOver = fmt.Errorf("%w: the job has no token that is good now", eventlog.ErrNotAllowed)

// The levels of an App permission that a job's token can have.
const (
	levelRead  = "read"
	levelWrite = "write"
)

// tokenScopes are the permissions a workflow can give its jobs' token, by the App
// permissions' names, each with the highest level it has: all of the page's.
func tokenScopes() map[string]string {
	const read, write = levelRead, levelWrite
	return map[string]string{
		"actions": write, "artifact_metadata": write, "attestations": write, "checks": write, "code_quality": write,
		"contents": write, "copilot_requests": write, "deployments": write, "discussions": write, "id_token": write,
		"issues": write, "packages": write, "pages": write, "pull_requests": write, "security_events": write,
		"statuses": write, "vulnerability_alerts": read,
	}
}

// writeOnly says a permission of a job's token has no read level.
func writeOnly(name string) bool { return name == "copilot_requests" || name == "id_token" }

// AllJobPermissions is what `permissions: read-all` and `write-all` give: each
// permission at the level, those that have no write at read, and those that have no
// read not at all.
func AllJobPermissions(level string) map[string]string {
	out := map[string]string{}
	for name, highest := range tokenScopes() {
		switch {
		case level == highest:
			out[name] = level
		case level == levelWrite:
			out[name] = highest
		case !writeOnly(name):
			out[name] = level
		}
	}
	return out
}

// CheckJobPermissions checks the permissions a planned job asks for: those a workflow
// can give, at a level each has.
func CheckJobPermissions(perms map[string]string) error {
	scopes := tokenScopes()
	for _, name := range slices.Sorted(maps.Keys(perms)) {
		highest, ok := scopes[name]
		level := perms[name]
		if !ok || (level != levelRead && level != levelWrite) || LevelRank(level) > LevelRank(highest) || level == levelRead && writeOnly(name) {
			return fmt.Errorf("%w: a job's token can't have %q: %q", eventlog.ErrInvalid, name, level)
		}
	}
	return nil
}

// JobPermissions are what a job's token may do. asked is what its workflow gives it,
// nil if it doesn't say, when it has the defaults: contents and packages at read, or if
// write is the setting everything at write but id_token (believed: a workflow has to ask
// for that). fromFork makes them read-only: "the permissions are adjusted to change any
// write permissions to read only". Like any App's it always has metadata at read
// (believed).
func JobPermissions(asked map[string]string, write, fromFork bool) map[string]string {
	out := map[string]string{}
	switch {
	case asked != nil:
		maps.Copy(out, asked)
	case write:
		out = AllJobPermissions(levelWrite)
		delete(out, "id_token")
	default:
		out["contents"], out["packages"] = levelRead, levelRead
	}
	if fromFork {
		for name := range out {
			if writeOnly(name) {
				delete(out, name)
				continue
			}
			out[name] = levelRead
		}
	}
	out["metadata"] = levelRead
	return out
}

// ValidToken checks a token's string.
func ValidToken(token string) error {
	if !tokenPattern.MatchString(token) {
		return fmt.Errorf("%w: a token is 1 to 255 letters, digits, '_', '.' or '-'", eventlog.ErrInvalid)
	}
	return nil
}
