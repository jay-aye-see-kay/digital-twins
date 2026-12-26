// Package npmdoc is what npm's protocol says, whoever's registry speaks it: the
// grammars of names, versions and dist-tags (grammar.go), a version's manifest and
// its dist (manifest.go, dist.go), the body of a publish, read as a stream
// (body.go), and the pieces a packument is made of (packument.go). GitHub's twin
// and npm's both stand on it (docs/npm.md#npms-documents).
//
// It holds no registry's rules, so it refuses in no registry's words: what can't be
// read is a reason, as a value, and each twin says it, or takes it. There is a type
// of reason for each thing read, so that a twin's switch has to have them all.
//
// How sure its rules are is said beside each. "npm's client" is the code of npm
// 11.19.1, whose packages are named.
package npmdoc
