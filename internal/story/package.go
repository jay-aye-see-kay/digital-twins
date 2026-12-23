package story

import (
	"strings"

	"github.com/opencontainers/go-digest"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgimage"
)

// Package is a container package, there or not: its first Image makes it. Get
// one from World.Package or RepoRef.Package.
type Package struct {
	packageHandle[*Package]

	source string // the source label of its images, "" for none
}

// Package refers to a container package by "owner/name", such as "acme/web". It
// is linked to no repository unless Source says so. It has no default actor: say
// By.
func (w *World) Package(name string) *Package {
	p := &Package{}
	p.packageHandle = packageHandle[*Package]{w: w, kind: pkgdomain.Container, name: name, self: p}
	return p
}

// Package refers to one of the repository's container packages, as its workflows
// name them: "web" of acme/api is acme/api/web, and Source is the repository. It
// acts as whoever the repository's handle does.
func (r *RepoRef) Package(name string) *Package {
	p := r.w.Package(r.name + "/" + name).Source(r.name)
	p.actor = r.actor
	return p
}

// Source labels the package's later images with the repository they are built
// from, "owner/name", which links the package to it, once.
func (p *Package) Source(repo string) *Package {
	p.source = "https://github.com/" + repo
	return p
}

// Image is an image or an index that was pushed.
type Image struct {
	pushed   pkgdomain.ContainerManifestPushed
	platform *v1.Platform // nil for an index
}

// Digest is the manifest's, and the name of the package's version.
func (i *Image) Digest() digest.Digest { return i.pushed.Manifest.Digest }

// ImagePart is something said of an image: File, Label or Platform.
type ImagePart func(w *World, i *pkgimage.Image)

// File is a file in the image, in a layer of its own, as a Dockerfile's COPY
// makes: images with the same file share the layer.
func File(path, content string) ImagePart {
	return func(w *World, i *pkgimage.Image) {
		layer, err := pkgimage.Layer(path, content)
		if err != nil {
			w.failf("%v", err)
			return
		}
		i.Layers = append(i.Layers, layer)
	}
}

// Label is a label of the image, such as image-spec's AnnotationDescription.
func Label(key, value string) ImagePart {
	return func(_ *World, i *pkgimage.Image) { i.Labels[key] = value }
}

// Platform is what the image runs on, "linux/arm64" or "linux/arm/v7". It is
// linux/amd64 unless this says otherwise.
func Platform(platform string) ImagePart {
	return func(w *World, i *pkgimage.Image) {
		os, rest, _ := strings.Cut(platform, "/")
		arch, variant, _ := strings.Cut(rest, "/")
		if os == "" || arch == "" {
			w.failf("Platform(%q): want os/architecture or os/architecture/variant", platform)
			return
		}
		i.Platform = v1.Platform{OS: os, Architecture: arch, Variant: variant}
	}
}

// Image builds an image and pushes it with a tag, "" for none. A tag that is on
// another version moves. The same parts always make the same digest, whenever
// they are pushed. A file has to fit in its event with its tar's headers: 64 KiB
// in all (docs/packages.md#the-blob-store).
func (p *Package) Image(tag string, parts ...ImagePart) *Image {
	p.w.settle()
	i := pkgimage.Image{Platform: v1.Platform{OS: "linux", Architecture: "amd64"}, Labels: map[string]string{}}
	if p.source != "" {
		i.Labels[v1.AnnotationSource] = p.source
	}
	for _, part := range parts {
		part(p.w, &i)
	}
	pushed, err := i.Push(p.name, tag)
	p.push(pushed, err)
	return &Image{pushed: pushed, platform: &i.Platform}
}

// Index pushes a multi-platform image with a tag, "" for none: an index of
// images that were pushed to the package before it.
func (p *Package) Index(tag string, images ...*Image) *Image {
	p.w.settle()
	manifests := make([]v1.Descriptor, 0, len(images))
	for _, i := range images {
		d := pkgimage.Descriptor(i.pushed.MediaType, i.pushed.Manifest)
		d.Platform = i.platform
		manifests = append(manifests, d)
	}
	pushed, err := pkgimage.Index(p.name, tag, nil, manifests...)
	p.push(pushed, err)
	return &Image{pushed: pushed}
}

// Tag puts a tag on an image, as `docker tag` and a push do: its manifest is
// pushed again under the tag, which moves if it is on another version.
func (p *Package) Tag(tag string, image *Image) *Package {
	p.w.settle()
	again := image.pushed
	again.Package, again.Tag = p.name, tag
	p.w.emit(p.actor, again)
	return p
}

// push emits what was made, or fails the story with why it wasn't.
func (p *Package) push(pushed pkgdomain.ContainerManifestPushed, err error) {
	if err != nil {
		p.w.failf("%s: %v", p.name, err)
		return
	}
	p.w.emit(p.actor, pushed)
}

// DeleteVersion deletes an image from the package, with the tags it has.
func (p *Package) DeleteVersion(image *Image) *Package {
	return p.deleteVersion(image.Digest().String())
}

// RestoreVersion undoes DeleteVersion, within 30 days.
func (p *Package) RestoreVersion(image *Image) *Package {
	return p.restoreVersion(image.Digest().String())
}

// Downloads says how often an image has been downloaded in all, which the twin
// doesn't count. It is the harness's to say, whoever the handle acts as.
func (p *Package) Downloads(image *Image, total int64) *Package {
	return p.downloads(image.Digest().String(), total)
}
