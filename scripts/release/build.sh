#!/usr/bin/env bash
# Cross-compiles each twin of twins.txt for each platform into dist/, one .tar.gz per
# twin and platform plus a file of checksums per twin (docs/releasing.md). Pure Go
# (modernc.org/sqlite), so CGO_ENABLED=0 builds every target from one machine.
#
#   scripts/release/build.sh v0.0.1
set -euo pipefail
cd "$(dirname "$0")/../.."

version=${1:?usage: build.sh VERSION}
platforms="linux/amd64 linux/arm64 darwin/amd64 darwin/arm64"

rm -rf dist
mkdir -p dist
while read -r twin _ <&3; do
  for p in $platforms; do
    os=${p%/*} arch=${p#*/}
    name="${twin}_${version}_${os}_${arch}"
    mkdir -p "dist/$name"
    CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath \
      -ldflags "-s -w -X github.com/jay-aye-see-kay/digital-twins/internal/engine.Version=$version" \
      -o "dist/$name/$twin" "./cmd/$twin"
    cp LICENSE README.md "dist/$name/"
    tar -C dist -czf "dist/$name.tar.gz" "$name"
    rm -rf "dist/${name:?}"
  done
  # SHA256SUMS is github-twin's alone, as it was before there was another twin, so
  # that checking it doesn't ask for files that its users didn't download.
  sums=${twin}_SHA256SUMS
  if [ "$twin" = github-twin ]; then sums=SHA256SUMS; fi
  (cd dist && sha256sum ./"${twin}"_*.tar.gz | sed 's| \./| |' >"$sums")
done 3<scripts/release/twins.txt
ls -l dist
