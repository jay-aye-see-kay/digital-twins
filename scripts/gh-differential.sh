#!/usr/bin/env bash
# Differential testing with a real consumer (card 045, written by card 041):
# run gh's everyday read commands as the test-org personas against the
# ghtwin-lab repositories, and as the same accounts against the twin serving
# the lab world, and save gh's output side by side to compare.
#
#   scripts/gh-differential.sh twin   OUT_DIR   # no token: a local twin
#   scripts/gh-differential.sh github OUT_DIR   # needs the personas' gh logins
#
# Each command's stdout, stderr and exit status go to
# OUT_DIR/<side>/<persona>/<NN>-<name>.{out,err,exit}. The commands, the
# personas and the pull requests are the same on both sides, so the two trees
# compare file by file once normalised as the fidelity replay normalises (IDs,
# node IDs, timestamps by format and order: docs/fidelity.md). PRS sets the
# pull requests of sandbox-a to view (default "1 11": a plain one and one from
# a fork). Card 147 uses GH_DIFF_CHECKS_ONLY=1 for just pr status, pr view and
# pr checks, and GH_DIFF_PERSONAS='alpha bravo charlie' to omit flagged admin.
# On the twin side, GH_DIFF_SEED_FILE may point to a snapshot taken before
# fixture cleanup so pr status sees the same open pull request as on GitHub.
#
# Only the github side talks to GitHub, and only read-only, with the persona
# tokens docs/test-org.md sets up (GH_CONFIG_DIR=~/.config/gh-ghtwin/<persona>,
# as scripts/capture/lib.sh reads them). The twin side starts its own twin on
# a free port and never leaves the machine: GH_HOST=github.localhost through
# HTTP_PROXY, HTTPS to a closed port, and the lab's own fake tokens.
# Either side runs gh with an environment built from scratch, so no other
# token or config of this machine's gh reaches it.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$here/..
SIDE=${1:-}
OUT=${2:-}
case "$SIDE" in github | twin) ;; *)
  echo "usage: $0 github|twin OUT_DIR" >&2
  exit 2
  ;;
esac
[ -n "$OUT" ] || {
  echo "usage: $0 github|twin OUT_DIR" >&2
  exit 2
}
PRS=${PRS:-1 11}
ORG=ghtwin-lab
R=$ORG/sandbox-a
PRIVATE=$ORG/private-sandbox
PERSONAS=${GH_DIFF_PERSONAS:-"alpha bravo admin charlie"}
CHECKS_ONLY=${GH_DIFF_CHECKS_ONLY:-0}
GH=$(command -v gh)
GIT=$(command -v git)
WORK=$(mktemp -d)
cleanup() {
  [ -z "${TWIN_PID:-}" ] || kill "$TWIN_PID" 2>/dev/null || true
  rm -rf "$WORK"
}
trap cleanup EXIT
mkdir -p "$OUT/$SIDE"
OUT=$(cd "$OUT" && pwd)

if [ "$SIDE" = twin ]; then
  HOST=github.localhost
  # The twin, serving the lab world (or an explicit pre-cleanup snapshot).
  SEED=${GH_DIFF_SEED_FILE:-$WORK/lab.jsonl}
  if [ -z "${GH_DIFF_SEED_FILE:-}" ]; then
    (cd "$root" && go run ./cmd/fidelity lab-seed "$SEED")
  elif [ ! -f "$SEED" ] || [ ! -r "$SEED" ]; then
    echo "cannot read GH_DIFF_SEED_FILE: $SEED" >&2
    exit 2
  fi
  (cd "$root" && go build -o "$WORK/github-twin" ./cmd/github-twin)
  : >"$WORK/twin.log" # or the loop may read it before the background shell makes it
  "$WORK/github-twin" --addr 127.0.0.1:0 --seed-file "$SEED" --clock-step 0 2>"$WORK/twin.log" &
  TWIN_PID=$!
  for _ in $(seq 1 100); do
    ADDR=$(sed -n 's|^github-twin: listening on http://\([^ ]*\) .*|\1|p' "$WORK/twin.log")
    [ -z "$ADDR" ] || break
    sleep 0.1
  done
  [ -n "${ADDR:-}" ] || {
    cat "$WORK/twin.log" >&2
    exit 1
  }
  # gh shows a token's scopes only for a gho_ token (card 040): issue each
  # persona one with the lab's scopes, as the real ones (gh's logins) are.
  for p in $PERSONAS; do
    scopes='["gist","read:org","repo"]'
    [ "$p" != admin ] || scopes='["admin:org","delete_repo","gist","repo"]'
    printf '{"actor":"twin","type":"token_issued","payload":{"token":"gho_twin_%s","login":"ghtwin-%s","scopes":%s,"oauth_client_id":"178c6fc778ccc68e1d6a"}}\n' "$p" "$p" "$scopes"
  done | curl -sf -o /dev/null --data-binary @- "http://$ADDR/__control/events"
  token() { echo "gho_twin_$1"; }
  net_env() { echo "HTTP_PROXY=http://$ADDR" "http_proxy=http://$ADDR" "HTTPS_PROXY=http://127.0.0.1:9" "https_proxy=http://127.0.0.1:9"; }
  protocol=http
else
  HOST=github.com
  token() { GH_CONFIG_DIR="$HOME/.config/gh-ghtwin/$1" "$GH" auth token --hostname github.com; }
  net_env() { :; }
  protocol=https
fi

# run <persona> <name> <command...>: one command, its output saved.
run() {
  local persona=$1 name=$2
  shift 2
  N=$((N + 1))
  local base
  base=$(printf '%s/%s/%s/%02d-%s' "$OUT" "$SIDE" "$persona" "$N" "$name")
  local status=0
  # shellcheck disable=SC2046 # net_env is a list of assignments
  (cd "$PWORK" && env -i PATH="$(dirname "$GH"):$(dirname "$GIT"):/usr/bin:/bin" HOME="$PWORK/home" \
    GH_CONFIG_DIR="$PWORK/home/gh" GH_HOST="$HOST" GH_TOKEN="$TOKEN" \
    GH_NO_UPDATE_NOTIFIER=1 GH_NO_EXTENSION_UPDATE_NOTIFIER=1 GH_PROMPT_DISABLED=1 GH_SPINNER_DISABLED=1 \
    GH_PAGER=cat PAGER=cat NO_COLOR=1 TZ=UTC \
    GIT_CONFIG_GLOBAL="$PWORK/home/gitconfig" GIT_CONFIG_NOSYSTEM=1 GIT_TERMINAL_PROMPT=0 \
    $(net_env) "$@" >"$base.out" 2>"$base.err") || status=$?
  echo "$status" >"$base.exit"
}

PR_FIELDS=number,title,state,isDraft,author,createdAt,updatedAt,closedAt,mergedAt,mergedBy,headRefName,headRefOid,baseRefName,baseRefOid,headRepository,headRepositoryOwner,isCrossRepository,maintainerCanModify,mergeable,mergeStateStatus,reviewDecision,additions,deletions,changedFiles,labels,assignees,milestone,url
VIEW_FIELDS=$PR_FIELDS,body,commits,comments,files,reviews,latestReviews,reviewRequests,reactionGroups,autoMergeRequest
REPO_FIELDS=nameWithOwner,description,visibility,isPrivate,isFork,isArchived,isEmpty,isTemplate,stargazerCount,forkCount,defaultBranchRef,viewerPermission,hasIssuesEnabled,hasWikiEnabled,hasProjectsEnabled,hasDiscussionsEnabled,mergeCommitAllowed,rebaseMergeAllowed,squashMergeAllowed,createdAt,updatedAt,pushedAt,url,sshUrl

for p in $PERSONAS; do
  N=0
  PWORK=$WORK/$p
  mkdir -p "$PWORK/home" "$OUT/$SIDE/$p"
  TOKEN=$(token "$p")
  [ -n "$TOKEN" ] || {
    echo "no token for $p" >&2
    exit 1
  }
  # gh's credential helper answers only https; over http (the twin) git gets
  # the token in the URL (docs/server.md "Pointing gh at the twin").
  if [ "$protocol" = http ]; then
    printf '[url "http://x-access-token:%s@%s/"]\n\tinsteadOf = http://%s/\n' "$TOKEN" "$HOST" "$HOST" >"$PWORK/home/gitconfig"
  else
    : >"$PWORK/home/gitconfig"
  fi
  if [ "$CHECKS_ONLY" = 1 ]; then
    run "$p" pr-status "$GH" pr status -R "$R"
    for n in $PRS; do
      run "$p" "pr-view-$n-default" "$GH" pr view "$n" -R "$R"
      run "$p" "pr-view-$n-comments" "$GH" pr view "$n" -R "$R" --comments
      run "$p" "pr-checks-$n" "$GH" pr checks "$n" -R "$R"
    done
    continue
  fi
  run "$p" auth-status "$GH" auth status --hostname "$HOST"
  run "$p" repo-list "$GH" repo list "$ORG" --limit 100 --json "$REPO_FIELDS"
  run "$p" repo-view "$GH" repo view "$R" --json "$REPO_FIELDS"
  run "$p" repo-view-default "$GH" repo view "$R"
  run "$p" repo-view-private "$GH" repo view "$PRIVATE" --json nameWithOwner,viewerPermission
  run "$p" repo-clone "$GH" repo clone "$R" clone
  run "$p" clone-refs "$GIT" -C clone ls-remote origin "refs/heads/*" "refs/pull/*"
  run "$p" pr-list "$GH" pr list -R "$R" --state all --limit 100 --json "$PR_FIELDS"
  run "$p" pr-list-default "$GH" pr list -R "$R"
  run "$p" pr-status "$GH" pr status -R "$R"
  for n in $PRS; do
    run "$p" "pr-view-$n" "$GH" pr view "$n" -R "$R" --json "$VIEW_FIELDS"
    run "$p" "pr-view-$n-default" "$GH" pr view "$n" -R "$R"
    run "$p" "pr-view-$n-comments" "$GH" pr view "$n" -R "$R" --comments
    run "$p" "pr-diff-$n" "$GH" pr diff "$n" -R "$R"
    run "$p" "pr-checks-$n" "$GH" pr checks "$n" -R "$R"
  done
  rm -rf "$PWORK/clone"
done
echo "gh's output against $SIDE is in $OUT/$SIDE"
