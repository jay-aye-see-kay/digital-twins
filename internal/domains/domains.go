// Package domains is the one list of the modules of GitHub's twin (projection.Module). The
// twin, the story builder and anything else that needs a state like the twin's call Modules,
// so a new one is added here and nowhere else.
package domains

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/hookproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Modules are the twin's, each after those whose tables it reads. blobs has the bytes that
// their writes name by digest: blob.InlineOnly for a twin with no store of them.
//
// None has a check, a follow-up or a deadline yet (tasks/ready/396 to 406), so a runner rule
// is taken and nobody goes by it.
func Modules(blobs blob.Source) []projection.Module {
	return []projection.Module{
		orgproj.New(), consistproj.New(), prproj.New(), faultproj.New(), hookproj.New(), pkgproj.New(blobs),
		{Name: "runners", Payloads: []eventlog.Payload{runners.Scripted[prdomain.JobOutcome]{}, runners.Cleared{}}},
	}
}

// Payloads have a zero value of the content of each write there is, by its module.
func Payloads() []eventlog.Payload {
	var out []eventlog.Payload
	for _, m := range Modules(blob.InlineOnly{}) {
		out = append(out, m.Payloads...)
	}
	return out
}
