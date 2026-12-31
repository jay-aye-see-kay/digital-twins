// Package world is the twin's curated base world: a small organisation, its
// repositories and the people around it, told with the story builder. github-twin starts with it
// for --example-world, and tests and humans talk about it by
// name ("acme/api", "the outside collaborator, dave"); docs/base-world.md says
// who is who and which token is which viewer.
//
// Base tells the organisation first and then twenty pull requests (pulls.go). The
// boundary stories (stories.go, card 015) and the Apps that write to pull
// requests (appwriters.go, card 151) are layered on top, each in
// repositories of its own.
package world
