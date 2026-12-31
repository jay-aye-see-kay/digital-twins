// Package domains is the one list of the modules of GitHub's twin (statedb.Module). The
// twin, the story builder and anything else that needs a state like the twin's call Modules,
// so a new one is added here and nowhere else.
package domains

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/feed"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/consistency"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/faults"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/hooks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pkgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/served"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Modules are the twin's, each after those whose tables it reads.
func Modules() []statedb.Module {
	return []statedb.Module{
		orgdb.Module(), consistency.Module(), prdb.Module(), faults.Module(), hooks.Module(), pkgdb.Module(),
		prdb.RunnerRules(),
		outbox.Module(), feed.Module(), ratelimit.Module(), served.Module(),
	}
}

// Payloads have a zero value of the content of each write there is, by its module.
func Payloads() []write.Payload {
	var out []write.Payload
	for _, m := range Modules() {
		out = append(out, m.Payloads()...)
	}
	return out
}
