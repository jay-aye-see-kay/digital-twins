# Reopening a pull request through issues/update

Found by `TestPullUpdateAnswers` (card [283](../done/283-shared-update-commands.md)), which records both as they are:

- **A 500.** `PATCH /repos/{o}/{r}/issues/{n}` with `{"state":"open"}` on a closed pull request, while another open one joins the same branches, answers "twin error: the domain refused a write its operation doesn't map": `issueUpdate.stateRefusals` maps no `exists`. `pulls/update` and both GraphQL mutations answer not implemented, by name. The fix is one more entry in `pullRefusal`'s case for a refused reopening.
- **A merged pull request reopened** through `issues/update` is a 200 that ignores the state. `pulls/update`, `updatePullRequest` and `reopenPullRequest` refuse it by name, as GitHub's answer isn't recorded. Ignoring it is a silent guess: refuse it too.
