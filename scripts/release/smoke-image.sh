#!/usr/bin/env bash
# Exercise a twin's packaged binary and its default world, and github-twin's Git HTTP
# backend.
set -euo pipefail
twin=${1:?usage: smoke-image.sh TWIN IMAGE VERSION}
image=${2:?missing image}
version=${3:?missing version}
case $twin in
github-twin) port=8080 ;;
buildkite-twin) port=8081 ;;
*) echo "smoke-image: nothing is known of $twin" >&2 && exit 1 ;;
esac
docker run --rm "$image" -version 2>&1 | grep -Fx "$twin $version"
id=$(docker run -d -p "127.0.0.1::$port" "$image")
trap 'docker logs "$id"; docker rm -f "$id" >/dev/null' EXIT
port=$(docker inspect -f "{{(index (index .NetworkSettings.Ports \"$port/tcp\") 0).HostPort}}" "$id")
host=127.0.0.1:$port
curl --retry 10 --retry-delay 1 --retry-all-errors -fsS "http://$host/_twin/status"
case $twin in
github-twin)
  curl -fsS -H 'Authorization: Bearer fake-token-alice' "http://$host/users/alice" >/dev/null
  git ls-remote --exit-code "http://x-access-token:fake-token-alice@$host/acme/api.git" HEAD
  ;;
buildkite-twin)
  curl -fsS -H 'Authorization: Bearer fake-token-alice' "http://$host/v2/user" >/dev/null
  curl -fsS -H 'Authorization: Bearer fake-token-alice' "http://$host/v2/organizations/acme/pipelines/api/builds/1" >/dev/null
  ;;
esac
docker stop "$id" >/dev/null
test "$(docker inspect -f '{{.State.ExitCode}}' "$id")" = 0
