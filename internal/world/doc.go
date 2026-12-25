// Package world is the twin's curated base world: a small organisation, its
// repositories and the people around it, told with the story builder and
// committed as a JSONL seed (base.jsonl). Tests and humans talk about it by
// name ("acme/api", "the outside collaborator, dave"); docs/base-world.md says
// who is who and which token is which viewer.
//
// The seed is generated from Base, never edited by hand: run `mise run gen`
// (go generate), and TestBaseSeedIsCurrent fails when it is stale. Base tells
// the organisation first and then twenty pull requests (pulls.go). The
// boundary stories (stories.go, card 015) and the Apps that write to pull
// requests (appwriters.go, card 151) are layered on top, each in
// repositories of its own, and each has a generated seed file of its own in
// stories/ (TestStorySeedsAreCurrent): the story's own events, under a header
// that extends base.jsonl (StoryFile), which StoryJSONL and the binary join
// to the base world's.
package world

//go:generate go run ./gen .
