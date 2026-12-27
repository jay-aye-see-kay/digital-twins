#!/usr/bin/env bash
# Releases the commit at HEAD (docs/releasing.md): checks it is pushed to main,
# runs the release gate, then tags it vX.Y.Z and pushes the tag, which starts
# the release workflow (.github/workflows/release.yml).
#
#   scripts/release/tag.sh            the next patch: v0.0.N+1 after the latest v0.0.N
#   scripts/release/tag.sh v0.0.7     that version
#   SKIP_GATE=1 scripts/release/tag.sh  tag without the local gate (the workflow still runs it)
set -euo pipefail
cd "$(dirname "$0")/../.."

die() { echo "release: $*" >&2; exit 1; }

[ -z "$(git status --porcelain)" ] || die "the working tree isn't clean"
[ "$(git rev-parse --abbrev-ref HEAD)" = main ] || die "not on main"
git fetch --quiet --tags origin main
head=$(git rev-parse HEAD)
git merge-base --is-ancestor "$head" origin/main || die "HEAD $head isn't on origin/main: push it first"

if [ $# -gt 0 ]; then
  tag=$1
else
  latest=$(git tag --list 'v0.0.*' --sort=-v:refname | head -n1)
  if [ -z "$latest" ]; then
    tag=v0.0.1
  else
    tag="v0.0.$((${latest##*.} + 1))"
  fi
fi
[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "$tag isn't vX.Y.Z"
git rev-parse -q --verify "refs/tags/$tag" >/dev/null && die "$tag already exists"

title=$(scripts/release/title.sh "$tag")
if [ "${SKIP_GATE:-}" != 1 ]; then
  scripts/release/gate.sh
fi

git tag -a "$tag" -m "$title" "$head"
git push origin "refs/tags/$tag"
echo "release: pushed $tag ($head); the workflow builds and publishes it"
