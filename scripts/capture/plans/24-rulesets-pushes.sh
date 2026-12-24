#!/usr/bin/env bash
# What git prints to somebody who gets past a rule, and a branch renamed
# under one. Its pushes are to branches of its own.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "Pushes past a rule, and a rename under one"
needs owner
wants "commits are not signed on this machine by default (the plan ignores the user's git configuration)"
budget 54 26
creates "4 branches, 3 rulesets and a protection rule about them"
start

step clone "" "the repository, to push from"
main_tip || exit 0
clone owner || exit 1
commit() {
  printf '%s\n' "$1" >"$WORKTREE/$TAG.txt"
  git_as owner "$WORKTREE" add "$TAG.txt"
  git_as owner "$WORKTREE" commit -q -m "$1"
}
ADMIN='[{"actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "always"}]'

step a "R11" "protection's own rule is what is bypassed: does git say so?"
branch owner guarded || exit 0
ask owner PUT "$R/branches/$BRANCH/protection" '{"required_status_checks": {"strict": false, "contexts": ["cap/test"]}, "enforce_admins": false,
  "required_pull_request_reviews": {"required_approving_review_count": 1}, "restrictions": null}'
if must 200; then
  undo owner DELETE "$R/branches/$BRANCH/protection"
  commit one
  git_as owner "$WORKTREE" push origin "HEAD:refs/heads/$BRANCH"
fi

step b "R120 R131" "a ruleset bypassed: a pull request, two checks, a signature; then a branch made and deleted under it"
branch owner ruled || exit 0
RULED=$BRANCH
if ruleset ruled "$TAG-ruled*" "$(rules "$(pull_rule 1)" "$(checks_rule false cap/test cap/lint)" '{"type": "required_signatures"}' '{"type": "creation"}' '{"type": "deletion"}')" "$ADMIN"; then
  commit two
  git_as owner "$WORKTREE" push origin "HEAD:refs/heads/$RULED"
  git_as owner "$WORKTREE" push origin "HEAD:refs/heads/$RULED-made"
  if [ "$GIT_RC" = 0 ]; then
    git_as owner "$WORKTREE" push origin ":refs/heads/$RULED-made"
    [ "$GIT_RC" = 0 ] || undo owner DELETE "$R/git/refs/heads/$RULED-made"
  fi
fi

step c "R130" "signatures asked of two branches made in one push, at one unsigned commit"
if ruleset pair "$TAG-pair-*" '[{"type": "required_signatures"}]'; then
  git_as owner "$WORKTREE" push origin "HEAD:refs/heads/$TAG-pair-one" "HEAD:refs/heads/$TAG-pair-two"
  for b in one two; do [ "$GIT_RC" != 0 ] || undo owner DELETE "$R/git/refs/heads/$TAG-pair-$b"; done
fi

step d "R9" "an admin who isn't let past renames a branch a ruleset names; what the condition says then"
branch owner name || exit 0
if ruleset name "$BRANCH" '[{"type": "deletion"}, {"type": "creation"}]'; then
  ask owner POST "$R/branches/$BRANCH/rename" "$(j --arg n "$BRANCH-new" '{new_name: $n}')"
  [ "$CAPTURE_STATUS" != 201 ] || undo owner DELETE "$R/git/refs/heads/$BRANCH-new"
  ask owner GET "$R/rulesets/$RULESET"
fi
