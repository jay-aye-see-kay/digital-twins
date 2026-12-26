package npm

import (
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
)

// The packument's two forms, from npm's own description of them
// (docs/packages.md#installing). What GitHub's have is K13.

// published is a version's manifest with the address this registry serves its
// tarball at.
func published(origin string, n pkgdomain.Name, v pkgproj.NPMVersion) (npmdoc.Object, error) {
	manifest, err := npmdoc.Published(v.Manifest, tarballURL(origin, n, v.Name, v.Tarball.Shasum))
	if err != nil {
		return nil, fmt.Errorf("%s@%s: %w", n, v.Name, err)
	}
	return manifest, nil
}

func tagsOf(tags []pkgproj.Tag) npmdoc.Object {
	out := make(npmdoc.Object, len(tags))
	for i, t := range tags {
		out[i] = npmdoc.Member{Key: t.Name, Value: t.Version}
	}
	return out
}

// full is the whole packument. What it says of the package is what its latest
// version's manifest does.
func full(p pkgproj.Packument, name pkgdomain.Name, origin string) (npmdoc.Object, error) {
	id, latest := name.String(), ""
	for _, t := range p.Tags {
		if t.Name == npmdoc.LatestTag {
			latest = t.Version
		}
	}
	times := npmdoc.Object{
		{Key: "created", Value: npmdoc.Time(p.Package.CreatedAt)}, {Key: "modified", Value: npmdoc.Time(p.Package.UpdatedAt)},
	}
	var versions, about npmdoc.Object
	for _, v := range p.Versions {
		manifest, err := published(origin, name, v)
		if err != nil {
			return nil, err
		}
		versions = append(versions, npmdoc.Member{Key: v.Name, Value: manifest})
		times = append(times, npmdoc.Member{Key: v.Name, Value: npmdoc.Time(v.PublishedAt)})
		if v.Name == latest {
			about = manifest.Only("author", "bugs", "contributors", "description", "homepage", "keywords", "license",
				"readme", "readmeFilename", "repository")
		}
	}
	return slices.Concat(npmdoc.Object{
		{Key: "_id", Value: id},
		{Key: "name", Value: id},
		{Key: "dist-tags", Value: tagsOf(p.Tags)},
		{Key: "versions", Value: versions},
		{Key: "time", Value: times},
	}, about), nil
}

// abbreviated is the packument for an install: the members of each manifest that
// one needs, and no others.
func abbreviated(p pkgproj.Packument, name pkgdomain.Name, origin string) (npmdoc.Object, error) {
	var versions npmdoc.Object
	for _, v := range p.Versions {
		manifest, err := published(origin, name, v)
		if err != nil {
			return nil, err
		}
		// npm's description has the last two (K13).
		versions = append(versions, npmdoc.Member{Key: v.Name, Value: npmdoc.ForInstall(manifest, "directories", "_hasShrinkwrap")})
	}
	return npmdoc.Object{
		{Key: "name", Value: name.String()},
		{Key: "modified", Value: npmdoc.Time(p.Package.UpdatedAt)},
		{Key: "dist-tags", Value: tagsOf(p.Tags)},
		{Key: "versions", Value: versions},
	}, nil
}
