# GraphQL codegen

> How the twin's GraphQL API is generated from GitHub's public schema: gqlgen on the whole schema, a field gate that answers "not implemented" for everything not listed, and why.

## Decision

- **gqlgen on GitHub's whole schema.** The twin serves exactly GitHub's schema: every type, field, argument, enum, interface and union, and the same introspection. A query that's valid against GitHub is valid against the twin, and one that isn't fails validation the same way, in GitHub's words (see [validation errors](#validation-errors)). One patch is needed (below).
- **A field gate decides what's served.** `internal/github/graphql/fields.txt` lists the implemented fields as schema coordinates (`Organization.login`). gqlgen runs field middleware for every field it resolves, including fields read straight from a model struct, so the gate (`gate.go`) answers `NOT_IMPLEMENTED` for every field not listed, before a resolver or struct field is read. An unimplemented field can't come back as a zero value, an empty list or a default.
- **Generated "unimplemented" resolvers as a backstop.** gqlgen asks for resolvers only for the fields of `Query` and `Mutation` (316 of them), and for the fields `gqlgen.yml` marks `resolver: true`. They're generated from `unimplemented.gotpl` as `Unimplemented`, `UnimplementedQuery` and `UnimplementedMutation`, which answer "not implemented" too. Real resolvers embed them and override what they implement, like ogen's `UnimplementedHandler` or gRPC's `Unimplemented…Server`. They're never hand-edited, so a schema refresh regenerates them.
- **Everything generated is committed**, so a clone builds and `go install` works without fetching specs.

```mermaid
flowchart LR
  req[POST /graphql] --> v{Valid against GitHub's schema?}
  v -- no --> ve[200, errors, no data]
  v -- yes --> f[Each field] --> g{In fields.txt?}
  g -- no --> ni[null + NOT_IMPLEMENTED error]
  g -- yes --> r[Resolver or model field]
  r --> u[Unimplemented backstop until written]
```

## Evidence

Measured 2026-11-29 on the pinned schema (76,600 lines: 1,051 object types, 50 interfaces, 48 unions, 273 enums, 432 input types, 332 mutations), gqlgen v0.17.98, Go 1.27.4, on an Apple Silicon laptop.

|  | Whole schema, gqlgen defaults (chosen) | Whole schema, a resolver forced on every field | Trimmed to the organisation domain |
| --- | --- | --- | --- |
| Generates as published | No: one patch (`Query implements Node`) | same | same |
| Generated Go | 545k lines, 21 MB (exec 491k, models 52k, resolvers 1.3k), about 1.35 MB gzipped | 547k lines, plus 6,688 resolver stubs | 24k lines |
| Generation | 43 s, 4.6 GB peak; skipped when nothing changed ([inputs](#inputs)) | finished, then gqlgen's closing compile ran away (next row) | 4 s |
| Build of the generated package | 26 s alone, 38 s with the package's tests, 4.9 GB peak; 35 s cold | not finished: stopped after 33 CPU-minutes at 16.5 GB | 3 s |
| Lint after a regeneration | 37 s (generated packages left out; 268 s with them) | n/a | n/a |
| Binary (with the REST API) | 10 MB; 7 MB heap after `New` | n/a | n/a |
| Out-of-domain fields | `NOT_IMPLEMENTED` | `NOT_IMPLEMENTED` | validation error: the field doesn't exist |

What it means day to day: editing hand-written code costs nothing extra (tests and lint in a second or two, as the generated packages are cached). Regenerating (a schema refresh, or a change to `gqlgen.yml`, such as marking a field `resolver: true`) costs about 45 s to generate, 40 s to rebuild and 40 s to lint, and needs about 5 GB of memory. The cost is in gqlgen's execution code, which grows with the schema, not with what's implemented.

Forcing a resolver onto every field is the obvious way to stop gqlgen reading unimplemented fields from structs. The generated code is barely bigger, but the compiler can't cope, probably because every object's marshaller becomes hundreds of concurrent resolver closures (not investigated further). The gate gets the same guarantee without that.

`mise run check` and `verify` leave `exec` and `model` out of the packages they lint. Lint ignores issues in generated code anyway, but it still analyses it, which is most of the 268 s.

## The patch

GitHub declares `type Query implements Node`. gqlgen can't use the root query type as an implementation of an interface: the generated `Node` marshaller calls the root marshaller with an object it doesn't take, and binding `Query` to a hand-written type that implements `Node` fails the same way. `gen` drops `implements Node` from `Query`, and fails if that line no longer appears exactly once, so a schema refresh can't drift past it silently.

The visible difference: introspection doesn't list `Node` among `Query`'s interfaces, and `... on Node` inside `relay` doesn't match. `Query.id` is still there. No consumer is known to rely on this.

## The edits of the server

`gen` also edits what gqlgen wrote (`serverPatches`), and fails if a line that it edits isn't there exactly once.

- **The schema is parsed when it is first asked for**, and not as every program and test with the package starts: 1.6 MB of text takes some 25 ms, and 10 MB of heap.
- **Fields are resolved in order, with no goroutines** (`ordered`): package [`inorder`](../internal/github/graphql/inorder/inorder.go) comes in the place of gqlgen's calls, and does what they do of a null, an error or a panic (`TestAnswersAsGqlgen`). gqlgen has a goroutine for each field of a selection that a resolver answers and for each item of a list, which [only waited for each other](#running-one-field-at-a-time) and took a tenth to a quarter of a query's time. If an upgrade of gqlgen changes those calls, `gen` fails. The twin answers the same without this edit, so it may go.
- **`@defer` goes from it** ([why](#rules-that-differ-from-the-spec)).

## Not implemented

```json
{
  "data": { "organization": null },
  "errors": [
    {
      "type": "NOT_IMPLEMENTED",
      "path": ["organization"],
      "locations": [{ "line": 1, "column": 3 }],
      "message": "not implemented: Query.organization"
    }
  ]
}
```

- It's shaped like GitHub's own execution errors. GitHub's `NOT_FOUND` (observed 2026-11-29) is `{"type", "path", "locations", "message"}` with HTTP 200, and `type` is a top-level key, not an extension. `NOT_IMPLEMENTED` is a `type` GitHub never sends, so a consumer can't mistake it for GitHub. The message names the field by its schema coordinate.
- The field is `null` and GraphQL's usual rules follow: when the field is non-null (`login: String!`, `viewer: User!`), the `null` moves up to the nearest nullable parent, so `{ viewer { login } }` gives `"data": null`. That's correct GraphQL, and it's what GitHub does for its own errors on non-null fields, but it means one unimplemented non-null field blanks its whole parent. Implement the non-null fields of a type together.
- gqlgen puts custom keys in `extensions`. The twin's POST transport (`graphql.go`) moves an error's `type` to the top level, with GitHub's key order. Later GitHub errors (`NOT_FOUND`, `FORBIDDEN`) use the same route: set `extensions["type"]`.

## Validation errors

A request that shouldn't run gets GitHub's answer, not gqlgen's. GitHub runs graphql-ruby and gqlgen runs gqlparser: they agree on what is valid, since both follow the spec on the same schema, but not on how they say it. So the POST transport checks a request itself first, in GitHub's order, and hands gqlgen only one it accepts (`request.go`, `parse_errors.go`, `validate.go`, `validate_merge.go`, `validate_values.go`):

```mermaid
flowchart LR
  b[Body] -- not JSON / not an object --> r400[400, REST-shaped]
  b -- no query, bad variables --> be[200, message only]
  b --> p[Parse] -- error --> pe[200, message and locations]
  p --> o[Choose the operation] -- unknown or ambiguous --> be
  o --> v[Validate the whole document] -- errors --> ve[200, every error, no data]
  v --> c[Coerce the operation's variables] -- errors --> ce[200, value and problems]
  c --> g[gqlgen: parse, validate, run]
```

- **The body.** Not JSON is a 400 "Problems parsing JSON", and JSON that isn't an object a 400 "Body should be a JSON object", both `{"message", "documentation_url": "https://docs.github.com/graphql", "status": "400"}`. A missing, empty or non-string `query` is "A query attribute must be specified and must be a string."; `variables` that don't parse "Failed to parse variables". These errors have only a `message`.
- **Parse errors** have a `message` in graphql-ruby's words, with the location in it, and `locations`: "Expected NAME, actual: (none) (\"\") at [1, 31]"; at the start of a definition, "Expected one of SCHEMA, SCALAR, TYPE, ENUM, INPUT, UNION, INTERFACE, actual: RCURLY (\"}\") at [1, 34]". At the end of the document the location is the last token's.
- **The operation** is chosen before validating: "No operation named \"Nope\"", or "An operation name is required" when there are two names and none was given. Operations are told apart by name, so two of one name pass here and fail validation.
- **Static validation** covers the whole document and reports every error, in the order graphql-ruby's one pass finds them, with no `data`. Each has a `path` from its operation (`"query Name"`, `"query"` when anonymous) or fragment (`"fragment F"`) through fields (by alias), `"... on T"`, `"... F"` and arguments, or `[]` for a rule about the document; `extensions` with a camelCase `code` and the rule's fields; and `locations` where graphql-ruby puts them (a fragment's `...`, a directive's `@`, the field for its bad literal or missing argument, the argument for a variable mismatch, the operation for an unused variable).
- **Variables** of the chosen operation are coerced last. Each bad one is "Variable $org of type String! was provided invalid value" at its definition, with no `path`, and `extensions` `{value, problems: [{path, explanation}]}`.
- **gqlgen still validates** after, as a backstop, with gqlparser's rules less the ones [stricter than GitHub](#rules-that-differ-from-the-spec) (`backstopRules`): anything it refuses that the twin let through comes back in gqlgen's words with `extensions.code: GRAPHQL_VALIDATION_FAILED`, which GitHub never sends, so a gap shows rather than passing as GitHub's.

| Rule | `code` and fields | Message | Evidence |
| --- | --- | --- | --- |
| Unknown field | `undefinedField`: `typeName`, `fieldName` | Field 'nope' doesn't exist on type 'User' | captured |
| Unknown argument (field, directive, input object field) | `argumentNotAccepted`: `name`, `typeName` (`Field`, `Directive`, `InputObject`), `argumentName` | Field 'repositories' doesn't accept argument 'nope' | captured (field, input object) |
| Missing argument | `missingRequiredArguments`: `className`, `name`, `arguments` | Field 'organization' is missing required arguments: login | captured (field, directive) |
| Bad literal | `argumentLiteralsIncompatible`: `typeName`, `argumentName` | Argument 'first' on Field 'repositories' has an invalid value ("ten"). Expected type 'Int'. | captured; only when nothing inside the value is already an error |
| Missing input object field | `missingRequiredInputObjectAttribute`: `argumentName`, `argumentType`, `inputObjectType` | Argument 'direction' on InputObject 'RepositoryOrder' is required. Expected type OrderDirection! | captured |
| Selections on a leaf, none on an object | `selectionMismatch`: `nodeName`, `typeName` | Selections can't be made on scalars (field 'login' returns String but has selections ["x"]) | captured |
| Unknown fragment type | `undefinedType`: `typeName` | No such type Nope, so it can't be a fragment condition | captured |
| Impossible spread | `cannotSpreadFragment`: `typeName`, `fragmentName` (`unknown` when inline), `parentName` | Fragment on Organization can't be spread inside User | captured inline; named believed |
| Unknown or unused fragment | `useAndDefineFragment`: `fragmentName` | Fragment Nope was used, but not defined | captured |
| Fragment cycle | `infiniteLoop`: `fragmentName`, one per fragment in it | Fragment A contains an infinite loop | captured |
| Undeclared or unused variable | `variableNotDefined`, `variableNotUsed`: `variableName` | Variable $org is used by UndefVar but not declared | captured; "anonymous query" believed |
| Variable in the wrong place | `variableMismatch`: `variableName`, `typeName`, `argumentName`, `errorMessage` | Type mismatch on variable $n and argument first (String / Int) | captured (type, nullability, list dimension); a `= null` default leaves the variable nullable (the spec); in a fragment, checked once against the operation before the fragment in the document, at the argument in the fragment (captured) |
| Duplicate operation name | `uniquelyNamedOperations`: `operationName` | Operation name "Dup" must be unique | captured |
| Field conflict | `fieldConflict`: `fieldName`, `conflicts` | Field 'x' has a field conflict: login or id? | captured; argument and return-type conflicts believed, and checked only under one parent ([below](#rules-that-differ-from-the-spec)); a conflict inside a fragment reported once, at its definition, not again at each spread (believed) |
| Unknown directive | `undefinedDirective`: `directiveName` | Directive @nope is not defined | captured |
| Subscription | `missingSubscriptionConfiguration` | Schema is not configured for subscriptions | captured; nothing under it is validated |
| Fragment on a leaf, bad variable type, misplaced or repeated directive, duplicate argument, variable or fragment name | `fragmentOnNonCompositeType`, `variableRequiresValidType`, `directiveCannotBeApplied`, `directiveNotUniqueForLocation`, `argumentNotUnique`, `variableNotUnique`, `fragmentNotUnique` | graphql-ruby's | believed |

Captured means `captures/20261202T041348Z-validation` (or `20261129T034940Z-reads` 056 to 061), replayed with no divergence by the [fidelity replay](fidelity.md) and checked exactly by `TestValidationCaptureExactly`; believed means from graphql-ruby's rules and pinned by `TestValidationBelieved`. Also believed: a blank `query` is no query; `variables` given as a string are parsed as JSON; GitHub's own scalars (`DateTime`, `URI`, ...) take any scalar; the order of errors of different rules beyond the pairs captured.

### Rules that differ from the spec

GitHub runs every query gh sends, so a rule that refuses one of them is stricter than GitHub's. `scripts/gh-queries.sh` runs gh's read commands (`pr view`, `pr list`, `pr status`, `pr checks`, `pr diff`, `repo view`, `repo list`, `repo clone`, `auth status`, each `--json` field alone and all together) against a twin through `GH_DEBUG=api`, and keeps each distinct query in `internal/github/graphql/testdata/gh-queries.json` (243 from gh 2.105.0). `TestValidationAcceptsGhQueries` runs them all against the base world: each runs, failing only with "not implemented". `TestBackstopRulesStricterThanGitHub` runs them through each of gqlparser's default rules and pins which refuse any.

One does: **OverlappingFieldsCanBeMerged**. The spec's `SameResponseShape` compares return types even when the parents are different object types, so it refuses gh's `PullRequestByNumber` (`...on User{name}` is `String`, `...on Team{name}` is `String!`), which `gh pr view` sends whenever it reads `reviewRequests`, the default view included. The twin's own rule (`validate_merge.go`) leaves out the comparison under two object types, all the way down, and keeps every check under one parent: two fields, two argument lists, and return types (nullability, lists, leaf types), between an interface and its object too. The backstop drops gqlparser's rule, since the twin's own has nothing left for it to catch; the twin's rule only runs if every transport calls `checkQuery` first, which `TestEveryTransportChecksTheQuery` checks for every method and encoding. Captured (`captures/20261203T121125Z-graphql-shape`, replayed by the fidelity scenario `graphql-shape`): gh's query runs, and so do the same name as `String` and `String!`, different fields with one alias (including different nullability), a leaf against an object, and different arguments or a deeper shape under two object types. Under one parent GitHub refuses two different fields (also under an interface and an object, and a level down) and two argument lists, with the arguments printed `{first:"1"}`, quoted whatever their type. Still believed: other argument kinds in that text (strings, enums, variables), and a nullability conflict between an interface field and its object's, which GitHub's schema never has (no implementer retypes an interface's field), so it can't be asked.

**VariablesInAllowedPosition** differs too, for a variable used in a fragment (captured, same scenario). A non-null variable passed to a list argument is refused with the list dimension mismatch, as the spec says. But GitHub checks a fragment's variable uses against the one operation before the fragment in the document, once: a mismatch there is reported at the argument in the fragment (path `fragment F`, ...) whether or not that operation reaches the fragment, and none is reported when the fragment comes before every operation, or when a good operation sits between a bad one and the fragment. The spec checks every operation that reaches it, so the backstop drops gqlparser's rule too and the twin's own (`validate.go`, `usage`) does it GitHub's way.

**`@defer` is not defined** on GitHub, as any other directive that its schema doesn't have, and introspection doesn't list it. Believed: the published schema has only three directives of its own, and leaves out just those that graphql-ruby gives every schema (`@include`, `@skip`, `@deprecated`, `@specifiedBy`, `@oneOf`); the refusal's words are those captured of another directive. gqlparser gives `@defer` to every schema, and gqlgen would answer what is deferred in a second response, which GitHub doesn't send.

## The one ungated field

`Query.relay` isn't gated: gqlgen writes it as "return an empty root object" with no middleware, so `{ relay { ... } }` resolves, to the same `Query`. Everything under it is gated like any other field, and GitHub's `relay` is the same value, so nothing wrong can come back through it. It is the only field known to skip the gate, and it is in `fields.txt` too, so the gate would serve it anyway.

## Directives are no-ops

The schema's three directives (`@docsCategory`, `@preview`, `@possibleTypes`) are GitHub's documentation metadata. gqlgen runs a directive wherever the schema puts one (on an input object or an enum as an argument is read, on a field as it is resolved) and fails with "directive ... is not implemented" if the `DirectiveRoot` has no function for it, so `directives()` in `graphql.go` passes each through.

## Running one field at a time

The twin is single-threaded: its state, and what a request keeps of its reads, aren't safe to use concurrently, and the server's lock covers the request, not the fields inside it. gqlgen's goroutines are [edited out](#the-edits-of-the-server) of the generated server. The gate holds a mutex around each field it lets through besides, so resolvers run one at a time whatever gqlgen does.

`writeResponse` puts the errors in document order, by the location of the field and then the list index. That isn't the order in which they came where a fragment is defined away from where it is spread.

## Implementing a field

1. Add its coordinate to `fields.txt`, on the concrete type (`Organization.login`, not `Actor.login`). `TestImplementedFieldsMustBeInSchema` fails if a listed field isn't in the schema.
2. If it's a field of `Query` or `Mutation`, override the method on a type that embeds `UnimplementedQuery` (the organisation domain's are in `resolver.go`).
3. Otherwise gqlgen reads it from the model struct, so the code that builds the model sets it (`convert.go`). A field with arguments (connections such as `Organization.repositories(first:, after:, orderBy:)`), or one that reads the state or depends on the viewer, is also read from the struct by default, ignoring the arguments, so mark it `resolver: true` in the `models:` section of `gqlgen.yml`, regenerate, and implement the generated method on a type that embeds its `Unimplemented...`. A type without an ID has nothing for such a resolver to look up, so give its model what it needs as `extraFields` there (`RefUpdateRule`). Forcing a resolver on a handful of fields is fine; forcing it on every field doesn't build (above).

## Regenerating

    mise run gen      # refresh.sh (verify the pinned specs), then each generator whose inputs changed
    mise run -f gen   # every generator, changed or not (mise's flags go before the task name)

- `mise run gen:graphql` runs `go generate ./internal/github/graphql/...`: `gen` (patch the schema into `schema.graphql`, remove the old resolvers), then gqlgen, then `gen -mark` (gqlgen writes its notice after the `package` clause, where Go doesn't see a file as generated, so `-mark` puts the standard header above it and formats the file) and the [edits of its server](#the-edits-of-the-server). `mise run gen` runs it along with the REST, world and recording generators.
- To move the schema pin: `specs/github/refresh.sh update`, then `mise run gen`, and review the diff of `schema.graphql` and the generated code.
- `mise run verify` runs `gen` first, so the generated files can't drift from the pin. The output is byte-stable.
- gqlgen is pinned in `go.mod` as a `tool`. Generated Go files carry the `DO NOT EDIT` header, so lint skips them. `schema.graphql` is excluded from oxfmt.

### Inputs

mise skips `gen:graphql` while none of its `sources` in `mise.toml` has changed since it last succeeded. gqlgen's output depends only on these, because `gqlgen.yml` has `autobind: []` and binds no hand-written types:

| Input | Why |
| --- | --- |
| `specs/github/schema.docs.graphql` | GitHub's schema, patched by `gen` |
| `internal/github/graphql/gen/*.go`, `internal/genfile/*.go` | the patch, `-mark` and the edits of the server |
| `internal/github/graphql/generate.go` | the `go:generate` lines and their flags |
| `internal/github/graphql/gqlgen.yml`, `unimplemented.gotpl` | gqlgen's configuration (the `resolver: true` fields) and the resolver template |
| `go.mod` | gqlgen's version, and Go's |
| `schema.graphql`, `unimplemented_gen.go`, `exec/*.go`, `model/*.go` | what it generates, so a hand edit or a deleted file is regenerated |

`fields.txt` isn't one: the gate reads it at run time, so implementing a field that needs no `resolver: true` costs no regeneration. **A new input to the generator needs adding to `sources`**, or a change to it won't regenerate. `mise run gen:check` touches each input in turn and checks that `gen` re-runs this generator and not the REST one, that a second `gen` skips both and changes no file's mtime, and that the output is unchanged (`scripts/gen-check.sh`, about a minute).

How mise decides, as tested with mise 2026.10.17: a task runs when a source is newer than its stamp (`.gen-stamps/graphql`, ignored by git, touched as the task's last step, so a failed run is retried), or when the set of sources or their sizes or mtimes differ from what mise recorded (so a deleted file counts). It compares metadata, not content: an edit that keeps a file's size and mtime isn't seen, and `mise run -n gen` (a dry run) records the sources as seen, so a dry run between deleting a file and the real run hides the deletion. `mise run -f gen` covers both. A stamp is used rather than listing the generated files as `outputs`, because mise re-runs a task whose outputs are also sources every time, and rather than `outputs = { auto = true }`, which a dry run marks as done.

When gqlgen does run it rewrites everything it generates, which only costs a rebuild: Go keys its build and test caches on Go files' content. The repository's own generators write a file only when its content changes (`internal/genfile`), which matters for files tests open, such as the fidelity recordings, whose cached test results Go keys on size and mtime.
