package rest

import (
	"net/http"
	"slices"
	"strings"
)

// asked is an endpoint that one of Buildkite's own clients asks for.
type asked struct{ method, path string }

// askedByClients are the endpoints that no page has and that Buildkite's own clients ask
// for: go-buildkite 5.43.0, and bk 3.78.0 for the last two. They are there, or were, so
// Buildkite's 404 for a path that isn't would mislead. "..." is anything below, and no
// method is any. TestGoBuildkite (cmd/buildkite-twin) fails for one that is missing.
func askedByClients() []asked {
	const (
		org       = "/v2/organizations/{org.slug}"
		cluster   = org + "/clusters/{cluster.id}"
		analytics = "/v2/analytics/organizations/{org.slug}"
	)
	return []asked{
		{http.MethodPost, org + "/agents"},
		{http.MethodDelete, org + "/agents/{agent.id}"},
		{"", cluster + "/agent-trust-policies/..."},
		{http.MethodGet, cluster + "/queues/{queue.id}/insights"},
		// The pages have a PUT of these three.
		{http.MethodPatch, cluster + "/queues/{queue.id}"},
		{http.MethodPatch, cluster + "/tokens/{token.id}"},
		{http.MethodPatch, org + "/pipelines/{pipeline.slug}/schedules/{schedule.id}"},
		{"", org + "/deployables/..."},
		{"", org + "/deployable-versions/..."},
		{"", org + "/releases/..."},
		{http.MethodPost, org + "/teams/{team.uuid}/suite"},
		{http.MethodGet, analytics + "/builds/{build.id}/executions/slowest"},
		{http.MethodGet, analytics + "/suites/{suite.slug}/flaky-tests"},
		{http.MethodPost, "/v2/packages/organizations/{org.slug}/registries/{registry.slug}/packages/upload"},
		{"", cluster + "/github-actions-secret-migrations/..."},
		{http.MethodGet, analytics + "/builds/{build.id}/preflight/v1"},
	}
}

// onNoPage is the operation of a request that no page has, if a client of Buildkite's own
// asks for it. It is never served.
func onNoPage(method, path string) (operation, bool) {
	segs := segments(path)
	for _, one := range askedByClients() {
		template, below := strings.CutSuffix(one.path, "/...")
		parts := segments(template)
		if one.method != "" && one.method != method || len(segs) < len(parts) || len(segs) > len(parts) && !below {
			continue
		}
		if slices.EqualFunc(parts, segs[:len(parts)], func(part, seg string) bool {
			return part == literal(seg) || strings.HasPrefix(part, "{") && seg != ""
		}) {
			return operation{method: method, path: template, id: method + " " + one.path, note: "no page has it, though a client of Buildkite's own asks for it"}, true
		}
	}
	return operation{}, false
}
