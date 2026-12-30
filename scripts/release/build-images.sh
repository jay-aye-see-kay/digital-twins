#!/usr/bin/env bash
# Builds the image of each twin of twins.txt for this machine's architecture, as
# <twin>:smoke, and smoke-tests it (docs/releasing.md#container-images). Each one's
# build context is left in DIR/<twin>, for .github/workflows/image.yml to push.
#
#   scripts/release/build-images.sh v0.0.1 /tmp/images
set -euo pipefail
cd "$(dirname "$0")/../.."

version=${1:?usage: build-images.sh VERSION DIR}
dir=${2:?usage: build-images.sh VERSION DIR}

while read -r twin seed <&3; do
  ctx=$dir/$twin
  mkdir -p "$ctx"
  install -m 644 "docker/$twin/Dockerfile" "$ctx/Dockerfile"
  install -m 644 "$seed" "$ctx/base.jsonl"
  CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags "-s -w -X github.com/jay-aye-see-kay/digital-twins/internal/engine.Version=$version" -o "$ctx/$twin" "./cmd/$twin"
  docker buildx build --load -t "$twin:smoke" "$ctx"
  scripts/release/smoke-image.sh "$twin" "$twin:smoke" "$version"
done 3<scripts/release/twins.txt
