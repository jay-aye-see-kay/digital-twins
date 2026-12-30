package server

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// missingRunsHeader says which workflow runs GitHub has, or may have, on the commits whose
// checks an answer tells of, and the twin couldn't start (docs/checks.md#a-check-that-is-missing).
// The body is as if there were none, which on GitHub it isn't. GraphQL's answer has them in
// its extensions.
const missingRunsHeader = "X-Twin-Missing-Runs"

// maxMissingNamed is how many the header names, as a client may take only so long a one.
const maxMissingNamed = 10

func sayMissing(h http.Header, runs []prdomain.NotStarted) {
	if len(runs) == 0 {
		return
	}
	named := make([]string, 0, maxMissingNamed+1)
	for i, n := range runs {
		if i == maxMissingNamed {
			named = append(named, fmt.Sprintf("%d more", len(runs)-i))
			break
		}
		if n.Path == "" { // which the token may not read (prproj's missingShown)
			named = append(named, fmt.Sprintf("a workflow's for %s at %s", n.Event, n.SHA))
			continue
		}
		path := (&url.URL{Path: n.Path}).EscapedPath() // a file may be called anything
		named = append(named, fmt.Sprintf("%s for %s at %s", path, n.Event, n.SHA))
	}
	h.Set(missingRunsHeader, strings.Join(named, ", ")+"; see GET /__control/actions")
}
