// Package pkgtest makes what the package tests publish: images, pkgimage's, of any
// bytes as layers, documents no client would send, and npm packages (pkgnpm).
package pkgtest

import (
	"bytes"
	"encoding/base64"
	"strconv"

	v1 "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgimage"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgnpm"
)

// Image is the push of an image with the labels and layers.
func Image(name, tag string, labels map[string]string, layers ...[]byte) pkgdomain.ContainerManifestPushed {
	return must(pkgimage.Image{Platform: v1.Platform{Architecture: "amd64", OS: "linux"}, Labels: labels, Layers: layers}.Push(name, tag))
}

// Index is the push of an index of images pushed before it.
func Index(name, tag string, annotations map[string]string, images ...pkgdomain.ContainerManifestPushed) pkgdomain.ContainerManifestPushed {
	manifests := make([]v1.Descriptor, 0, len(images))
	for _, p := range images {
		manifests = append(manifests, Descriptor(p.MediaType, p.Manifest))
	}
	return must(pkgimage.Index(name, tag, annotations, manifests...))
}

// Push is the push of any document as a manifest, with the blobs given.
func Push(name, tag, mediaType string, manifest any, blobs ...blob.Ref) pkgdomain.ContainerManifestPushed {
	return must(pkgimage.Push(name, tag, mediaType, manifest, blobs...))
}

// Descriptor is how a manifest names a blob.
func Descriptor(mediaType string, r blob.Ref) v1.Descriptor {
	return pkgimage.Descriptor(mediaType, r)
}

// Large is a layer too large for its event, of the byte given.
func Large(b byte) []byte { return bytes.Repeat([]byte{b}, blob.InlineMax+1) }

func must(p pkgdomain.ContainerManifestPushed, err error) pkgdomain.ContainerManifestPushed {
	if err != nil {
		panic(err) // the tests' own values
	}
	return p
}

// NPM is the publish of a version of an npm package, "@acme/web", whose
// package.json has the repository's address, "" for none, and the file.
func NPM(name, version, repository, file string, tags ...string) pkgdomain.NPMVersionPublished {
	p := pkgnpm.Package{Name: name, Version: version, Files: []pkgnpm.File{{Path: "index.js", Content: file}}}
	if repository != "" {
		p.Fields = append(p.Fields, pkgnpm.Field{Key: "repository", Value: repository})
	}
	published, err := p.Publish(tags...)
	if err != nil {
		panic(err) // the tests' own values
	}
	return published
}

// NPMBody is a publish as npm's client sends it, under the tag latest.
func NPMBody(p pkgdomain.NPMVersionPublished) string {
	name, manifest := p.Package, string(p.Manifest)
	data := base64.StdEncoding.EncodeToString(p.Tarball.Data)
	return `{"_id":"` + name + `","name":"` + name + `","dist-tags":{"latest":"` + p.Version + `"},"versions":{"` + p.Version + `":` + manifest + `},"access":null,` +
		`"_attachments":{"` + name + `-` + p.Version + `.tgz":{"content_type":"application/octet-stream","data":"` + data + `","length":` + strconv.FormatInt(p.Tarball.Size, 10) + `}}}`
}
