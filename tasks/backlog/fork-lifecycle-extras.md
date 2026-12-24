# Fork lifecycle extras

Card 037 models forks and pull requests from them as the `forks` capture shows. Left out, none of it captured:

- **Deleting a repository that has forks.** `repo_deleted` refuses it (`ErrInvalid`). GitHub keeps the forks and makes one of them the network's root (believed); `parent` and `source` then change.
- **Deleting a fork's head branch.** `head_ref_deleted` is refused for a fork's head, since the branch is in the fork. Capture what a pull request from a fork shows when its branch is deleted in the fork (a `commits_pushed`-style branch deletion on the fork), and whether it can be restored.
- **A fork's labels.** The twin gives a fork none (believed). Capture `GET /repos/{fork}/labels` after a fork.
- **`maintainer_can_modify` rules.** Who may push to a fork's branch when it is set, and that an organisation-owned fork can't set it, come from GitHub's docs. Capture a push by a base maintainer, a refusal without the flag, and `PATCH /pulls/{n}` changing it.
- **`GET /repos/{o}/{r}/forks?sort=stargazers|watchers`** answers 501: [order by stars](order-by-stars.md).
- **`Repository.forks(affiliations, ownerAffiliations)`** other than the default answer "not implemented".
- **`source` and `parent` the viewer can't read** (a private source), which the twin omits.
- **A fork's `network_count`** (not served).
- **Who sees a private fork.** The twin shows alice's fork of the private `acme/api` to alice alone, not to the organisation's owner (found by card 061's investigation). GitHub's docs say private forks "inherit the permissions structure of the upstream repository", which suggests the owner and the source's collaborators see it. Capture a private fork read as its owner, the source's owner and a source collaborator.
