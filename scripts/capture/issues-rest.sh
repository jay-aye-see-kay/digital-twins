#!/usr/bin/env bash
# Capture: milestone 2's REST reads and writes for plain issues (card 050,
# part 1), in a throwaway public repository of its own (cap-iss-<run>), once
# per REST API version: the issue lifecycle (create, edit, close with each
# state reason, reopen, lock and unlock), comments, labels, milestones,
# assignees, reactions, events and the timeline, sub-issues and dependencies,
# issue types, list filters, sorts and paging, search, and after each cause a
# read of the issue, which is where an `updated_at` bump shows (as pr-bumps
# does for pull requests).
#
# Viewers: admin (the owner), bravo (a collaborator with write, an org member),
# charlie (the flagged non-member, as an issue author and commenter), anon,
# alpha (a plain org member with read, the read-only member's stand-in: only
# if she is one when the script starts, which restore-org.sh makes her), and
# the reader App's installation (reads, and the writes it is refused). No
# outside collaborator or writer App (card 046's personas can't be made:
# tasks/backlog/new-personas.md).
#
# A status the script did not expect is warned about and kept (it is GitHub's
# answer, and a recording of it), not fatal, except a rate limit, which stops
# the run. An EXIT trap deletes the repository.
#
# Writes and the secondary limit (docs/test-org.md, "Budgeting the writes"):
# every write waits WRITE_GAP seconds (default 6, so at most 10 a minute), the
# script counts its writes and prints the count, and PASS=a or PASS=b runs one
# REST API version only, so the two versions can be separate sittings an hour
# or more apart (PASS=both, the default, is one sitting).
#
# Needs bash 4+ (docs/raw-captures.md). Reader App steps need 1Password
# unlocked; READER_APP=0 leaves them out.
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"

RUN=$(date -u +%Y%m%dT%H%M%SZ)
capture_start "$RUN-issues-rest"
O=$CAPTURE_ORG
NAME=cap-iss-$(printf '%s' "$RUN" | tr 'A-Z' 'a-z')
R=$O/$NAME
BAD=0
CREATED=0
WRITES=0
PASS=${PASS:-both}
WRITE_GAP=${WRITE_GAP:-6}
READER_APP=${READER_APP:-1}
case $PASS in a | b | both) ;; *)
  echo "PASS is a, b or both, not $PASS" >&2
  exit 2
  ;;
esac

undo() {
  set +e
  if [ "$CREATED" = 1 ]; then
    gh_as admin api -X DELETE "/repos/$R" >/dev/null 2>&1
  fi
  _capture_cleanup
}
trap undo EXIT

# want <a|b|...>: warn unless the last status is one of them; stop on a rate limit.
want() {
  local w=${1//,/|}
  if [ "$CAPTURE_STATUS" = 403 ] || [ "$CAPTURE_STATUS" = 429 ]; then
    if jq -e '(.message // "") | test("rate limit"; "i")' "$CAPTURE_LAST" >/dev/null 2>&1; then
      if [ "$(jq -r .persona "$CAPTURE_FILE")" = anon ]; then
        echo "anon is rate limited: no more anon requests" >&2
        ANON_LEFT=0
        BAD=$((BAD + 1))
        return 0
      fi
      echo "RATE LIMITED at $CAPTURE_FILE: stopping" >&2
      exit 1
    fi
  fi
  case "|$w|" in *"|$CAPTURE_STATUS|"*) return 0 ;; esac
  echo "WARN status $CAPTURE_STATUS (wanted $w) in $CAPTURE_FILE: $(jq -c '.message // .' "$CAPTURE_LAST" 2>/dev/null | cut -c1-160)" >&2
  BAD=$((BAD + 1))
}
# anon has 60 requests an hour for the whole machine: a budget per pass.
ANON_LEFT=0
spend_anon() { # <persona>: succeeds unless anon is out of budget
  [ "$1" != anon ] && return 0
  [ "$ANON_LEFT" -gt 0 ] || return 1
  ANON_LEFT=$((ANON_LEFT - 1))
}
rd() { # <want> <persona> GET <path>
  spend_anon "$2" || return 0
  rest "${@:2}"
  want "$1"
}
wr() { # <want> <persona> <method> <path> [body]
  spend_anon "$2" || return 0
  rest "${@:2}"
  want "$1"
  WRITES=$((WRITES + 1))
  sleep "$WRITE_GAP"
}
j() { jq -nc "$@"; }
num() { last -r '.number // 0'; }
idof() { last -r '.id // 0'; }
# link <persona> <rel>: follow the last response's Link of that rel.
link() {
  local url
  url=$(jq -r --arg rel "$2" '.response.headers[] | select(.[0] == "link") | .[1] | split(", ")[] | select(endswith("rel=\"" + $rel + "\"")) | capture("^<(?<u>.*)>; rel=").u' "$CAPTURE_FILE" 2>/dev/null | head -n1) || true
  [ -n "$url" ] || return 0
  # the path and query, whatever the host (a dry run's saved headers say
  # <client ip> where the twin's address was)
  rd 200 "$1" GET "/${url#*://*/}"
}
show() { # <n>: the issue as admin, after a cause
  rd 200 admin GET "/repos/$R/issues/$1"
}

note "setup: a public repository of its own, bravo with write"
wr 201 admin POST "/orgs/$O/repos" "$(j --arg n "$NAME" '{name:$n, private:false, auto_init:true, has_wiki:false, description:"Throwaway repository for the issues capture"}')"
CREATED=1
REPO_ID=$(last -r '.id // 0')
wr 201,204 admin PUT "/repos/$R/collaborators/ghtwin-bravo" '{"permission":"push"}'
rd 200 admin GET "/repos/$R/collaborators/ghtwin-bravo/permission"
# alpha is the read-only member's stand-in, if she is a plain member now.
rd 200 admin GET "/orgs/$O/memberships/ghtwin-alpha"
ALPHA=0
if [ "$(last -r '.role // ""')" = member ] && [ "$(last -r '.state // ""')" = active ]; then
  ALPHA=1
else
  echo "alpha is not a plain active member (run restore-org.sh): her steps are left out" >&2
fi

pass() { # <version> <tag> <anon budget>
  API_VERSION=$1
  ANON_LEFT=$3
  local tag=$2 na nx ca m1 m2 n1 n2 n3 n4 n5 n6 n7 id1 id6 id7 c1 c2 c3 ev rx rx2 crx idT p
  note "[$tag] ===== REST API $1 ====="

  note "[$tag] setup: labels and milestones"
  wr 201 admin POST "/repos/$R/labels" "$(j --arg n "cap-a-$tag" '{name:$n, color:"fbca04", description:"A capture label"}')"
  wr 201 bravo POST "/repos/$R/labels" "$(j --arg n "cap-b-$tag" '{name:$n, color:"0e8a16"}')"
  wr 201 admin POST "/repos/$R/milestones" "$(j --arg t "Milestone one $tag" '{title:$t, description:"First milestone", due_on:"2027-01-31T00:00:00Z"}')"
  m1=$(num)
  wr 201 admin POST "/repos/$R/milestones" "$(j --arg t "Milestone two $tag" '{title:$t, state:"open"}')"
  m2=$(num)

  note "[$tag] create: as each kind of author"
  wr 201 bravo POST "/repos/$R/issues" "$(j --arg t "Bravo's issue ($tag)" --argjson m "$m1" --arg l "cap-a-$tag" '{title:$t, body:"Opened by a collaborator with write.\n\nMentions @ghtwin-admin.", labels:["bug", $l], assignees:["ghtwin-bravo"], milestone:$m}')"
  n1=$(num)
  id1=$(idof)
  wr 201,403,404 charlie POST "/repos/$R/issues" "$(j --arg t "Charlie's issue ($tag)" '{title:$t, body:"Opened by a flagged non-member."}')"
  n2=$(num)
  wr 201 admin POST "/repos/$R/issues" "$(j --arg t "Admin's bare issue ($tag)" '{title:$t}')"
  n3=$(num)
  # an assignee who can't be assigned refuses the whole issue
  # (20261203T151350Z-issues-rest 015, which so made none and read issue 0 after)
  wr 422 bravo POST "/repos/$R/issues" "$(j --arg t "Auto label, bad assignee ($tag)" --argjson m "$m2" --arg l "cap-new-$tag" '{title:$t, body:"A label that does not exist yet and an assignee who cannot be assigned.", labels:[$l], assignees:["ghtwin-charlie"], milestone:$m}')"
  wr 201 bravo POST "/repos/$R/issues" "$(j --arg t "Auto label ($tag)" --argjson m "$m2" --arg l "cap-new-$tag" '{title:$t, body:"A label that does not exist yet.", labels:[$l], milestone:$m}')"
  n4=$(num)
  wr 201 admin POST "/repos/$R/issues" "$(j --arg t "Two assignees ($tag)" '{title:$t, body:"x", assignees:["ghtwin-admin","ghtwin-bravo"], labels:["bug","good first issue"]}')"
  n5=$(num)
  wr 201 admin POST "/repos/$R/issues" "$(j --arg t "To close as completed ($tag)" '{title:$t}')"
  n6=$(num)
  id6=$(idof)
  wr 201 admin POST "/repos/$R/issues" "$(j --arg t "To close by bravo ($tag)" '{title:$t}')"
  n7=$(num)
  id7=$(idof)
  show "$n1"
  show "$n2"
  show "$n4"
  if [ "$ALPHA" = 1 ]; then
    note "[$tag] alpha, a member with read: opens an issue, is refused the rest"
    wr 201 alpha POST "/repos/$R/issues" "$(j --arg t "Alpha's issue ($tag)" '{title:$t, body:"Opened by a member with read.", labels:["bug"], assignees:["ghtwin-bravo"]}')"
    na=$(num)
    wr 200 alpha PATCH "/repos/$R/issues/$na" '{"title":"Alpha'"'"'s issue, retitled by its author"}'
    wr 200,403,404 alpha PATCH "/repos/$R/issues/$n1" '{"title":"alpha edits bravo'"'"'s issue"}'
    wr 200,403,404 alpha PATCH "/repos/$R/issues/$n1" '{"state":"closed"}'
    wr 200 alpha PATCH "/repos/$R/issues/$na" '{"state":"closed"}'
    wr 200 alpha PATCH "/repos/$R/issues/$na" '{"state":"open"}'
    wr 204,403,404 alpha PUT "/repos/$R/issues/$n1/lock" '{}'
    wr 200,403,404 alpha POST "/repos/$R/issues/$n1/labels" '{"labels":["bug"]}'
    wr 201,403,404 alpha POST "/repos/$R/issues/$n1/assignees" '{"assignees":["ghtwin-alpha"]}'
    wr 201,403,404 alpha POST "/repos/$R/labels" '{"name":"alpha-label"}'
    wr 201,403,404 alpha POST "/repos/$R/milestones" '{"title":"alpha milestone"}'
    wr 201 alpha POST "/repos/$R/issues/$n1/comments" '{"body":"A comment by a member with read."}'
    ca=$(idof)
    wr 200,403,404 alpha PATCH "/repos/$R/issues/comments/$ca" '{"body":"alpha edits her own comment"}'
    wr 201 alpha POST "/repos/$R/issues/$n1/reactions" '{"content":"eyes"}'
    rd 200 alpha GET "/repos/$R/issues"
    rd 200 alpha GET "/repos/$R/issues/$n1"
    rd 200 alpha GET "/repos/$R/issues/$n1/comments"
    rd 200 alpha GET "/repos/$R/issues/$n1/events"
    rd 200 alpha GET "/repos/$R/issues/$n1/timeline"
    rd 200 alpha GET "/repos/$R/labels"
    rd 200 alpha GET "/repos/$R/assignees"
    rd 204,404 alpha GET "/repos/$R/assignees/ghtwin-alpha"
    rd 200 alpha GET "/orgs/$O/issue-types"
    rd 200 alpha GET "/orgs/$O/issues?filter=all&state=all&per_page=5"
    rd 200 alpha GET "/user/issues?state=all&per_page=5"
    wr 204 alpha DELETE "/repos/$R/issues/comments/$ca"
  fi

  note "[$tag] create: refusals and validation"
  wr 422 bravo POST "/repos/$R/issues" '{}'
  wr 422 bravo POST "/repos/$R/issues" '{"title":""}'
  wr 422 bravo POST "/repos/$R/issues" '{"title":"x","milestone":9999}'
  wr 422 bravo POST "/repos/$R/issues" '{"title":["not","a","string"]}'
  wr 401 anon POST "/repos/$R/issues" '{"title":"anon"}'
  wr 404 charlie POST "/repos/$O/private-sandbox/issues" '{"title":"charlie"}'
  wr 401,404 anon POST "/repos/$O/private-sandbox/issues" '{"title":"anon"}'
  wr 404 bravo POST "/repos/$R-no-such/issues" '{"title":"x"}'

  note "[$tag] edit: each field, and its bump"
  wr 200 bravo PATCH "/repos/$R/issues/$n1" '{"title":"Bravo'"'"'s issue, retitled"}'
  show "$n1"
  wr 200 bravo PATCH "/repos/$R/issues/$n1" '{"body":"Edited body."}'
  show "$n1"
  wr 200 bravo PATCH "/repos/$R/issues/$n1" '{"body":"Edited body."}'
  show "$n1"
  wr 200 bravo PATCH "/repos/$R/issues/$n1" '{"labels":["bug"]}'
  show "$n1"
  wr 200 bravo PATCH "/repos/$R/issues/$n1" '{"assignees":["ghtwin-admin"]}'
  show "$n1"
  wr 200 bravo PATCH "/repos/$R/issues/$n1" "$(j --argjson m "$m2" '{milestone:$m}')"
  show "$n1"
  wr 200 bravo PATCH "/repos/$R/issues/$n1" '{"milestone":null}'
  show "$n1"
  wr 200 charlie PATCH "/repos/$R/issues/$n2" '{"title":"Charlie'"'"'s issue, retitled by its author"}'
  wr 200,403,404 charlie PATCH "/repos/$R/issues/$n1" '{"title":"charlie edits bravo'"'"'s issue"}'
  wr 401 anon PATCH "/repos/$R/issues/$n1" '{"title":"anon"}'
  wr 200 bravo PATCH "/repos/$R/issues/$n1" '{"state":"bogus"}' # taken, and ignored (049)
  wr 422 bravo PATCH "/repos/$R/issues/$n1" '{"title":""}'
  wr 422 bravo PATCH "/repos/$R/issues/$n1" '{"milestone":9999}'
  wr 404 bravo PATCH "/repos/$R/issues/9999" '{"title":"x"}'

  note "[$tag] state: close with each reason, reopen"
  wr 200 admin PATCH "/repos/$R/issues/$n3" '{"state":"closed"}'
  show "$n3"
  wr 200 admin PATCH "/repos/$R/issues/$n4" '{"state":"closed","state_reason":"not_planned"}'
  show "$n4"
  wr 200 admin PATCH "/repos/$R/issues/$n5" '{"state":"closed","state_reason":"duplicate"}'
  show "$n5"
  wr 200 admin PATCH "/repos/$R/issues/$n6" '{"state":"closed","state_reason":"completed"}'
  show "$n6"
  wr 200 bravo PATCH "/repos/$R/issues/$n7" '{"state":"closed"}'
  wr 200 admin PATCH "/repos/$R/issues/$n5" '{"state":"closed","state_reason":"not_planned"}'
  show "$n5"
  wr 200 admin PATCH "/repos/$R/issues/$n3" '{"state":"open"}'
  show "$n3"
  wr 200 admin PATCH "/repos/$R/issues/$n4" '{"state":"open","state_reason":"reopened"}'
  show "$n4"
  wr 200 charlie PATCH "/repos/$R/issues/$n2" '{"state":"closed"}'
  show "$n2"
  wr 200,403,404 charlie PATCH "/repos/$R/issues/$n2" '{"state":"open"}'
  wr 422 admin PATCH "/repos/$R/issues/$n3" '{"state":"closed","state_reason":"bogus"}'
  wr 200 admin PATCH "/repos/$R/issues/$n3" '{"state":"closed"}'

  note "[$tag] lock and unlock"
  wr 204 admin PUT "/repos/$R/issues/$n1/lock" '{"lock_reason":"off-topic"}'
  show "$n1"
  wr 201,403,404 charlie POST "/repos/$R/issues/$n1/comments" '{"body":"charlie on a locked issue"}'
  wr 201 bravo POST "/repos/$R/issues/$n1/comments" '{"body":"a collaborator comments on a locked issue"}'
  wr 422 admin PUT "/repos/$R/issues/$n1/lock" '{"lock_reason":"bogus"}'
  wr 204 admin PUT "/repos/$R/issues/$n1/lock" '{"lock_reason":"too heated"}'
  show "$n1"
  wr 204 admin DELETE "/repos/$R/issues/$n1/lock"
  show "$n1"
  wr 204 admin DELETE "/repos/$R/issues/$n1/lock"
  wr 204 bravo PUT "/repos/$R/issues/$n1/lock" '{}'
  show "$n1"
  wr 204 admin DELETE "/repos/$R/issues/$n1/lock"
  wr 204,403,404 charlie PUT "/repos/$R/issues/$n1/lock" '{}'
  wr 401 anon PUT "/repos/$R/issues/$n1/lock" '{}'
  wr 404 admin PUT "/repos/$R/issues/9999/lock" '{}'

  note "[$tag] comments"
  wr 201 bravo POST "/repos/$R/issues/$n1/comments" '{"body":"A comment by a collaborator."}'
  c1=$(idof)
  show "$n1"
  wr 201,403,404 charlie POST "/repos/$R/issues/$n1/comments" '{"body":"A comment by a flagged non-member."}'
  c2=$(idof)
  wr 201 admin POST "/repos/$R/issues/$n1/comments" '{"body":"A comment by the owner, mentioning @ghtwin-bravo."}'
  c3=$(idof)
  wr 201 admin POST "/repos/$R/issues/$n3/comments" '{"body":"first on the closed issue"}'
  wr 201 bravo POST "/repos/$R/issues/$n3/comments" '{"body":"second on the closed issue"}'
  show "$n3"
  rd 200 admin GET "/repos/$R/issues/comments/$c1"
  rd 200 charlie GET "/repos/$R/issues/comments/$c1"
  rd 200 anon GET "/repos/$R/issues/comments/$c1"
  rd 404 admin GET "/repos/$R/issues/comments/99999999999"
  wr 200 bravo PATCH "/repos/$R/issues/comments/$c1" '{"body":"An edited comment."}'
  show "$n1"
  wr 200,403,404 charlie PATCH "/repos/$R/issues/comments/$c1" '{"body":"charlie edits bravo"}'
  wr 200 admin PATCH "/repos/$R/issues/comments/$c3" '{"body":"The owner edits their comment."}'
  wr 422 bravo PATCH "/repos/$R/issues/comments/$c1" '{"body":""}'
  wr 422 bravo POST "/repos/$R/issues/$n1/comments" '{"body":""}'
  wr 404 bravo POST "/repos/$R/issues/9999/comments" '{"body":"x"}'
  wr 401 anon POST "/repos/$R/issues/$n1/comments" '{"body":"x"}'
  rd 200 admin GET "/repos/$R/issues/$n1/comments"
  rd 200 charlie GET "/repos/$R/issues/$n1/comments"
  rd 200 admin GET "/repos/$R/issues/$n1/comments?per_page=2"
  link admin next
  rd 200 admin GET "/repos/$R/issues/$n1/comments?since=2099-01-01T00:00:00Z"
  rd 422 admin GET "/repos/$R/issues/$n1/comments?since=bogus"
  rd 404 admin GET "/repos/$R/issues/9999/comments"
  rd 200 admin GET "/repos/$R/issues/comments"
  rd 200 admin GET "/repos/$R/issues/comments?sort=created&direction=asc"
  rd 200 admin GET "/repos/$R/issues/comments?sort=updated&direction=desc&per_page=2"
  link admin next
  rd 200 admin GET "/repos/$R/issues/comments?since=2099-01-01T00:00:00Z"
  rd 200 bravo GET "/repos/$R/issues/comments"
  rd 200 anon GET "/repos/$R/issues/comments?per_page=2"
  wr 200,204,201,404 admin PUT "/repos/$R/issues/comments/$c1/pin"
  rd 200 admin GET "/repos/$R/issues/comments/$c1"
  wr 204,200,404 admin DELETE "/repos/$R/issues/comments/$c1/pin"
  wr 200,204,403,404 charlie PUT "/repos/$R/issues/comments/$c1/pin"
  wr 204 bravo DELETE "/repos/$R/issues/comments/$c3"
  wr 404 bravo DELETE "/repos/$R/issues/comments/$c3"
  show "$n1"
  wr 204,403,404 charlie DELETE "/repos/$R/issues/comments/$c1"
  if [ "$c2" != 0 ]; then wr 204 charlie DELETE "/repos/$R/issues/comments/$c2"; fi
  wr 201 bravo POST "/repos/$R/issues/$n1/comments" '{"body":"A comment that stays, for the reactions."}'
  c1=$(idof)

  note "[$tag] issue labels"
  wr 200 admin POST "/repos/$R/issues/$n3/labels" "$(j --arg l "cap-a-$tag" '{labels:["bug", $l]}')"
  show "$n3"
  wr 200 admin PUT "/repos/$R/issues/$n3/labels" '{"labels":["documentation"]}'
  show "$n3"
  wr 200 admin DELETE "/repos/$R/issues/$n3/labels/documentation"
  wr 404 admin DELETE "/repos/$R/issues/$n3/labels/not-a-label"
  wr 200 admin POST "/repos/$R/issues/$n3/labels" '{"labels":["question","wontfix"]}'
  rd 200 admin GET "/repos/$R/issues/$n3/labels"
  rd 200,422 anon GET "/repos/$R/issues/$n3/labels?per_page=1" # 144: a 422, "Could not resolve to a node"
  wr 200,204 admin DELETE "/repos/$R/issues/$n3/labels"
  show "$n3"
  wr 200,403,404 charlie POST "/repos/$R/issues/$n3/labels" '{"labels":["bug"]}'
  wr 422 admin POST "/repos/$R/issues/$n3/labels" '{"labels":"bug"}'
  wr 404 admin POST "/repos/$R/issues/9999/labels" '{"labels":["bug"]}'
  wr 401 anon POST "/repos/$R/issues/$n3/labels" '{"labels":["bug"]}'

  note "[$tag] repository labels"
  wr 201 admin POST "/repos/$R/labels" "$(j --arg n "cap-tmp-$tag" '{name:$n, color:"ededed"}')"
  wr 422 admin POST "/repos/$R/labels" "$(j --arg n "cap-tmp-$tag" '{name:$n, color:"ededed"}')"
  wr 422 admin POST "/repos/$R/labels" '{"name":"bad-color","color":"nothex"}'
  wr 403,404 charlie POST "/repos/$R/labels" '{"name":"charlie"}'
  rd 200 admin GET "/repos/$R/labels/cap-tmp-$tag"
  rd 200 anon GET "/repos/$R/labels/cap-tmp-$tag"
  rd 404 admin GET "/repos/$R/labels/not-a-label"
  wr 200 admin PATCH "/repos/$R/labels/cap-tmp-$tag" "$(j --arg n "cap-tmp-$tag-renamed" '{new_name:$n, color:"c5def5", description:"renamed"}')"
  rd 200 admin GET "/repos/$R/labels?per_page=3"
  link admin next
  rd 200 charlie GET "/repos/$R/labels"
  rd 200 admin GET "/repos/$R/labels?per_page=101"
  wr 204 admin DELETE "/repos/$R/labels/cap-tmp-$tag-renamed"
  wr 404 admin DELETE "/repos/$R/labels/cap-tmp-$tag-renamed"
  rd 200 admin GET "/repos/$R/milestones/$m1/labels"

  note "[$tag] assignees"
  rd 200 admin GET "/repos/$R/assignees"
  rd 200 charlie GET "/repos/$R/assignees"
  rd 200 anon GET "/repos/$R/assignees"
  rd 204 bravo GET "/repos/$R/assignees/ghtwin-bravo"
  rd 404 bravo GET "/repos/$R/assignees/ghtwin-charlie"
  rd 404 bravo GET "/repos/$R/assignees/no-such-user-ghtwin"
  rd 204 bravo GET "/repos/$R/issues/$n3/assignees/ghtwin-admin"
  rd 404 bravo GET "/repos/$R/issues/$n3/assignees/ghtwin-charlie"
  wr 201 admin POST "/repos/$R/issues/$n3/assignees" '{"assignees":["ghtwin-bravo","ghtwin-admin"]}'
  show "$n3"
  wr 200 admin DELETE "/repos/$R/issues/$n3/assignees" '{"assignees":["ghtwin-bravo"]}'
  show "$n3"
  wr 404 admin POST "/repos/$R/issues/$n3/assignees" '{"assignees":["ghtwin-charlie"]}' # who can't be assigned (180)
  wr 201,403,404 charlie POST "/repos/$R/issues/$n3/assignees" '{"assignees":["ghtwin-charlie"]}'
  wr 404 admin POST "/repos/$R/issues/9999/assignees" '{"assignees":["ghtwin-bravo"]}'
  wr 200 admin DELETE "/repos/$R/issues/$n3/assignees" '{"assignees":["ghtwin-admin"]}'

  note "[$tag] reactions"
  wr 201 bravo POST "/repos/$R/issues/$n1/reactions" '{"content":"+1"}'
  rx=$(idof)
  wr 200 bravo POST "/repos/$R/issues/$n1/reactions" '{"content":"+1"}'
  wr 201,403,404 charlie POST "/repos/$R/issues/$n1/reactions" '{"content":"heart"}'
  rx2=$(idof)
  wr 201 admin POST "/repos/$R/issues/$n1/reactions" '{"content":"rocket"}'
  wr 422 admin POST "/repos/$R/issues/$n1/reactions" '{"content":"bogus"}'
  wr 404 admin POST "/repos/$R/issues/9999/reactions" '{"content":"+1"}'
  wr 401 anon POST "/repos/$R/issues/$n1/reactions" '{"content":"+1"}'
  show "$n1"
  rd 200 admin GET "/repos/$R/issues/$n1/reactions"
  rd 200 anon GET "/repos/$R/issues/$n1/reactions?content=heart"
  rd 200 admin GET "/repos/$R/issues/$n1/reactions?per_page=1"
  rd 200 admin GET "/repos/$R/issues/$n1/reactions?content=bogus" # every reaction (196)
  wr 404,403 charlie DELETE "/repos/$R/issues/$n1/reactions/$rx"
  wr 204 bravo DELETE "/repos/$R/issues/$n1/reactions/$rx"
  wr 404 bravo DELETE "/repos/$R/issues/$n1/reactions/$rx"
  if [ "$rx2" != 0 ]; then wr 204 charlie DELETE "/repos/$R/issues/$n1/reactions/$rx2"; fi
  wr 201 bravo POST "/repos/$R/issues/comments/$c1/reactions" '{"content":"laugh"}'
  crx=$(idof)
  wr 201 admin POST "/repos/$R/issues/comments/$c1/reactions" '{"content":"hooray"}'
  rd 200 admin GET "/repos/$R/issues/comments/$c1/reactions"
  rd 200 anon GET "/repos/$R/issues/comments/$c1"
  wr 204 bravo DELETE "/repos/$R/issues/comments/$c1/reactions/$crx"

  note "[$tag] events other actors cause: a rename, mentions, cross-references, a commit that refers to an issue"
  wr 200 admin PATCH "/repos/$R/issues/$n3" "$(j --arg t "Admin's bare issue, renamed ($tag)" '{title:$t}')"
  wr 200 bravo PATCH "/repos/$R/issues/$n3" "$(j --arg t "Admin's bare issue, renamed by bravo ($tag)" '{title:$t}')"
  wr 201 bravo POST "/repos/$R/issues/$n3/comments" "$(j --arg b "Mentions @ghtwin-admin, and refers to #$n1." '{body:$b}')"
  wr 201 admin POST "/repos/$R/issues" "$(j --arg t "Cross reference ($tag)" --arg b "Refers to #$n1 and to $R#$n3." '{title:$t, body:$b}')"
  nx=$(num)
  wr 201 admin POST "/repos/$R/issues/$nx/comments" "$(j --arg b "A comment that refers to #$n1 and mentions @ghtwin-bravo." '{body:$b}')"
  wr 200 bravo PATCH "/repos/$R/issues/$nx" "$(j --arg b "Refers to #$n1, edited by bravo, and mentions @ghtwin-admin." '{body:$b}')"
  wr 201 admin PUT "/repos/$R/contents/cap-$tag.txt" "$(j --arg m "Fix #$n1 in a commit on the default branch" --arg c "$(printf 'capture %s\n' "$tag" | base64 | tr -d '\n')" '{message:$m, content:$c}')"
  show "$n1"
  rd 200 admin GET "/repos/$R/issues/$n1/events"
  rd 200 admin GET "/repos/$R/issues/$n1/timeline"
  rd 200 admin GET "/repos/$R/issues/$n3/events"
  rd 200 bravo GET "/repos/$R/issues/$n3/timeline"
  rd 200 charlie GET "/repos/$R/issues/$n3/events"

  note "[$tag] events and the timeline"
  rd 200 admin GET "/repos/$R/issues/events?per_page=5"
  ev=$(last -r '.[0].id // 0')
  rd 200 admin GET "/repos/$R/issues/events/$ev"
  rd 404 anon GET "/repos/$R/issues/events/$ev" # 209
  rd 404 admin GET "/repos/$R/issues/events/99999999999"
  rd 200 bravo GET "/repos/$R/issues/events?per_page=100"
  rd 200 admin GET "/repos/$R/issues/$n1/events"
  rd 200 charlie GET "/repos/$R/issues/$n3/events"
  rd 200 admin GET "/repos/$R/issues/$n1/events?per_page=2&page=2"
  rd 404 admin GET "/repos/$R/issues/9999/events"
  rd 200 admin GET "/repos/$R/issues/$n1/timeline"
  rd 200 anon GET "/repos/$R/issues/$n3/timeline"
  rd 200 admin GET "/repos/$R/issues/$n1/timeline?per_page=3&page=2"
  rd 200 admin GET "/repos/$R/issues/$n4/timeline"
  rd 404 admin GET "/repos/$R/issues/9999/timeline"
  # since is no documented parameter of the events lists: what GitHub does with it
  rd 200 admin GET "/repos/$R/issues/$n1/events?since=2099-01-01T00:00:00Z"
  rd 200 admin GET "/repos/$R/issues/$n1/events?since=2000-01-01T00:00:00Z&per_page=2"
  rd 200 admin GET "/repos/$R/issues/events?since=2099-01-01T00:00:00Z"
  rd 200 admin GET "/repos/$R/issues/$n1/timeline?since=2099-01-01T00:00:00Z"
  rd 200 anon GET "/repos/$R/issues/$n1/events?per_page=3"
  rd 200 anon GET "/repos/$R/issues/events?per_page=3"
  rd 200 bravo GET "/repos/$R/issues/$n3/events?per_page=2&page=2"

  if [ "$READER_APP" = 1 ]; then
    note "[$tag] the reader App's installation: reads, and the writes it is refused"
    rd 200 reader-app GET "/repos/$R/issues?state=all&per_page=3"
    rd 200 reader-app GET "/repos/$R/issues/$n1"
    rd 200 reader-app GET "/repos/$R/issues/$n1/comments"
    rd 200 reader-app GET "/repos/$R/issues/comments/$c1"
    rd 200 reader-app GET "/repos/$R/issues/$n1/events"
    rd 200 reader-app GET "/repos/$R/issues/$n1/timeline"
    rd 200 reader-app GET "/repos/$R/issues/$n1/labels"
    rd 200 reader-app GET "/repos/$R/labels"
    rd 200 reader-app GET "/repos/$R/milestones"
    rd 200 reader-app GET "/repos/$R/assignees"
    rd 200 reader-app GET "/repos/$R/issues/$n1/reactions"
    rd 200 reader-app GET "/repos/$R/issues/$n3/dependencies/blocked_by"
    rd 200 reader-app GET "/repos/$R/issues/$n1/dependencies/blocking"
    rd 200 reader-app GET "/repos/$R/issues/$n1/sub_issues"
    rd 404 reader-app GET "/repos/$R/issues/$n6/parent" # it has none until the next step
    rd 200,404 reader-app GET "/orgs/$O/issue-types"
    rd 200,403,404 reader-app GET "/orgs/$O/issues?filter=all&state=all&per_page=3"
    rd 200,403 reader-app GET "/search/issues?q=repo:$R+is:issue&per_page=3"
    wr 403 reader-app POST "/repos/$R/issues" '{"title":"reader app"}'
    wr 403 reader-app PATCH "/repos/$R/issues/$n1" '{"title":"reader app"}'
    wr 403 reader-app POST "/repos/$R/issues/$n1/comments" '{"body":"reader app"}'
    wr 403 reader-app POST "/repos/$R/labels" '{"name":"reader-app"}'
    wr 403 reader-app POST "/repos/$R/issues/$n1/reactions" '{"content":"+1"}'
    wr 403 reader-app PUT "/repos/$R/issues/$n1/lock" '{}'
  fi

  note "[$tag] sub-issues and dependencies"
  wr 201 admin POST "/repos/$R/issues/$n1/sub_issues" "$(j --argjson s "$id6" '{sub_issue_id:$s}')"
  wr 201 admin POST "/repos/$R/issues/$n1/sub_issues" "$(j --argjson s "$id7" '{sub_issue_id:$s}')"
  wr 422 admin POST "/repos/$R/issues/$n1/sub_issues" "$(j --argjson s "$id7" '{sub_issue_id:$s}')"
  wr 422 admin POST "/repos/$R/issues/$n1/sub_issues" "$(j --argjson s "$id1" '{sub_issue_id:$s}')"
  rd 200 admin GET "/repos/$R/issues/$n1/sub_issues"
  rd 200 anon GET "/repos/$R/issues/$n1/sub_issues?per_page=1"
  rd 200 admin GET "/repos/$R/issues/$n6/parent"
  rd 404,200 admin GET "/repos/$R/issues/$n1/parent"
  show "$n1"
  wr 200 admin PATCH "/repos/$R/issues/$n1/sub_issues/priority" "$(j --argjson s "$id7" --argjson a "$id6" '{sub_issue_id:$s, before_id:$a}')"
  rd 200 admin GET "/repos/$R/issues/$n1/sub_issues"
  wr 403,404 charlie POST "/repos/$R/issues/$n1/sub_issues" "$(j --argjson s "$id6" '{sub_issue_id:$s}')"
  wr 200 admin DELETE "/repos/$R/issues/$n1/sub_issue" "$(j --argjson s "$id6" '{sub_issue_id:$s}')"
  wr 404,422 admin DELETE "/repos/$R/issues/$n1/sub_issue" "$(j --argjson s "$id6" '{sub_issue_id:$s}')"
  wr 200 admin DELETE "/repos/$R/issues/$n1/sub_issue" "$(j --argjson s "$id7" '{sub_issue_id:$s}')"
  wr 201 admin POST "/repos/$R/issues/$n3/dependencies/blocked_by" "$(j --argjson s "$id1" '{issue_id:$s}')"
  rd 200 admin GET "/repos/$R/issues/$n3/dependencies/blocked_by"
  rd 200 admin GET "/repos/$R/issues/$n1/dependencies/blocking"
  rd 200 bravo GET "/repos/$R/issues/$n1/dependencies/blocking"
  rd 200 charlie GET "/repos/$R/issues/$n1/dependencies/blocking"
  rd 200 anon GET "/repos/$R/issues/$n1/dependencies/blocking"
  show "$n3"
  wr 422 admin POST "/repos/$R/issues/$n3/dependencies/blocked_by" "$(j --argjson s "$id1" '{issue_id:$s}')"
  wr 403,404 charlie POST "/repos/$R/issues/$n3/dependencies/blocked_by" "$(j --argjson s "$id6" '{issue_id:$s}')"
  wr 200 admin DELETE "/repos/$R/issues/$n3/dependencies/blocked_by/$id1"
  wr 200 admin DELETE "/repos/$R/issues/$n3/dependencies/blocked_by/$id1" # again, the same 200 (244)

  note "[$tag] issue types"
  rd 200 admin GET "/orgs/$O/issue-types"
  rd 200,404 bravo GET "/orgs/$O/issue-types"
  rd 200,404 charlie GET "/orgs/$O/issue-types"
  rd 401 anon GET "/orgs/$O/issue-types" # 249
  rd 200,404 admin GET "/repos/$R/issue-types"
  rd 200,404 anon GET "/repos/$R/issue-types"
  rd 403 admin GET "/user/issue-types" # "Must have admin rights to Repository." (252, 253)
  rd 403 bravo GET "/user/issue-types"
  wr 200,201 admin POST "/orgs/$O/issue-types" "$(j --arg n "Cap type $tag" '{name:$n, is_enabled:true, description:"A capture issue type", color:"blue"}')"
  idT=$(idof)
  wr 403,404 bravo POST "/orgs/$O/issue-types" '{"name":"bravo type","is_enabled":true}'
  wr 422 admin POST "/orgs/$O/issue-types" '{"name":""}'
  wr 200 admin PUT "/orgs/$O/issue-types/$idT" "$(j --arg n "Cap type $tag" '{name:$n, is_enabled:true, description:"Described again", color:"green"}')"
  rd 200 admin GET "/orgs/$O/issue-types"
  wr 200 admin PATCH "/repos/$R/issues/$n3" "$(j --arg n "Cap type $tag" '{type:$n}')"
  show "$n3"
  rd 200 admin GET "/repos/$R/issues?type=*&state=all"
  rd 200 admin GET "/repos/$R/issues?type=none&state=all&per_page=1"
  wr 200 admin PATCH "/repos/$R/issues/$n3" '{"type":null}'
  wr 204 admin DELETE "/orgs/$O/issue-types/$idT"
  wr 404 admin DELETE "/orgs/$O/issue-types/$idT"

  note "[$tag] milestones"
  rd 200 admin GET "/repos/$R/milestones"
  rd 200 charlie GET "/repos/$R/milestones?state=all&sort=completeness&direction=desc"
  rd 200 anon GET "/repos/$R/milestones?sort=due_on&direction=asc&per_page=1"
  rd 200 admin GET "/repos/$R/milestones/$m1"
  rd 200 anon GET "/repos/$R/milestones/$m2"
  rd 404 admin GET "/repos/$R/milestones/9999"
  wr 422 admin POST "/repos/$R/milestones" "$(j --arg t "Milestone one $tag" '{title:$t}')"
  wr 422 admin POST "/repos/$R/milestones" '{"title":"bad date","due_on":"bogus"}'
  wr 403,404 charlie POST "/repos/$R/milestones" '{"title":"charlie"}'
  wr 200 admin PATCH "/repos/$R/milestones/$m2" "$(j --arg t "Milestone two, renamed $tag" '{title:$t, description:"Renamed", due_on:"2027-02-28T00:00:00Z", state:"closed"}')"
  rd 200 admin GET "/repos/$R/milestones?state=closed"
  wr 200 admin PATCH "/repos/$R/milestones/$m2" '{"state":"open"}'
  show "$n4"
  wr 204 admin DELETE "/repos/$R/milestones/$m2"
  wr 404 admin DELETE "/repos/$R/milestones/$m2"
  show "$n4"
  rd 404 admin GET "/repos/$R/milestones/$m2"

  note "[$tag] list: states, sorts, filters"
  for p in admin bravo charlie; do
    rd 200 $p GET "/repos/$R/issues"
  done
  rd 200 anon GET "/repos/$R/issues"
  rd 200 admin GET "/repos/$R/issues?state=closed"
  rd 200 admin GET "/repos/$R/issues?state=all"
  rd 422 admin GET "/repos/$R/issues?state=bogus"
  for q in "sort=created&direction=asc" "sort=updated&direction=asc" "sort=comments" "sort=comments&direction=asc" "sort=bogus" \
    "labels=bug" "labels=bug,cap-a-$tag" "labels=not-a-label" "milestone=none" "milestone=*" "milestone=$m1" "milestone=9999" \
    "assignee=none" "assignee=*" "assignee=ghtwin-bravo" "creator=ghtwin-charlie" "creator=ghtwin-bravo" "mentioned=ghtwin-admin" \
    "since=2099-01-01T00:00:00Z" "since=bogus" "per_page=101" "per_page=0" "page=99"; do
    rd 200,422,404 admin GET "/repos/$R/issues?state=all&$q"
  done
  rd 200 anon GET "/repos/$R/issues?state=all&labels=bug"
  note "[$tag] list: paging with the Link header"
  rd 200 admin GET "/repos/$R/issues?state=all&per_page=3"
  link admin next
  link admin next
  link admin prev
  link admin last
  link admin first
  rd 200 anon GET "/repos/$R/issues?state=all&per_page=3&page=2"

  note "[$tag] get: as each viewer"
  for p in admin bravo charlie anon; do
    rd 200 $p GET "/repos/$R/issues/$n1"
  done
  rd 404 admin GET "/repos/$R/issues/9999"
  rd 404 admin GET "/repos/$R/issues/0"
  rd 404 charlie GET "/repos/$O/private-sandbox/issues/1"
  rd 404 anon GET "/repos/$R-no-such/issues/1"

  note "[$tag] list: across repositories"
  rd 200 admin GET "/issues?filter=all&state=all&per_page=5"
  rd 200 bravo GET "/issues?filter=assigned&state=all&per_page=5"
  rd 200 bravo GET "/issues?filter=created&state=all&per_page=5"
  rd 200 admin GET "/issues?filter=mentioned&state=all&per_page=5"
  rd 200 bravo GET "/issues?filter=all&labels=bug&state=all&per_page=5&sort=comments"
  rd 422 admin GET "/issues?filter=bogus"
  rd 401 anon GET "/issues"
  rd 200 admin GET "/user/issues?state=all&per_page=5"
  rd 200 charlie GET "/user/issues?state=all&per_page=5"
  rd 401 anon GET "/user/issues"
  rd 200 admin GET "/orgs/$O/issues?filter=all&state=all&per_page=5"
  rd 200,404 bravo GET "/orgs/$O/issues?filter=all&state=all&per_page=5"
  rd 200,404 charlie GET "/orgs/$O/issues?filter=all&state=all&per_page=5"
  rd 404,401 anon GET "/orgs/$O/issues"

  note "[$tag] search (the index lags writes)"
  rd 200 admin GET "/search/issues?q=repo:$R+is:issue&per_page=3"
  rd 200 charlie GET "/search/issues?q=repo:$R+is:open+label:bug&sort=comments"
  rd 200 anon GET "/search/issues?q=repo:$R+author:ghtwin-bravo&order=asc"
  rd 422 admin GET "/search/issues"
  rd 200 admin GET "/search/labels?repository_id=$REPO_ID&q=cap&per_page=2"
  rd 200 anon GET "/search/labels?repository_id=$REPO_ID&q=bug"
  rd 422 admin GET "/search/labels?q=bug"
}

# Anonymous callers get 60 requests an hour for the whole machine, and a pass
# has about 36 anonymous steps: PASS=a then PASS=b an hour apart gives each its
# own hour (ANON_BUDGET, default 36); both in one run splits one hour 36 and 24,
# and what the second pass can't ask is skipped, not failed.
if [ "$PASS" = both ]; then
  echo "PASS=both: the passes share one hour's 60 anonymous requests, so the second skips some anonymous steps; PASS=a, then PASS=b an hour later, does not" >&2
fi
if [ "$PASS" != b ]; then pass 2022-11-28 a "${ANON_BUDGET:-36}"; fi
if [ "$PASS" != a ]; then pass 2026-03-10 b "${ANON_BUDGET:-$([ "$PASS" = both ] && echo 24 || echo 36)}"; fi

echo "captured $CAPTURE_DIR; $BAD unexpected statuses; $WRITES writes at one every ${WRITE_GAP}s (PASS=$PASS)" >&2
