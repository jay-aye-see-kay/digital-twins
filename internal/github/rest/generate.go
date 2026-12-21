package rest

// Regenerate with `mise run gen`, which fetches the pinned descriptions first.
// See docs/rest-codegen.md.

//go:generate go run ./gen -specs ../../../specs/github -ops operations.txt -spec openapi.json -routes routes_gen.go -fields fields.txt -omitted omitted_gen.go -overlay overlay.txt
//go:generate go tool ogen -clean -config ogen.yml -package oas -target oas openapi.json
//go:generate go run ./gen/sortmaps oas/oas_json_gen.go
