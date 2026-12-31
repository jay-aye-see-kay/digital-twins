package graphql

// Regenerate with `mise run gen`. See docs/graphql-codegen.md.

//go:generate go run ./gen -in ../../../specs/github/schema.docs.graphql -out schema.graphql -stale unimplemented_gen.go
//go:generate go tool gqlgen generate --config gqlgen.yml
//go:generate go run ./gen -mark unimplemented_gen.go -server exec/exec_gen.go
