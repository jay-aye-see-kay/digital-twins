# GraphQL pull request extras

Left `NOT_IMPLEMENTED` or different by card 018 and those after it ([GraphQL pull requests](../../docs/graphql-pull-requests.md#not-implemented)):

- A cursor error when `pageInfo` is selected, on the organisation domain's connections and wherever `cursorError` answers. The pull request domain's `serve` puts the error on `pageInfo` as GitHub does (captured: issues-graphql 140); the others fail the connection at its own path, and whether GitHub decodes their cursors lazily too wasn't captured.
- `node(id:)` of a blob, a tree and a tag (`B_`, `TR_`, `TA_`): not found, though `Repository.object` serves them.
