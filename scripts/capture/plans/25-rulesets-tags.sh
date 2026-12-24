#!/usr/bin/env bash
# What a ruleset about tags holds: annotated tags moved, and signatures.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "Rulesets about tags"
needs owner author
budget 48 34
creates "2 branches, up to 8 tags and 2 rulesets about those tags"
start

tag_object() { # <name> <sha>: sets OBJECT
  ask author POST "$R/git/tags" "$(j --arg t "$1" --arg s "$2" '{tag: $t, message: "A capture tag", object: $s, type: "commit"}')"
  must 201 || return 1
  OBJECT=$(last -r .sha)
}
tag() { # <name after TAG> <sha>
  ask author POST "$R/git/refs" "$(j --arg r "refs/tags/$TAG-$1" --arg s "$2" '{ref: $r, sha: $s}')"
  [ "$CAPTURE_STATUS" != 201 ] || undo owner DELETE "$R/git/refs/tags/$TAG-$1"
}

step base "" "two commits, one ahead of the other"
branch author tags || exit 0
put_file author "$BRANCH" "$TAG/one.txt" one; must 201 || exit 0
FIRST=$SHA
put_file author "$BRANCH" "$TAG/two.txt" two; must 201 || exit 0
SECOND=$SHA

step a "R153" "an annotated tag moved, not by force: to one on a later commit, and to another on the same"
tag_object "$TAG-moved" "$FIRST" || exit 0
tag moved "$OBJECT"
if ruleset moved "$TAG-moved" '[{"type": "non_fast_forward"}]' '' active tag; then
  tag_object "$TAG-moved" "$SECOND" && ask author PATCH "$R/git/refs/tags/$TAG-moved" "$(j --arg s "$OBJECT" '{sha: $s, force: true}')"
  tag_object "$TAG-moved" "$SECOND" && ask author PATCH "$R/git/refs/tags/$TAG-moved" "$(j --arg s "$OBJECT" '{sha: $s, force: true}')"
fi

step b "R18" "what refUpdateRule says of a tag a ruleset holds"
askq author 'query TagRule($o: String!, $n: String!, $r: String!) { repository(owner: $o, name: $n) { ref(qualifiedName: $r) { name rules(first: 10) { nodes { type } }
  refUpdateRule { allowsDeletions allowsForcePushes pattern requiresSignatures viewerCanPush } } } }' \
  "$(j --arg o "$O" --arg n "$CAPTURE_REPO" --arg r "refs/tags/$TAG-moved" '{o: $o, n: $n, r: $r}')"

step c "R154" "signatures: a tag on an unsigned commit that a branch has, and on one that only a tag has"
ask author GET "$R/git/commits/$FIRST"
ask author POST "$R/git/commits" "$(j --arg p "$FIRST" --arg t "$(last -r .tree.sha)" '{message: "On no branch", tree: $t, parents: [$p]}')"
must 201 || exit 0
LOOSE=$(last -r .sha)
tag loose "$LOOSE"
ruleset signed "$TAG-signed-*" '[{"type": "required_signatures"}]' '' active tag || exit 0
tag signed-branch "$SECOND"
tag signed-tag "$LOOSE"

step d "R155" "an unsigned annotated tag on a commit GitHub signed"
main_tip author
ask author GET "$R/commits/$BASE_SHA"
if [ "$(last -r .commit.verification.verified)" = true ]; then
  tag_object "$TAG-signed-annotated" "$BASE_SHA" && tag signed-annotated "$OBJECT"
else
  note "main's commit isn't signed: R155 needs one that is, as a merge on the website makes"
fi
