package rest

// Regenerate with `mise run gen`. See docs/buildkite.md, "The description" and
// "Serving an operation".

//go:generate go run ./gen -spec ../../../specs/buildkite/rest.yaml -served served.txt -routes routes_gen.go -trimmed openapi.json
//go:generate go tool ogen -clean -config ogen.yml -package oas -target oas openapi.json
