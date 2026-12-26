package graphql

import (
	"context"
	"fmt"
	"slices"

	gqlgen "github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// GitHub answers a request that names a repository by its legacy node ID
// ("MDEwOlJlcG9zaXRvcnkx", 010:Repository1) with a warning in the response's
// extensions (observed 2026-11-29, docs/domain.md "Identifiers"):
//
//	"extensions": {"warnings": [{"type": "DEPRECATION", "message": "...", "data": {...}, "link": "..."}]}

// legacyWarning is one of extensions.warnings, its members in the order
// observed.
type legacyWarning struct {
	Type    string            `json:"type"`
	Message string            `json:"message"`
	Data    legacyWarningData `json:"data"`
	Link    string            `json:"link"`
}

type legacyWarningData struct {
	Legacy string `json:"legacy_global_id"`
	Next   string `json:"next_global_id"`
}

// legacyWarnings are the legacy repository IDs one request resolved. It has
// a list of its own because gqlgen's RegisterExtension replaces a key's
// value. Fields resolve one at a time (gate), so it needs no lock.
type legacyWarnings struct {
	found []legacyFound
}

// legacyFound is a legacy ID, the ID to use instead and the field that named it.
type legacyFound struct {
	legacy, next string
	at           []gqlerror.Location
}

type legacyWarningsKey struct{}

func withLegacyWarnings(ctx context.Context, w *legacyWarnings) context.Context {
	return context.WithValue(ctx, legacyWarningsKey{}, w)
}

// repoByNode is the repository a node ID names, as the viewer sees it: id is
// the ID as sent, and n the database ID ids.ParseNode read from it. Every
// argument that names a repository is read here, because this is what warns
// of a legacy ID, and only once the viewer is known to see the repository: a
// hidden one's must answer as a missing one's, and not give away its new ID.
func (r *Resolver) repoByNode(ctx context.Context, id string, n int64) (orgproj.Repo, error) {
	repo, err := r.reader.RepoByID(ctx, viewerOf(ctx), n)
	if err != nil {
		return orgproj.Repo{}, fmt.Errorf("the repository a node ID names: %w", err)
	}
	if w, _ := ctx.Value(legacyWarningsKey{}).(*legacyWarnings); w != nil && id == ids.LegacyNode("Repository", n) {
		found := legacyFound{legacy: id, next: repo.NodeID()}
		if p := gqlgen.GetFieldContext(ctx).Field.Position; p != nil {
			found.at = []gqlerror.Location{{Line: p.Line, Column: p.Column}}
		}
		w.found = append(w.found, found)
	}
	return repo, nil
}

// addTo puts the warnings in a response, or nothing if there are none: one
// for each ID, however often it was given, in the order the document's fields
// name them, then as a field lists them (believed, both). Fields resolve in
// no fixed order, so the order they were found in would vary.
func (w *legacyWarnings) addTo(resp *gqlgen.Response) *gqlgen.Response {
	if len(w.found) == 0 {
		return resp
	}
	slices.SortStableFunc(w.found, func(a, b legacyFound) int { return compareLocations(a.at, b.at) })
	var out []legacyWarning
	seen := map[string]bool{}
	for _, f := range w.found {
		if seen[f.legacy] {
			continue
		}
		seen[f.legacy] = true
		out = append(out, legacyWarning{
			Type:    "DEPRECATION",
			Message: "The id " + f.legacy + " is deprecated. Update your cache to use the next_global_id from the data payload.",
			Data:    legacyWarningData{Legacy: f.legacy, Next: f.next},
			Link:    "https://docs.github.com",
		})
	}
	if resp.Extensions == nil {
		resp.Extensions = map[string]any{}
	}
	resp.Extensions["warnings"] = out
	return resp
}
