#!/usr/bin/env bash
# What a release is called, on its page (.github/workflows/release.yml) and in its tag's
# message (tag.sh): every twin of twins.txt, and the version.
#
#   scripts/release/title.sh v0.0.9    github-twin, buildkite-twin and npm-twin v0.0.9
set -euo pipefail
tag=${1:?usage: title.sh TAG}
twins=()
while read -r twin _; do twins+=("$twin"); done <"$(dirname "$0")/twins.txt"
title=${twins[0]}
for ((i = 1; i < ${#twins[@]}; i++)); do
  if ((i == ${#twins[@]} - 1)); then title+=" and "; else title+=", "; fi
  title+=${twins[i]}
done
echo "$title $tag"
