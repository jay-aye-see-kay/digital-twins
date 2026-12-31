# Capture the believed GraphQL validation rules

Needs test org: yes, read-only, as alpha.

Card 030 maps every rule the `validation` capture shows to GitHub's shape, and fills in the rest from graphql-ruby's rules ([GraphQL codegen](../../docs/graphql-codegen.md#validation-errors) lists which). Worth a second `validation` capture, so these move from believed to known:

- Argument and return-type field conflicts (`Field 'x' has an argument conflict: ...`, `... a return_type conflict: ...`), and three fields with one response name.
- A named fragment spread on an impossible type; a fragment on a scalar; an unknown variable type; a misplaced or repeated directive; duplicate argument, variable and fragment names; an anonymous operation beside a named one (with an `operationName`).
- Variables: an enum value that isn't one, an input object with an unknown or missing field, a list with a null item, an Int out of 32 bits, a `DateTime` that isn't one, `variables` sent as a JSON string, an undeclared variable used in a fragment ("used by" names what?), and an anonymous operation's unused variable ("anonymous query"?).
- Parse errors inside values (`viewer(x: )`), a lexer error (unterminated string), and `fragment F User`.
- The order of errors from different rules in one document (an unused variable beside an unknown field), and whether GitHub caps how many it returns.
- `@defer` on a fragment, which the twin refuses as undefined, and `{ __schema { directives { name } } }`.
- A blank (whitespace) `query`, and a JSON scalar body (`5`).
- `GET /graphql`: seen answering 200 with the whole introspection schema, ignoring the query; the twin serves POST only.

gqlgen's validation still runs after the twin's as a backstop, answering in gqlparser's words with `GRAPHQL_VALIDATION_FAILED`. gqlparser has one rule graphql-ruby doesn't, `MaxIntrospectionDepth`; if a consumer's introspection query trips it, remove the rule (gqlgen's executor takes a rules function).
