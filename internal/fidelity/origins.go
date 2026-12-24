package fidelity

import (
	"net/http"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/container"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/npm"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// The origins a step's request can go to (Step.Origin). The API's is empty, so a
// recording of the API alone says nothing of it.
const (
	OriginAPI       = ""
	OriginContainer = "container"
	OriginNPM       = "npm"
)

// Where GitHub serves the package registries, as captured URLs start.
const (
	githubContainer = "https://ghcr.io"
	githubNPM       = "https://npm.pkg.github.com"
)

// registryOrigin is a package registry as the replay reaches it.
type registryOrigin struct {
	origin string // Step.Origin
	name   string // in the report
	url    string // GitHub's
	serve  func(t *twin.Twin, url string) http.Handler
}

// registryOrigins lists the registries, in the order the report shows them.
func registryOrigins() []registryOrigin {
	return []registryOrigin{
		{OriginContainer, "container registry", githubContainer, container.New},
		{OriginNPM, "npm registry", githubNPM, npm.New},
	}
}

// registryAt is the registry whose origin a captured URL is on.
func registryAt(url string) (registryOrigin, bool) {
	for _, o := range registryOrigins() {
		if strings.HasPrefix(url, o.url+"/") {
			return o, true
		}
	}
	return registryOrigin{}, false
}

// originName is a registry's name in the report.
func originName(origin string) string {
	for _, o := range registryOrigins() {
		if o.origin == origin {
			return o.name
		}
	}
	return "unknown origin " + origin
}
