// Package domains is the one list of the modules of GitHub's twin (projection.Module). The
// twin, the story builder and anything else that needs a state like the twin's call Modules,
// so a new one is added here and nowhere else.
package domains

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/feed"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/served"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/hookproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
)

// Modules are the twin's, each after those whose tables it reads.
//
// A type of write whose check isn't on the one state yet is a projection.Unchecked where its
// module declares it (tasks/ready/398 to 406).
func Modules() []projection.Module {
	return []projection.Module{
		orgproj.New(), consistproj.New(), prproj.New(), faultproj.New(), hookproj.New(), pkgproj.New(),
		prproj.RunnerRules(),
		outbox.Module(), feed.Module(), ratelimit.Module(), served.Module(),
	}
}

// Payloads have a zero value of the content of each write there is, by its module.
func Payloads() []eventlog.Payload {
	var out []eventlog.Payload
	for _, m := range Modules() {
		out = append(out, m.Payloads...)
	}
	return out
}
