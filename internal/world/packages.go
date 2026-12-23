package world

import (
	"time"

	v1 "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// The packages story (cards 204, 205 and 212): container packages of an
// organisation and of a user, one for each way of being read, and npm packages of
// the organisation (docs/base-world.md#packages).
const (
	StoryPackages = "packages"

	RepoDepot = Org + "/depot" // private

	PackageServer = RepoDepot + "/server" // linked to acme/depot, with tags that moved
	PackageSigner = Org + "/signer"       // linked to nothing
	PackageCLI    = Org + "/cli"          // an index of two platforms, linked to nothing
	PackageShell  = Frank + "/shell"      // a user's own, linked to nothing

	PackageHandbook = Org + "/handbook" // linked to nothing, and internal

	NPMLabel  = "@" + Org + "/label"  // linked to nothing, and public
	NPMPallet = "@" + Org + "/pallet" // linked to acme/depot, and depends on the label
)

func tellPackages(w *story.World) {
	w.At(time.Date(2025, time.December, 15, 9, 0, 0, 0, time.UTC))
	depot := acmeRepo(w, "depot", "What acme ships as images", orgdomain.Private)

	w.Wait(time.Hour)
	server := depot.Package("server").By(Owner)
	base := story.File("etc/os-release", "NAME=depot\n") // the layer its images share
	about := story.Label(v1.AnnotationDescription, "The depot's server")
	licence := story.Label(v1.AnnotationLicenses, "MIT")
	first := server.Image("1.0", base, story.File("srv/server", "server 1.0\n"), about, licence)
	server.Tag("latest", first)
	server.Image("nightly", base, story.File("srv/server", "server 1.1, the first night\n"), about, licence)
	w.Wait(24 * time.Hour)
	second := server.Image("1.1", base, story.File("srv/server", "server 1.1\n"), about, licence)
	server.Tag("latest", second)  // from 1.0, which has its own tag still
	server.Tag("nightly", second) // from a version that is left with none

	w.Wait(time.Hour)
	w.Package(PackageSigner).By(Owner).Image("1.0", story.File("bin/sign", "sign\n"))

	w.Wait(time.Hour)
	cli := w.Package(PackageCLI).By(Owner)
	cli.Tag("latest", cli.Index(
		"1.0",
		cli.Image("", story.File("bin/acme", "acme for amd64\n")),
		cli.Image("", story.File("bin/acme", "acme for arm64\n"), story.Platform("linux/arm64")),
	))

	w.Wait(time.Hour)
	w.Package(PackageShell).By(Frank).Image("latest", story.File("root/.profile", "export EDITOR=vi\n"))

	// Who may read them, told last. acme/depot/server needs nothing said: it was
	// linked as it was first published, so it inherits acme/depot's access.
	w.Wait(time.Hour)
	cli.Public()
	w.Package(PackageSigner).By(Owner).Grant(Dana, pkgdomain.RoleRead)
	handbook := w.Package(PackageHandbook).By(Owner)
	handbook.Image("1.0", story.File("handbook.md", "How acme works\n"))
	handbook.Internal()

	// npm packages, told last, so that what is above keeps its IDs.
	w.Wait(time.Hour)
	mit, module := story.NPMField("license", "MIT"), story.NPMField("main", "index.js")
	label := w.NPM(NPMLabel).By(Owner)
	prints := func(version string) story.NPMPart {
		return story.NPMFile("bin.js", "#!/usr/bin/env node\nconsole.log(require('./index.js')('"+version+"'))\n")
	}
	purpose, bin := story.NPMField("description", "Labels for what acme ships"), story.NPMField("bin", map[string]string{"label": "bin.js"})
	index := story.NPMFile("index.js", "module.exports = (name) => `[${name}]`\n")
	label.Publish("1.0.0", purpose, mit, module, bin, index, prints("1.0.0"))
	label.Publish("1.1.0", purpose, mit, module, bin, index, prints("1.1.0"))
	label.Publish("2.0.0-beta.1", purpose, mit, module, bin, index, prints("2.0.0-beta.1"), story.NPMTag("next"))
	label.Tag("stable", "1.0.0")
	label.Public()
	depot.NPM("pallet").By(Owner).Publish(
		"0.1.0",
		story.NPMField("description", "Stacks of labels"), mit, module,
		story.NPMField("dependencies", map[string]string{NPMLabel: "^1.0.0"}),
		story.NPMFile("index.js", "const label = require('"+NPMLabel+"')\nmodule.exports = (names) => names.map(label).join('\\n')\n"),
	)
}
