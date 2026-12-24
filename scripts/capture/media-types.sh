#!/usr/bin/env bash
# Capture: REST media types (card 038). A pull request's diff and patch as
# `gh pr diff` asks for them (Accept: application/vnd.github.v3.diff, and
# .patch for --patch), and the other forms of those types; their ETags, 304s
# and anonymous reads; errors under the diff type; and what GitHub answers
# for the media types the twin answers 501 for (raw, text, html, full, sha,
# a diff where an operation has none), previews and the defaults.
#
# The pull requests already exist (PULLS): sandbox-a #7 and #8, the diffs and
# diff-lines captures' (renames, binary files, CRLF, no newline at the end, an
# empty file, files past the per-file patch caps, and #8 near GitHub's diff
# limits), sandbox-a #9, push-lag's (four commits, closed, its branch
# deleted), and sandbox-b #3 and #4, merge-ok's (merged). So the replay needs
# no new lab chapter.
#
# Reads only, as alpha and anonymous: about 90 requests. Needs only
# alpha's token. See docs/raw-captures.md and docs/rest-pull-requests.md.
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"

PULLS=${PULLS:-ghtwin-lab/sandbox-a/7 ghtwin-lab/sandbox-a/8 ghtwin-lab/sandbox-a/9 ghtwin-lab/sandbox-b/3 ghtwin-lab/sandbox-b/4}
REPO=$CAPTURE_ORG/$CAPTURE_REPO
PR=7 # the diffs pull request: the one most of the variations read
RUN=$(date -u +%Y%m%dT%H%M%SZ)
capture_start "$RUN-media-types"

DIFF=application/vnd.github.v3.diff
PATCH=application/vnd.github.v3.patch
header() { jq -r --arg n "$1" '.response.headers[] | select(.[0] == $n) | .[1]' "$CAPTURE_FILE"; }

# Each pull request as JSON (for its counts and commits), then its diff and
# patch. A diff GitHub thinks too large is a 406 (believed), recorded as is.
note "diff and patch (gh pr diff)"
for pull in $PULLS; do
  repo=${pull%/*} n=${pull##*/}
  rest alpha GET "/repos/$repo/pulls/$n"
  expect 200
  rest alpha GET "/repos/$repo/pulls/$n/commits"
  expect 200
  ACCEPT=$DIFF rest alpha GET "/repos/$repo/pulls/$n"
  expect 200 406
  ACCEPT=$PATCH rest alpha GET "/repos/$repo/pulls/$n"
  expect 200 406
done

note "the forms of the diff and patch types"
for accept in application/vnd.github.diff application/vnd.github.patch \
  "application/vnd.github.v3.diff; charset=utf-8" "application/vnd.github.v3.diff, application/json" \
  "application/json, application/vnd.github.v3.diff" "application/vnd.github.v3.diff, application/vnd.github.v3.patch" \
  application/vnd.github.diff+json application/vnd.github.squirrel-girl-preview.diff; do
  ACCEPT=$accept rest alpha GET "/repos/$REPO/pulls/$PR"
done

note "conditional requests and anonymous"
ACCEPT=$DIFF rest alpha GET "/repos/$REPO/pulls/$PR"
expect 200
ETAG=$(header etag)
MODIFIED=$(header last-modified)
ACCEPT=$DIFF HEADER="If-None-Match: $ETAG" rest alpha GET "/repos/$REPO/pulls/$PR"
expect 200 304
ACCEPT=$DIFF HEADER="If-Modified-Since: $MODIFIED" rest alpha GET "/repos/$REPO/pulls/$PR"
expect 200 304
# The diff's tag on the JSON, and the patch: one tag per representation?
HEADER="If-None-Match: $ETAG" rest alpha GET "/repos/$REPO/pulls/$PR"
expect 200 304
ACCEPT=$PATCH HEADER="If-None-Match: $ETAG" rest alpha GET "/repos/$REPO/pulls/$PR"
expect 200 304
ACCEPT=$DIFF rest anon GET "/repos/$REPO/pulls/$PR"
expect 200
ACCEPT=$PATCH rest anon GET "/repos/$REPO/pulls/$PR"
expect 200

note "errors under the diff type"
ACCEPT=$DIFF rest alpha GET "/repos/$REPO/pulls/9999"
ACCEPT=$DIFF rest alpha GET "/repos/$REPO/pulls/abc"
ACCEPT=$DIFF rest alpha GET "/repos/ghtwin-lab/no-such-repo/pulls/1"
ACCEPT=$DIFF rest invalid GET "/repos/$REPO/pulls/$PR"
ACCEPT=$DIFF API_VERSION=2020-01-01 rest alpha GET "/repos/$REPO/pulls/$PR"

# What GitHub does with a type the twin answers 501 for: the body media
# types on a pull request and an issue comment, a commit's and a compare's
# text types, and a diff asked of operations that have none.
note "the other media types"
rest alpha GET "/repos/$REPO/pulls/$PR"
expect 200
HEAD_SHA=$(last -r .head.sha)
BASE_SHA=$(last -r .base.sha)
for accept in application/vnd.github.raw+json application/vnd.github.text+json application/vnd.github.html+json \
  application/vnd.github.full+json application/vnd.github.v3.raw application/vnd.github.sha; do
  ACCEPT=$accept rest alpha GET "/repos/$REPO/pulls/$PR"
done
rest alpha GET "/repos/$REPO/issues/comments?per_page=1"
expect 200
COMMENT=$(last -r '.[0].id // empty')
if [ -n "$COMMENT" ]; then
  for accept in application/vnd.github.full+json application/vnd.github.html+json; do
    ACCEPT=$accept rest alpha GET "/repos/$REPO/issues/comments/$COMMENT"
  done
fi
for accept in application/vnd.github.sha application/vnd.github.diff application/vnd.github.patch; do
  ACCEPT=$accept rest alpha GET "/repos/$REPO/commits/$HEAD_SHA"
done
ACCEPT=$DIFF rest alpha GET "/repos/$REPO/compare/$BASE_SHA...$HEAD_SHA"
for path in "/repos/$REPO" "/repos/$REPO/pulls/$PR/files" "/repos/$REPO/pulls?state=all&per_page=1" "/rate_limit"; do
  ACCEPT=$DIFF rest alpha GET "$path"
done

note "previews and the defaults"
for accept in application/vnd.github.squirrel-girl-preview+json application/vnd.github.shadow-cat-preview+json \
  "application/vnd.github.antiope-preview+json, application/vnd.github.v3+json" \
  application/vnd.github.v3+json application/vnd.github.v3 application/json '*/*' text/html \
  application/vnd.github.v4+json application/vnd.github+xml; do
  ACCEPT=$accept rest alpha GET "/repos/$REPO/pulls/$PR"
done

echo "captured $CAPTURE_DIR"
