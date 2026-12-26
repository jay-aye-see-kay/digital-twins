#!/usr/bin/env bash
# Check that `mise run gen` re-runs each generator it can skip when one of its
# inputs changes, and only that one, and that a gen with nothing changed skips
# them and leaves every file's mtime alone (card 054, docs/graphql-codegen.md
# and docs/rest-codegen.md "Inputs").
#
#   mise run gen:check
#
# Changing an input is simulated by touching it, so file contents never change;
# the touched files' mtimes move, as if they'd been saved. Each touch is
# followed by a real gen (a dry run would do for the prediction, but it
# doesn't make the task up to date again), so it takes about a minute, and
# everything is up to date afterwards.
set -euo pipefail
cd "$(dirname "$0")/.."

# mise's own flags go before the task name: after it, mise hands them to the
# task, which ignores them.
MISE=(mise run --output prefix)
failed=0
fail() {
  echo "FAIL: $*" >&2
  failed=1
}

# runs TASK OUTPUT: whether gen's OUTPUT shows TASK running its generator.
runs() { grep -qF "[gen:$1] \$ go generate" <<<"$2"; }
skips() { grep -qF "[gen:$1] sources up-to-date, skipping" <<<"$2"; }

# expect FILE TASKS: after touching FILE, gen re-runs exactly the skippable
# generators in TASKS (rest, graphql, webhooks, buildkite, npm, several or none), and they change nothing.
expect() {
  local file=$1 want=$2 out task
  [ -e "$file" ] || {
    fail "$file doesn't exist"
    return
  }
  touch "$file"
  out=$("${MISE[@]}" gen 2>&1) || {
    fail "gen failed after touching $file: $out"
    return
  }
  for task in rest graphql webhooks buildkite npm; do
    case " $want " in
    *" $task "*) runs "$task" "$out" || fail "touching $file doesn't re-run gen:$task" ;;
    *) skips "$task" "$out" || fail "touching $file re-runs gen:$task" ;;
    esac
  done
  echo "ok: $file -> ${want:-nothing}"
}

marker=$(mktemp)
saved=$(mktemp)
trap 'rm -f "$marker" "$saved"' EXIT

echo "== bringing everything up to date"
"${MISE[@]}" gen >/dev/null 2>&1
# What the working tree holds now, changes included: the generators must give
# it back byte for byte (--text: .gitattributes marks generated code -diff).
tree() { { git diff --text HEAD; git status --porcelain; } | git hash-object --stdin; }
before=$(tree)

echo "== a second gen skips them all and changes no mtime"
touch "$marker"
start=$SECONDS
out=$("${MISE[@]}" gen 2>&1)
for task in rest graphql webhooks buildkite npm; do
  skips "$task" "$out" || fail "a second gen doesn't skip gen:$task: $out"
done
changed=$(find . -path ./.git -prune -o -type f -newer "$marker" -print)
[ -z "$changed" ] || fail "a gen with nothing changed changed these files' mtimes: $changed"
echo "ok: $((SECONDS - start)) s, no mtime changed"

echo "== each input re-runs its generator, and only it"
expect internal/github/rest/fields.txt rest
expect internal/github/optable/pulls.txt rest
expect internal/github/rest/ogen.yml rest
expect internal/github/rest/generate.go rest
expect internal/github/rest/gen/trim.go rest
expect specs/github/api.github.com.2026-03-10.json rest
expect internal/github/rest/openapi.json rest
expect internal/github/rest/oas/oas_router_gen.go rest
expect specs/github/api.github.com.2022-11-28.json "rest webhooks"
expect specs/github/schema.docs.graphql graphql
expect internal/github/graphql/gqlgen.yml graphql
expect internal/github/graphql/unimplemented.gotpl graphql
expect internal/github/graphql/generate.go graphql
expect internal/github/graphql/gen/main.go graphql
expect internal/github/graphql/schema.graphql graphql
expect internal/github/graphql/exec/exec_gen.go graphql
expect internal/webhook/webhooktest/events.txt webhooks
expect internal/webhook/webhooktest/gen/main.go webhooks
expect internal/webhook/webhooktest/schemas.json webhooks
expect specs/buildkite/rest.yaml buildkite
expect internal/buildkite/rest/gen/main.go buildkite
expect internal/buildkite/rest/served.txt buildkite
expect internal/buildkite/rest/ogen.yml buildkite
expect internal/buildkite/rest/openapi.json buildkite
expect internal/buildkite/rest/routes_gen.go buildkite
expect internal/buildkite/rest/bodies_gen.go buildkite
expect internal/buildkite/rest/oas/oas_router_gen.go buildkite
expect specs/npm/npm.json npm
expect specs/npm/ours.yaml npm
expect internal/npm/spec/spec.go npm
expect internal/npm/route/gen/main.go npm
expect internal/npm/route/routes_gen.go npm
expect internal/restdesc/restdesc.go "buildkite npm"
expect go.mod "rest graphql webhooks buildkite npm"
expect internal/genfile/genfile.go "rest graphql webhooks buildkite npm"
expect internal/genfile/sortmaps/main.go "rest buildkite"
# Read by the tests, not by the generator.
expect internal/webhook/webhooktest/omitted.txt ""
# Read by the field gate at run time, not by gqlgen.
expect internal/github/graphql/fields.txt ""
expect internal/github/graphql/resolver.go ""
expect specs/buildkite/pages/apis/rest_api.md ""
expect specs/buildkite/schema.graphql ""

[ "$(tree)" = "$before" ] || fail "regenerating changed the working tree (git diff)"

echo "== a deleted generated file is regenerated"
cp internal/github/rest/routes_gen.go "$saved"
rm internal/github/rest/routes_gen.go
out=$("${MISE[@]}" gen 2>&1) || true
runs rest "$out" || fail "deleting routes_gen.go doesn't re-run gen:rest"
if [ -f internal/github/rest/routes_gen.go ]; then
  cmp -s "$saved" internal/github/rest/routes_gen.go || fail "routes_gen.go was regenerated differently"
  echo "ok: routes_gen.go regenerated"
else
  cp "$saved" internal/github/rest/routes_gen.go
  fail "routes_gen.go wasn't regenerated (put back; mise run --force gen regenerates it)"
fi

[ "$failed" = 0 ] || exit 1
echo "ok: gen re-runs what it should and skips the rest"
