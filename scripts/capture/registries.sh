#!/usr/bin/env bash
# Capture: the public package registries, as nobody (docs/packages.md "Open
# questions" K7, K9, K10, K11, K13, K16, and K25's list with no `n`): one public
# image on ghcr.io and one public package on npm.pkg.github.com. GETs and HEADs
# only, 30 at most and about 26, two seconds apart, over about six minutes, most
# of it waiting to use a token again. It needs no account, asks for no more than
# to pull, downloads nothing over 64 KiB but the npm package's metadata (4 MiB
# at most), and changes nothing on GitHub. lib.sh refuses anything else.
#
# Every status is an answer: only a limit, or two requests with no answer at
# all, stop it, and nothing is asked again. See docs/raw-captures.md.
#
#   REGISTRIES_GO=YES scripts/capture/registries.sh
#   DRY_PACKAGES=1 DRY_SKIP_COVERAGE=1 scripts/capture/dry-run.sh scripts/capture/registries.sh
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"

IMAGE=homebrew/core/hello TAG=
NPM_PACKAGE=${NPM_PACKAGE:-@github/mini-throttle}
if [ -n "${CAPTURE_TWIN:-}" ]; then
  IMAGE=ghtwin-lab/sandbox-a/web TAG=1.0 NPM_PACKAGE=@ghtwin-lab/label
elif [ "${REGISTRIES_GO:-}" != YES ]; then
  echo "this would call GitHub's registries. To run it: REGISTRIES_GO=YES $0" >&2
  exit 2
fi
[[ $NPM_PACKAGE =~ ^@[a-z0-9-]+/[a-z0-9._-]+$ ]] || {
  echo "not a package's name: $NPM_PACKAGE" >&2
  exit 2
}
# Only the registries' requests go out from here.
_exchange() { _refuse "this script asks the registries alone"; }
REGISTRY_MAX=30 REGISTRY_PAUSE=2
SMALL=65536                      # the most of a blob or a tarball it downloads
export CAPTURE_REDACT_EMAILS=1   # a package's metadata names its maintainers

INDEX=application/vnd.oci.image.index.v1+json
MANIFEST=application/vnd.oci.image.manifest.v1+json
DOCKER=application/vnd.docker.distribution.manifest.v2+json
SHORT='application/vnd.npm.install-v1+json; q=1.0, application/json; q=0.8, */*' # npm install's

RUN=$(date -u +%Y%m%dT%H%M%SZ)
capture_start "$RUN-registries"

# pull <method> <path>: from the image's repository, with the first token.
pull() { TOKEN_OF=$TOKEN registry anon "$1" container "/v2/$IMAGE/$2"; }
# each_accept <path> <its type>: a manifest by what the client says it takes.
each_accept() {
  ACCEPT='' pull GET "$1"
  ACCEPT='*/*' pull GET "$1"
  ACCEPT=$DOCKER pull GET "$1"
  ACCEPT=$2 pull GET "$1"
}
is_digest() { [[ $1 =~ ^sha256:[0-9a-f]{64}$ ]]; }
# until_age <NNN> <seconds>: wait until that long after a request. In steps, as
# a dry run skips a short pause and keeps a long one.
until_age() {
  local left
  for ((left = $2 - $(age_of "$1"); left > 0; left -= 20)); do sleep "$((left < 20 ? left : 20))"; done
}

note "K9: an anonymous token to pull a public image: which members its answer has, and what the token decodes to"
registry anon GET container "/token?service=ghcr.io&scope=repository:$IMAGE:pull"
TOKEN=$CAPTURE_N
if gave_token "$TOKEN"; then
  token_says "$TOKEN"

  note "K25: the image's tags, with no n. The last that is a version is the one read below"
  pull GET tags/list
  [ -n "$TAG" ] || TAG=$(last -r '[.tags[]? | select(test("^[0-9][0-9.]*(-[0-9]+)?$"))] | last // empty' 2>/dev/null) || TAG=
  if [ -z "$TAG" ]; then
    TAG=2.12.1
    note "no version among the tags: $TAG is a guess"
  fi

  note "K10: the tag's index with no Accept, with */*, with only a type it isn't, and with its own"
  each_accept "manifests/$TAG" "$INDEX"
  PLATFORM=$(last -r '[.manifests[]? | select(.platform.os == "linux" and .platform.architecture == "amd64")][0].digest // .manifests[0].digest // empty' 2>/dev/null) || PLATFORM=
  if is_digest "$PLATFORM"; then
    note "K10: one platform's manifest, by digest, the same four ways"
    each_accept "manifests/$PLATFORM" "$MANIFEST"
    note "the last body's sha256 is ${CAPTURE_SHA256:-unknown}, and $PLATFORM was asked for"
    CONFIG=$(last -r .config.digest 2>/dev/null) || CONFIG=
    SIZE=$(last -r '.config.size | numbers' 2>/dev/null) || SIZE=
    if is_digest "$CONFIG" && [ "${SIZE:-$((SMALL + 1))}" -le "$SMALL" ]; then
      note "K7: the image's config, a blob of $SIZE bytes: HEAD, GET, and where GET redirects, once and with no token"
      pull HEAD "blobs/$CONFIG"
      if redirected "$CAPTURE_N"; then location_says "$CAPTURE_N"; fi
      REGISTRY_MAX_BYTES=$SMALL pull GET "blobs/$CONFIG"
      if redirected "$CAPTURE_N"; then
        location_says "$CAPTURE_N"
        if REGISTRY_MAX_BYTES=$SMALL follow GET "$CAPTURE_N"; then
          note "the body's sha256 is ${CAPTURE_SHA256:-unknown}, and $CONFIG was asked for"
        fi
      fi
    else
      note "K7 isn't asked: the manifest names no config of $SMALL bytes or less"
    fi
  else
    note "K10's platform and K7 aren't asked: the answer names no platform"
  fi

  note "K11: the catalog, with no token and with one to pull the image"
  registry anon GET container /v2/_catalog
  TOKEN_OF=$TOKEN registry anon GET container /v2/_catalog

  note "K9: what a token that nobody issued gets, to compare with one that has ended; then a second token, asked for as the first was"
  ACCEPT=$INDEX registry invalid GET container "/v2/$IMAGE/manifests/$TAG"
  registry anon GET container "/token?service=ghcr.io&scope=repository:$IMAGE:pull"
  if gave_token "$CAPTURE_N"; then token_says "$CAPTURE_N" "$TOKEN"; fi
else
  note "nothing else is asked of the container registry: it gave no token"
fi

SCOPE=${NPM_PACKAGE%%/*} NAME=${NPM_PACKAGE#*/}
AT="/$SCOPE%2F$NAME" # npm sends %2f, which curl would write so anyway
SERVED= TARBALL=
for who in anon invalid; do
  if [ "$who" = anon ]; then
    note "K16, K13: a public npm package's packument with no token: full, abbreviated, and HEAD"
  else
    note "K16, K13: the same with a token that nobody issued"
  fi
  for accept in application/json "$SHORT"; do
    ACCEPT=$accept registry "$who" GET npm "$AT"
    if [ "$CAPTURE_STATUS" = 200 ] && [ -z "$TARBALL" ]; then
      SERVED=$who
      TARBALL=$(last -r '.versions[.["dist-tags"].latest].dist.tarball // empty' 2>/dev/null) || TARBALL=
    fi
  done
  ACCEPT=application/json registry "$who" HEAD npm "$AT"
done
note "K16: a package that isn't there, with no token: is it refused as the public one is?"
ACCEPT=application/json registry anon GET npm "/$SCOPE%2Fdigital-twins-probe-nothing-here"

if [[ $TARBALL == "$NPM"/* ]]; then
  note "K13: a tarball: HEAD, and where that redirects; the bytes only if they are $SMALL or fewer"
  registry "$SERVED" HEAD npm "${TARBALL#"$NPM"}"
  HEAD=$CAPTURE_N
  if redirected "$HEAD"; then
    location_says "$HEAD"
    if follow HEAD "$HEAD"; then
      SIZE=$(jq -r '[.response.headers[]? | select(.[0] == "content-length") | .[1]][0] // empty' "$CAPTURE_FILE")
      if [ "$CAPTURE_STATUS" = 200 ] && [[ $SIZE =~ ^[0-9]{1,9}$ ]] && [ "$SIZE" -le "$SMALL" ]; then
        REGISTRY_MAX_BYTES=$SMALL registry "$SERVED" GET npm "${TARBALL#"$NPM"}"
        if redirected "$CAPTURE_N"; then REGISTRY_MAX_BYTES=$SMALL follow GET "$CAPTURE_N" || true; fi
      fi
    fi
  fi
else
  note "K13's tarball isn't asked: no packument named one at the registry"
fi

# distribution's token specification has a token with no expires_in last 60 s,
# and Docker Hub's last 300 s, so each is passed once. A longer life is left open.
if gave_token "$TOKEN"; then
  for age in 90 330; do
    until_age "$TOKEN" "$age"
    note "K9: the first token again, at least $age s after it was given"
    ACCEPT=$INDEX pull GET "manifests/$TAG"
    note "it was $(age_of "$TOKEN") s old by then"
  done
fi
echo "captured into $CAPTURE_DIR, with $REGISTRY_SENT requests"
