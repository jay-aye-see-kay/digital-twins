package story

import (
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgnpm"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
)

// NPM is an npm package, there or not: its first Publish makes it. Get one from
// World.NPM or RepoRef.NPM.
type NPM struct {
	packageHandle[*NPM]

	source string // the repository of its package.json, "" for none
}

// NPM refers to an npm package by its name with its scope, the owner:
// "@acme/web". It is linked to no repository unless Source says so. It has no
// default actor: say By.
func (w *World) NPM(name string) *NPM {
	p := &NPM{}
	p.packageHandle = packageHandle[*NPM]{w: w, kind: pkgdomain.NPM, name: name, self: p}
	return p
}

// NPM refers to an npm package of the repository's owner, whose Source is the
// repository: "web" of acme/api is @acme/web. It acts as whoever the
// repository's handle does.
func (r *RepoRef) NPM(name string) *NPM {
	owner, _, _ := strings.Cut(r.name, "/")
	p := r.w.NPM("@" + strings.ToLower(owner) + "/" + name).Source(r.name)
	p.actor = r.actor
	return p
}

// Source is the repository that the package.json of later versions names,
// "owner/name", which links the package to it, once.
func (p *NPM) Source(repo string) *NPM {
	p.source = repo
	return p
}

// npmVersion is a version being told.
type npmVersion struct {
	pkgnpm.Package

	tags []string
}

// NPMPart is something said of a version: NPMFile, NPMField or NPMTag.
type NPMPart func(v *npmVersion)

// NPMFile is a file in the version, its path from the package's root.
func NPMFile(path, content string) NPMPart {
	return func(v *npmVersion) { v.Files = append(v.Files, pkgnpm.File{Path: path, Content: content}) }
}

// NPMField is a member of the version's package.json, such as "description",
// "dependencies" or "bin", with a value that encoding/json takes.
func NPMField(key string, value any) NPMPart {
	return func(v *npmVersion) { v.Fields = append(v.Fields, pkgnpm.Field{Key: key, Value: value}) }
}

// NPMTag publishes the version with a dist-tag, as npm's --tag does, and not with
// "latest". A tag that is on another version moves.
func NPMTag(tag string) NPMPart {
	return func(v *npmVersion) { v.tags = append(v.tags, tag) }
}

// Publish makes a version and publishes it as "latest", unless NPMTag says
// otherwise. The same parts always make the same tarball, whenever it is
// published. It has to fit in its event: 64 KiB, its headers included
// (docs/packages.md#the-blob-store).
func (p *NPM) Publish(version string, parts ...NPMPart) *NPM {
	p.w.settle()
	v := npmVersion{Name: p.name, Version: version}
	for _, part := range parts {
		part(&v)
	}
	if p.source != "" {
		// As npm's client writes it, whatever the package.json had.
		v.Fields = append(v.Fields, pkgnpm.Field{Key: "repository", Value: map[string]string{
			"type": "git", "url": "git+https://github.com/" + p.source + ".git",
		}})
	}
	if v.tags == nil {
		v.tags = []string{npmdoc.LatestTag}
	}
	published, err := v.Publish(v.tags...)
	if err != nil {
		p.w.failf("%s: %v", p.name, err)
		return p
	}
	p.w.emit(p.actor, published)
	return p
}

// Tag puts a dist-tag on a version, as `npm dist-tag add` does. One that is on
// another version moves.
func (p *NPM) Tag(tag, version string) *NPM {
	return p.set(pkgdomain.NPMTagSet{Package: p.name, Tag: tag, Version: version})
}

// Untag removes a dist-tag, as `npm dist-tag rm` does.
func (p *NPM) Untag(tag string) *NPM {
	return p.set(pkgdomain.NPMTagRemoved{Package: p.name, Tag: tag})
}

// DeleteVersion deletes a version from the package, with the tags it has.
func (p *NPM) DeleteVersion(version string) *NPM { return p.deleteVersion(version) }

// RestoreVersion undoes DeleteVersion, within 30 days.
func (p *NPM) RestoreVersion(version string) *NPM { return p.restoreVersion(version) }

// Downloads says how often a version has been downloaded in all, which the twin
// doesn't count. It is the harness's to say, whoever the handle acts as.
func (p *NPM) Downloads(version string, total int64) *NPM { return p.downloads(version, total) }
