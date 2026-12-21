#!/usr/bin/env bash
# Exercise the packaged binary, its default world and the Git HTTP backend.
set -euo pipefail
image=${1:?usage: smoke-image.sh IMAGE VERSION}
version=${2:?missing version}
docker run --rm "$image" -version 2>&1 | grep -Fx "github-twin $version"
id=$(docker run -d -p 127.0.0.1::8080 "$image")
trap 'docker logs "$id"; docker rm -f "$id" >/dev/null' EXIT
port=$(docker inspect -f '{{(index (index .NetworkSettings.Ports "8080/tcp") 0).HostPort}}' "$id")
host=127.0.0.1:$port
curl --retry 10 --retry-delay 1 --retry-all-errors -fsS "http://$host/_twin/status"
curl -fsS -H 'Authorization: Bearer fake-token-alice' "http://$host/users/alice" >/dev/null
git ls-remote --exit-code "http://x-access-token:fake-token-alice@$host/acme/api.git" HEAD
docker stop "$id" >/dev/null
test "$(docker inspect -f '{{.State.ExitCode}}' "$id")" = 0
