#!/usr/bin/env bash
# What a webhook is told of branches and tags made, moved, renamed and
# deleted, by the API and by git.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "The webhook of a push"
needs owner author CAPTURE_HOOK_URL
budget 176 58
creates "about 7 branches, 5 tags, a note's ref and a webhook"
start
move() { # <branch> <sha>: by force
  ask author PATCH "$R/git/refs/heads/$1" "$(j --arg s "$2" '{sha: $s, force: true}')"
}
make_ref() { # <full ref> <sha>
  ask author POST "$R/git/refs" "$(j --arg r "$1" --arg s "$2" '{ref: $r, sha: $s}')"
  [ "$CAPTURE_STATUS" != 201 ] || undo owner DELETE "$R/git/$1"
}
UPDATE='mutation Refs($i: UpdateRefsInput!) { updateRefs(input: $i) { clientMutationId } }'
ZERO=0000000000000000000000000000000000000000

step base "" "a webhook, and a branch"
hook push create delete || exit 0
branch author refs || exit 0
ONE=$BRANCH
askq owner 'query Id($o: String!, $n: String!) { repository(owner: $o, name: $n) { id } }' "$(j --arg o "$O" --arg n "$CAPTURE_REPO" '{o: $o, n: $n}')"
REPO_ID=$(last -r .data.repository.id)

step a "W50 W51 W57" "a commit on it, then a branch made at that commit, which the default branch hasn't"
put_file author "$ONE" "$TAG/one.txt" one; must 201 200 || exit 0
FIRST=$SHA
branch author refs-second "$FIRST" || exit 0
TWO=$BRANCH
ask author GET "$R/compare/main...$TWO"

step b "W94 W203" "a test push after a push to a branch that isn't the default one"
ask owner POST "$R/hooks/$HOOK/tests"

step c "W56 W60" "a commit dropped by a force push and pushed again, then a history with nothing in common"
put_file author "$TWO" "$TAG/two.txt" two; must 201 200 || exit 0
SECOND=$SHA
move "$TWO" "$FIRST"
move "$TWO" "$SECOND"
ask author GET "$R/git/commits/$FIRST"
ask author POST "$R/git/commits" "$(j --arg t "$(last -r .tree.sha)" '{message: "An orphan", tree: $t, parents: []}')"
if must 201; then move "$TWO" "$(last -r .sha)"; fi
heard

step d "W52 W53" "a lightweight tag and an annotated one, each made, moved and deleted, and a note's ref"
make_ref "refs/tags/$TAG-light" "$FIRST"
ask author PATCH "$R/git/refs/tags/$TAG-light" "$(j --arg s "$SECOND" '{sha: $s, force: true}')"
ask author DELETE "$R/git/refs/tags/$TAG-light"
ask author POST "$R/git/tags" "$(j --arg t "$TAG-full" --arg s "$FIRST" '{tag: $t, message: "Annotated", object: $s, type: "commit"}')"
if must 201; then
  make_ref "refs/tags/$TAG-full" "$(last -r .sha)"
  ask owner POST "$R/hooks/$HOOK/tests"
  ask author PATCH "$R/git/refs/tags/$TAG-full" "$(j --arg s "$SECOND" '{sha: $s, force: true}')"
  ask author DELETE "$R/git/refs/tags/$TAG-full"
fi
make_ref "refs/notes/$TAG" "$FIRST"
heard

step e "W54 W110 W200" "a branch renamed, then a test push"
ask author POST "$R/branches/$ONE/rename" "$(j --arg n "$ONE-new" '{new_name: $n}')"
[ "$CAPTURE_STATUS" != 201 ] || undo owner DELETE "$R/git/refs/heads/$ONE-new"
ask owner POST "$R/hooks/$HOOK/tests"
heard

step f "W112 W58 W201" "four tags in one write over GraphQL, then two made as two are deleted, then a test push"
four() { # <from> <to>, for the first two tags; the others the other way round
  j --arg r "$REPO_ID" --arg t "refs/tags/$TAG-t" --arg a "$1" --arg b "$2" --arg c "$3" --arg d "$4" \
    '{i: {repositoryId: $r, refUpdates: [{name: ($t + "1"), beforeOid: $a, afterOid: $b}, {name: ($t + "2"), beforeOid: $a, afterOid: $b}, {name: ($t + "3"), beforeOid: $c, afterOid: $d}, {name: ($t + "4"), beforeOid: $c, afterOid: $d}]}}'
}
askq author "$UPDATE" "$(four $ZERO "$FIRST" $ZERO "$FIRST")"
if last -e '.data.updateRefs != null' >/dev/null; then for i in 3 4; do undo owner DELETE "$R/git/refs/tags/$TAG-t$i"; done; fi
askq author "$UPDATE" "$(four "$FIRST" $ZERO "$FIRST" "$SECOND")"
ask owner POST "$R/hooks/$HOOK/tests"
heard

step g "W112 W57 W58" "by git: four tags in one push, a file renamed, and 2049 commits"
clone author || exit 1
G=$WORKTREE
for i in 5 6 7 8; do git_as author "$G" tag "$TAG-t$i"; done
git_as author "$G" push origin "$TAG-t5" "$TAG-t6" "$TAG-t7" "$TAG-t8"
if [ "$GIT_RC" = 0 ]; then
  git_as author "$G" push origin ":refs/tags/$TAG-t5" ":refs/tags/$TAG-t6" ":refs/tags/$TAG-t7" ":refs/tags/$TAG-t8"
  [ "$GIT_RC" = 0 ] || for i in 5 6 7 8; do undo owner DELETE "$R/git/refs/tags/$TAG-t$i"; done
fi
mkdir -p "$G/$TAG"
seq 1 40 >"$G/$TAG/before.txt"
git_as author "$G" add -A
git_as author "$G" commit -q -m "A file"
git_as author "$G" mv "$TAG/before.txt" "$TAG/after.txt"
git_as author "$G" commit -q -m "The file renamed"
git_as author "$G" push origin "HEAD:refs/heads/$TAG-refs-git"
if [ "$GIT_RC" = 0 ]; then
  undo owner DELETE "$R/git/refs/heads/$TAG-refs-git"
  MANY=2049
  [ -z "${CAPTURE_TWIN:-}" ] || MANY=20 # the twin takes minutes over them all
  { for i in $(seq 1 $MANY); do
      printf 'commit refs/heads/many\ncommitter Capture <capture@example.com> %d +0000\ndata 5\n%05d\n' $((1700000000 + i)) "$i"
      [ "$i" != 1 ] || printf 'from HEAD^0\n'
      printf '\n'
    done; } | git -C "$G" fast-import --quiet
  git_as author "$G" push origin "many:refs/heads/$TAG-refs-git"
fi
heard

step h "W59" "a status on a commit that eleven branches have"
askq author "$UPDATE" "$(j --arg r "$REPO_ID" --arg s "$SECOND" --arg z $ZERO --arg n "refs/heads/$TAG-many-" '{i: {repositoryId: $r, refUpdates: [range(11) | {name: ($n + (. | tostring)), beforeOid: $z, afterOid: $s}]}}')"
if last -e '.data.updateRefs != null' >/dev/null; then
  ask owner PATCH "$R/hooks/$HOOK" '{"events": ["status"]}'
  post_status author "$SECOND" success
  heard
  askq author "$UPDATE" "$(j --arg r "$REPO_ID" --arg s "$SECOND" --arg z $ZERO --arg n "refs/heads/$TAG-many-" '{i: {repositoryId: $r, refUpdates: [range(11) | {name: ($n + (. | tostring)), beforeOid: $s, afterOid: $z}]}}')"
  last -e '.data.updateRefs != null' >/dev/null || for i in $(seq 0 10); do undo owner DELETE "$R/git/refs/heads/$TAG-many-$i"; done
fi

step i "W202" "a test push to a webhook that is off"
ask owner PATCH "$R/hooks/$HOOK" '{"active": false, "events": ["push"]}'
ask owner POST "$R/hooks/$HOOK/tests"
heard
