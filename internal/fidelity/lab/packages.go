package lab

import (
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// The lab with packages is told apart from the lab, because none of these
// packages is on GitHub: the test org has had none (docs/packages.md#evidence).
// They are what a capture of the registries reads and can't make over an API, as
// visibility and grants are changed in settings only. When a capture has been
// run, tell here what the organisation held as it began, and at its times.

// packagesChapter is the packages' chapter, which no capture recorded.
const packagesChapter = "packages"

// The packages, one for each way of being read.
const (
	PackageWeb      = SandboxA + "/web"      // linked to sandbox-a, whose access it inherits; an index of two platforms
	PackageTools    = Org + "/tools"         // public
	PackageHandbook = Org + "/handbook"      // internal
	PackageVault    = Org + "/vault"         // private, linked to nothing: admin's alone
	NPMWeb          = "@" + Org + "/web"     // linked to sandbox-a, three versions
	NPMLabel        = "@" + Org + "/label"   // public
	NPMSecrets      = "@" + Org + "/secrets" // private, linked to nothing: admin's alone
)

// PackagesToken is a persona's token with the packages scopes.
func PackagesToken(login string) string { return Token(login) + "-packages" }

// PackagesPersonas is Personas for a capture of packages: admin, alpha and bravo
// send tokens that have the packages scopes too, and charlie's hasn't them.
func PackagesPersonas() map[string]string {
	m := Personas()
	m["admin"], m["alpha"], m["bravo"] = PackagesToken(Admin), PackagesToken(Alpha), PackagesToken(Bravo)
	return m
}

// NewPackagesPlan tells the lab with its packages.
func NewPackagesPlan() (*Plan, error) {
	all := sorted()
	for _, a := range packages() {
		all = append(all, tagged{a, packagesChapter})
	}
	slices.SortStableFunc(all, func(a, b tagged) int { return a.at.Compare(b.at) })
	return plan(all)
}

// packages is after every capture there is, so the rest of the lab keeps its IDs.
func packages() []act {
	at := func(minute int) time.Time { return time.Date(2026, time.December, 24, 0, minute, 0, 0, time.UTC) }
	return []act{
		{at(0), func(w *story.World) {
			scopes := map[string][]string{Admin: Scopes(Admin), Alpha: RefreshedScopes(Alpha), Bravo: RefreshedScopes(Bravo)}
			for _, login := range []string{Admin, Alpha, Bravo} {
				w.Do(login, orgdomain.TokenIssued{
					Token: PackagesToken(login), Login: login, OAuthClientID: GHClientID,
					Scopes: slices.Concat(scopes[login], []string{"delete:packages", "read:packages", "write:packages"}),
				})
			}
		}},
		{at(1), func(w *story.World) {
			web := w.Repo(SandboxA).Package("web").By(Admin)
			web.Tag("latest", web.Index(
				"1.0",
				web.Image("", story.File("bin/web", "web for amd64\n")),
				web.Image("", story.File("bin/web", "web for arm64\n"), story.Platform("linux/arm64")),
			))
			web.Image("1.1", story.File("bin/web", "web 1.1\n"))
		}},
		{at(2), func(w *story.World) {
			w.Package(PackageTools).By(Admin).Image("1.0", story.File("bin/tool", "tool\n"))
			w.Package(PackageTools).By(Admin).Public()
			w.Package(PackageHandbook).By(Admin).Image("1.0", story.File("handbook.md", "How the lab works\n"))
			w.Package(PackageHandbook).By(Admin).Internal()
			w.Package(PackageVault).By(Admin).Image("1.0", story.File("vault", "kept\n"))
		}},
		{at(3), func(w *story.World) {
			main := story.NPMField("main", "index.js")
			index := func(text string) story.NPMPart { return story.NPMFile("index.js", "module.exports = '"+text+"'\n") }
			web := w.Repo(SandboxA).NPM("web").By(Admin)
			web.Publish("1.0.0", main, index("1.0.0"))
			web.Publish("1.1.0", main, index("1.1.0"))
			web.Publish("2.0.0-rc.1", main, index("2.0.0-rc.1"), story.NPMTag("next"))
			w.NPM(NPMLabel).By(Admin).Publish("1.0.0", main, index("label")).Public()
			w.NPM(NPMSecrets).By(Admin).Publish("1.0.0", main, index("secret"))
		}},
	}
}
