package spec_test

import "maps"

// What the pages say that isn't in the evidence and that no copy of the pages is here to
// be read for: their licences don't let them be copied (docs/npm.md, "The description"). So
// this is our reading twice, and catches a slip, not a misreading.

// limit is what a parameter is if it isn't said, and the most it may be.
type limit struct{ standard, most any }

func limits() map[string]limit {
	return map[string]limit{
		"size": {20, 250}, // R3
	}
}

// parameterTypes are the types of the parameters of a query.
func parameterTypes() map[string]string {
	return map[string]string{
		"authId":      "string",
		"format":      "string",
		"from":        "integer",
		"key":         "string",
		"limit":       "integer",
		"maintenance": "number",
		"offset":      "integer",
		"package":     "string",
		"popularity":  "number",
		"quality":     "number",
		"size":        "integer",
		"text":        "string",
		"write":       "boolean",
	}
}

// types are the types of the members whose value wasn't seen: those that the evidence
// leaves out, and those that no package that was asked for has.
func types() map[string]string {
	out := map[string]string{ // of people, by the client or R6
		"Human.url":          "string",
		"LoggedIn.id":        "string",
		"LoggedIn.ok":        "boolean",
		"LoggedIn.rev":       "string",
		"LoggedIn.token":     "string",
		"Login._id":          "string",
		"Login.date":         "Time",
		"Login.email":        "string",
		"Login.name":         "string",
		"Login.password":     "string",
		"Login.roles":        "[]string",
		"Login.type":         "string",
		"LoginDone.token":    "string",
		"LoginURLs.doneUrl":  "string",
		"LoginURLs.loginUrl": "string",
		"NoSuccess.error":    "string",
		"NoSuccess.success":  "boolean",
		"TagsUpdated.ok":     "string",
		"User.email":         "string",
		"User.name":          "string",
		"Whoami.username":    "string",
	}
	maps.Copy(out, packageTypes())
	return out
}

// packageTypes are those of a package's and of its downloads.
func packageTypes() map[string]string {
	return map[string]string{
		"AbbreviatedVersion.acceptDependencies":   "Ranges",
		"AbbreviatedVersion.bin":                  "Bin",
		"AbbreviatedVersion.bundleDependencies":   "Bundled",
		"AbbreviatedVersion.cpu":                  "[]string",
		"AbbreviatedVersion.dependencies":         "Ranges",
		"AbbreviatedVersion.deprecated":           "string",
		"AbbreviatedVersion.devDependencies":      "Ranges",
		"AbbreviatedVersion.funding":              "Funding",
		"AbbreviatedVersion.hasInstallScript":     "boolean",
		"AbbreviatedVersion.optionalDependencies": "Ranges",
		"AbbreviatedVersion.os":                   "[]string",
		"AbbreviatedVersion.peerDependencies":     "Ranges",
		"AbbreviatedVersion.peerDependenciesMeta": "map of any object",
		"Manifest._shasum":                        "string",
		"Manifest.acceptDependencies":             "Ranges",
		"Manifest.bugs":                           "Bugs",
		"Manifest.bundleDependencies":             "Bundled",
		"Manifest.cpu":                            "[]string",
		"Manifest.dependencies":                   "Ranges",
		"Manifest.description":                    "string",
		"Manifest.devDependencies":                "Ranges",
		"Manifest.funding":                        "Funding",
		"Manifest.gitHead":                        "string",
		"Manifest.homepage":                       "string",
		"Manifest.keywords":                       "[]string",
		"Manifest.main":                           "string",
		"Manifest.optionalDependencies":           "Ranges",
		"Manifest.os":                             "[]string",
		"Manifest.peerDependencies":               "Ranges",
		"Manifest.peerDependenciesMeta":           "map of any object",
		"Manifest.readme":                         "string",
		"Manifest.repository":                     "Repository",
		"Manifest.scripts":                        "map of string",
		"Packument.bugs":                          "Bugs",
		"Packument.description":                   "string",
		"Packument.homepage":                      "string",
		"Packument.keywords":                      "[]string",
		"Packument.readme":                        "string",
		"Packument.repository":                    "Repository",
		"Packument.users":                         "map of boolean",
		"Times.unpublished":                       "Unpublished",
		"TotalByDay.downloads":                    "[]DayCount",
		"TotalByDay.end":                          "Day",
		"TotalByDay.start":                        "Day",
		"Unpublished.time":                        "Time",
	}
}

// unseenValues are, of the members with a list of values, those that weren't seen.
func unseenValues() map[string][]string {
	return map[string][]string{
		"Login.type":                                  {"user"},                                            // C, npm-profile
		"TokenRequest.orgs_permission":                {"no-access", "read-write"},                         // C, the configuration of npm token create
		"TokenRequest.packages_and_scopes_permission": {"no-access", "read-only", "read-write-stage-only"}, // likewise. npm 11.19.1 doesn't know the last
		"TrustedPublisher.id":                         {"gitlab", "circleci"},                              // A, the types of a trusted publisher
	}
}

// requires are what the schemas that were never seen require: what npm's client always
// sends, or can't do without.
func requires() map[string][]string {
	return map[string][]string{
		"LoggedIn":    {"id", "ok", "rev", "token"},
		"Login":       {"_id", "date", "name", "password", "roles", "type"},
		"LoginDone":   {"token"},
		"LoginURLs":   {"doneUrl", "loginUrl"},
		"NoSuccess":   {"error", "success"},
		"TagsUpdated": {"ok"},
		"TotalByDay":  {"downloads", "end", "start"},
		"Unpublished": {"time"},
		"User":        {"email", "name"},
		"Whoami":      {"username"},
	}
}

// listed are the members that R2 lists (package-metadata.md): of the abbreviated form's
// top and of its versions, of the full form's top, and of a version there, which has
// "all of the fields in the abbreviated document, except hasInstallScript, plus the fields
// listed above as hosted" and five of its own.
func listed() map[string][]string {
	hoisted := []string{"author", "bugs", "contributors", "description", "homepage", "keywords", "license", "maintainers", "readme", "readmeFilename", "repository"}
	install := []string{
		"name", "version", "deprecated", "dependencies", "acceptDependencies", "optionalDependencies", "devDependencies", "bundleDependencies",
		"peerDependencies", "peerDependenciesMeta", "bin", "directories", "dist", "engines", "_hasShrinkwrap", "funding", "cpu", "os",
	}
	return map[string][]string{
		"Abbreviated":        {"name", "modified", "dist-tags", "versions"},
		"AbbreviatedVersion": append([]string{"hasInstallScript"}, install...),
		"Packument":          append([]string{"_attachments", "_id", "_rev", "dist-tags", "name", "time", "users", "versions"}, hoisted...),
		"Manifest":           append(append([]string{"_id", "_nodeVersion", "_npmUser", "_npmVersion", "main"}, install...), hoisted...),
		"Dist":               {"tarball", "shasum", "integrity", "fileCount", "unpackedSize", "npm-signature"},
		"Human":              {"name", "email", "url"},
	}
}

// asked is every endpoint that npm's client asks for, read in its source: npm 12.2.3 (C)
// and the pinned 11.19.1, by path, with where the request is made. The paths that begin
// with /-/ are held against the pinned npm's own source by TestTheClientsSource.
func asked() map[string]string {
	return map[string]string{
		"/{}":                          "GET pacote registry.js; PUT libnpmpublish publish.js, deprecate.js, star.js",
		"/{}/-/{}":                     "GET pacote remote.js",
		"/{}/-rev/{}":                  "PUT owner.js, libnpmpublish unpublish.js; DELETE unpublish.js",
		"/{}/-/{}/-rev/{}":             "DELETE libnpmpublish unpublish.js",
		"/-/_view/starredByUser":       "GET stars.js, not in 12",
		"/-/npm/v1/attestations/{}@{}": "GET pacote registry.js, at the address in dist.attestations",
		"/-/npm/v1/keys":               "GET verify-signatures.js",
		"/-/npm/v1/oidc/token/exchange/package/{}": "POST oidc.js",
		"/-/npm/v1/security/advisories/bulk":       "POST arborist audit-report.js",
		"/-/npm/v1/tokens":                         "GET token.js; POST token.js",
		"/-/npm/v1/tokens/token/{}":                "DELETE token.js",
		"/-/npm/v1/user":                           "GET npm-profile; POST npm-profile",
		"/-/org/{}/package":                        "GET libnpmaccess",
		"/-/org/{}/team":                           "GET libnpmteam; PUT libnpmteam",
		"/-/org/{}/user":                           "GET libnpmorg; PUT libnpmorg; DELETE libnpmorg",
		"/-/package/{}/access":                     "POST libnpmaccess",
		"/-/package/{}/collaborators":              "GET libnpmaccess",
		"/-/package/{}/dist-tags":                  "GET dist-tag.js",
		"/-/package/{}/dist-tags/{}":               "PUT dist-tag.js; DELETE dist-tag.js",
		"/-/package/{}/trust":                      "GET trust/list.js; POST trust-cmd.js",
		"/-/package/{}/trust/{}":                   "DELETE trust/revoke.js",
		"/-/package/{}/visibility":                 "GET libnpmaccess, libnpmpublish",
		"/-/ping":                                  "GET ping.js",
		"/-/stage":                                 "GET stage/list.js",
		"/-/stage/package/{}":                      "POST libnpmpublish",
		"/-/stage/{}":                              "GET stage/view.js; DELETE stage/reject.js",
		"/-/stage/{}/approve":                      "POST stage/approve.js",
		"/-/stage/{}/tarball":                      "GET stage/download.js",
		"/-/team/{}/{}":                            "DELETE libnpmteam",
		"/-/team/{}/{}/package":                    "GET libnpmaccess; PUT libnpmaccess; DELETE libnpmaccess",
		"/-/team/{}/{}/user":                       "GET libnpmteam; PUT libnpmteam; DELETE libnpmteam",
		"/-/user/org.couchdb.user:{}":              "GET owner.js, npm-profile; PUT npm-profile",
		"/-/user/org.couchdb.user:{}/-rev/{}":      "PUT npm-profile",
		"/-/user/token/{}":                         "DELETE logout.js",
		"/-/user/{}/package":                       "GET libnpmaccess",
		"/-/v1/done":                               "GET npm-profile, at the address in the answer to a login",
		"/-/v1/login":                              "POST npm-profile",
		"/-/v1/search":                             "GET libnpmsearch",
		"/-/whoami":                                "GET get-identity.js",
	}
}

// documented is every endpoint that the pages have, and neither npm's description nor its
// client: of the registry (R2, R3), of the downloads API (R1), and of webhooks (R5).
func documented() []string {
	return []string{
		"GET registry.npmjs.org/",
		"GET registry.npmjs.org/{}/{}",
		"GET registry.npmjs.org/-/npm/v1/hooks",
		"POST registry.npmjs.org/-/npm/v1/hooks/hook",
		"GET registry.npmjs.org/-/npm/v1/hooks/hook/{}",
		"PUT registry.npmjs.org/-/npm/v1/hooks/hook/{}",
		"DELETE registry.npmjs.org/-/npm/v1/hooks/hook/{}",
		"GET api.npmjs.org/downloads/point/{}",
		"GET api.npmjs.org/downloads/point/{}/{}",
		"GET api.npmjs.org/downloads/range/{}",
		"GET api.npmjs.org/downloads/range/{}/{}",
		"GET api.npmjs.org/versions/{}/{}",
	}
}

// documentedParameters are parameters that no request has here.
func documentedParameters() []string {
	return []string{"listHooks package", "listHooks limit", "listHooks offset", "loginDone authId", "getsearch text", "getsearch from", "getsearch size"}
}

// leftOut is what x-left-out has, by its beginning.
func leftOut() []string {
	return []string{"GET /-/all", "GET /-/", "GET https://replicate.npmjs.com/_changes", "GET https://nodejs.org/dist/index.json", "Sigstore's hosts", "A CI provider's address"}
}

// unseenAnswers are the answers that a source has and the evidence hasn't.
func unseenAnswers() map[string]string {
	return map[string]string{
		"getDownloadsByDay 200":        "application/json TotalByDay",
		"getOrgPackages 404":           "application/json Error",
		"getPackageCollaborators 404":  "application/json Error",
		"getPackageVisibility 404":     "application/json Error",
		"getUserPackages 404":          "application/json Error",
		"publish 400":                  "application/json Error|NoSuccess",
		"publish 402":                  "application/json Error",
		"publish 403":                  "application/json Error",
		"publish 404":                  "application/json Error",
		"publish 413":                  "application/json Error",
		"publish 422":                  "application/json Error",
		"setDistTag 201":               "application/json TagsUpdated",
		"setDistTag 400":               "application/json Error",
		"setDistTag 401":               "application/json Error",
		"setDistTag 403":               "application/json Error",
		"setDistTag 404":               "application/json string",
		"deleteDistTag 201":            "application/json TagsUpdated",
		"deleteDistTag 400":            "application/json Error",
		"deleteDistTag 401":            "application/json Error",
		"deleteDistTag 403":            "application/json Error",
		"deleteDistTag 404":            "application/json string",
		"getUser 200":                  "application/json User",
		"login 200":                    "application/json LoginURLs",
		"loginAsUser 201":              "application/json LoggedIn",
		"loginAsUser 401":              "application/json NotOK",
		"loginDone 200":                "application/json LoginDone",
		"whoami 200":                   "application/json Whoami",
		"loginDone 202 Retry-After":    "integer",
		"getDownloads 400":             "application/json Error",
		"getDownloadsByDay 400":        "application/json Error",
		"getPackageDownloadsByDay 404": "application/json Error",
	}
}

// unseenBodies are what is sent, where TestNPMSends has no command for it.
func unseenBodies() map[string]string {
	return map[string]string{
		"login":            "application/json object",
		"loginAsUser":      "application/json Login",
		"loginAsUserAgain": "application/json Login",
	}
}

// unions are the components with no members of their own, and a member of either of two types.
func unions() map[string]string {
	return map[string]string{
		"SearchResult.dependents": "integer|string", // a number in 76 of 250, all left out of O056
		"AccessByName":            "map of string",
		"Bin":                     "map of string|string",
		"Bugs":                    "map of string|string",
		"Bundled":                 "[]string|boolean",
		"Day":                     "string",
		"Funding":                 "map of string|string|[]string|map of string",
		"KeyID":                   "string",
		"License":                 "string|any object|[]any object",
		"Person":                  "Human|string",
		"PointByPackage":          "map of Point",
		"RangeByPackage":          "map of Range",
		"Ranges":                  "map of string",
		"Repository":              "map of string|string",
		"Time":                    "string",
		"Version":                 "string",
	}
}

// nulls are where null may be.
func nulls() []string {
	return []string{"Key.expires", "PointByPackage", "Publish.access", "RangeByPackage"}
}

// opens are the components that may have any other member.
func opens() []string { return []string{"Manifest", "SentManifest", "User"} }

// forms are where a text has to be of a form.
func forms() []string {
	return []string{
		"AttestationsLink.url",
		"Day",
		"Dist.integrity",
		"Dist.shasum",
		"Dist.tarball",
		"KeyID",
		"Manifest._id",
		"Packument._rev",
		"SearchResult.dependents",
		"SentDist.integrity",
		"SentDist.shasum",
		"Time",
		"TrustedPublisher.oidcConfigId",
		"Version",
		"getDownloads's period",
		"getDownloadsByDay's period",
		"getPackageDownloads's period",
		"getPackageDownloadsByDay's period",
		"getVersion 404",
	}
}
