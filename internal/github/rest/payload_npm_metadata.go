package rest

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
)

// npmHost is GitHub's npm registry, as containerHost is its containers'.
const npmHost = "https://npm.pkg.github.com"

// npmVersionPayload adds an npm version's own members to it.
func (s *service) npmVersionPayload(ctx context.Context, x *exchange, b *obj, pkg pkgproj.Package, v pkgproj.Version, event string) error {
	n := pkg.FullName()
	manifest, err := s.packages.NPMManifest(ctx, x.viewer, n, v.ID)
	if err != nil {
		return fmt.Errorf("payload manifest: %w", err)
	}
	metadata, err := npmMetadata(manifest, npmHost+n.TarballPath(v.Name, v.NPM.Shasum), npmMembers(event))
	if err != nil {
		return err
	}
	b.set("npm_metadata", metadata).set("installation_command", "npm install "+n.String()+"@"+v.Name)
	return nil
}

// jsonShape is a type of JSON a member of npm_metadata may be, by the schema.
type jsonShape int

const (
	aString jsonShape = 1 << iota
	aBool
	anObject
	someStrings // an array of strings
	someObjects // an array of objects
)

// shapeOf is the shape of a value, both arrays' for an empty one.
func shapeOf(v any) jsonShape {
	switch v := v.(type) {
	case string:
		return aString
	case bool:
		return aBool
	case map[string]any:
		return anObject
	case []any:
		shape := someStrings | someObjects
		for _, e := range v {
			switch e.(type) {
			case string:
				shape &= someStrings
			case map[string]any:
				shape &= someObjects
			default:
				return 0
			}
		}
		return shape
	}
	return 0
}

type npmGroup struct {
	shapes  jsonShape
	members string
}

// npmMembers are the members of npm_metadata that a manifest may have, by the
// shapes the event's schema gives them, each with its name in the manifest if that is
// another. dist is by itself. package's schema has people as npm sends them, where
// registry_package's has strings, and some members as objects alone.
func npmMembers(event string) []npmGroup {
	either, people := aString|anObject, someStrings
	if event == "package" {
		either, people = anObject, someObjects
	}
	return []npmGroup{
		{aString, `name version description license main homepage readme
			git_head=gitHead id=_id node_version=_nodeVersion npm_version=_npmVersion`},
		{either, `author bugs repository directories`},
		{anObject, `dependencies dev_dependencies=devDependencies peer_dependencies=peerDependencies
			optional_dependencies=optionalDependencies scripts engines bin man`},
		{someStrings, `keywords files os cpu`},
		{people, `maintainers contributors`},
		{aBool, `has_shrinkwrap=_hasShrinkwrap`},
	}
}

// npmMetadata is what a version's manifest says, by the schema's names. Each
// member is as it was published, but for the tarball's address, which the client
// makes up: a packument has the registry's too. A member the manifest lacks, or
// has in a shape the schema doesn't, is left out: a package.json may have
// anything (believed: K34).
func npmMetadata(manifest json.RawMessage, tarball string, members []npmGroup) (*obj, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(manifest, &m); err != nil {
		return nil, fmt.Errorf("%w: npm manifest: %w", ErrRepresentation, err)
	}
	b := newObj()
	for _, group := range members {
		for f := range strings.FieldsSeq(group.members) {
			member, key, renamed := strings.Cut(f, "=")
			if !renamed {
				key = member
			}
			raw, there := m[key]
			if !there {
				continue
			}
			var value any
			if err := json.Unmarshal(raw, &value); err != nil {
				return nil, fmt.Errorf("%w: npm manifest's %s: %w", ErrRepresentation, key, err)
			}
			if shapeOf(value)&group.shapes != 0 {
				b.set(member, raw)
			}
		}
	}
	// The domain admits no manifest without a dist.
	var dist map[string]any
	if err := json.Unmarshal(m["dist"], &dist); err != nil {
		return nil, fmt.Errorf("%w: npm manifest's dist: %w", ErrRepresentation, err)
	}
	dist["tarball"] = tarball
	return b.set("dist", dist), nil
}
