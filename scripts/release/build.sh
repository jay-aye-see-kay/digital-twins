#!/usr/bin/env bash
# Cross-compiles github-twin for each platform into dist/, one .tar.gz per
# platform plus SHA256SUMS (docs/releasing.md). Pure Go (modernc.org/sqlite), so
# CGO_ENABLED=0 builds every target from one machine.
#
#   scripts/release/build.sh v0.0.1
set -euo pipefail
cd "$(dirname "$0")/../.."

version=${1:?usage: build.sh VERSION}
platforms="linux/amd64 linux/arm64 darwin/amd64 darwin/arm64"

rm -rf dist
mkdir -p dist
for p in $platforms; do
  os=${p%/*} arch=${p#*/}
  name="github-twin_${version}_${os}_${arch}"
  mkdir -p "dist/$name"
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath \
    -ldflags "-s -w -X main.version=$version" \
    -o "dist/$name/github-twin" ./cmd/github-twin
  cp LICENSE README.md "dist/$name/"
  tar -C dist -czf "dist/$name.tar.gz" "$name"
  rm -rf "dist/${name:?}"
done
(cd dist && sha256sum ./*.tar.gz | sed 's| \./| |' >SHA256SUMS)
ls -l dist
